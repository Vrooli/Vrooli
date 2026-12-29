package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	platformgo "github.com/vrooli/platform-go"
	"github.com/vrooli/platform-go/nodestate"

	"vrooli-bridge/agent/internal/platform"
)

// commandRunner is the exec seam the systemd/launchd managers drive their native
// tool through (Windows uses shared platform-go Task Scheduler APIs). Production runs os/exec; tests substitute a fake that
// records argv and returns canned output, so the exact command sequence — and
// the idempotent re-install path — is unit-testable without touching the host's
// service manager.
type commandRunner interface {
	run(ctx context.Context, argv ...string) (string, error)
}

// execRunner is the production commandRunner. It execs the argv directly (never
// through a shell) and returns combined stdout+stderr.
type execRunner struct{}

func (execRunner) run(ctx context.Context, argv ...string) (string, error) {
	if len(argv) == 0 {
		return "", errors.New("empty argv")
	}
	// #nosec G204 — argv is a fixed, code-constructed token list (a native
	// service-manager subcommand plus the resolved unit path/label); it is never
	// a shell string and never attacker-influenced.
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%s: %w: %s", strings.Join(argv, " "), err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

// errRenderOnly is returned only for unsupported host platforms. Supported
// platforms have a native install manager; the operator can still inspect its
// rendered artifact before installation.
func errRenderOnly(goos string) error {
	return fmt.Errorf("no native service manager is implemented for GOOS %q; run the agent in the foreground", goos)
}

// ---------------------------------------------------------------------------
// systemd (Linux)
// ---------------------------------------------------------------------------

// systemdManager installs the agent as a systemd --user unit under
// ~/.config/systemd/user. A user unit (not a system unit) keeps install
// unprivileged — no root, no /etc — matching the dedicated non-privileged
// service principal (DECISIONS.md). The user manager runs the service whenever
// the owning user is logged in; on a headless host enable auto-start across
// reboots with `loginctl enable-linger <user>` (the Linux analogue of the macOS
// auto-login requirement, surfaced in the phase-8 runbook).
type systemdManager struct {
	unitDir func() (string, error)
	runner  commandRunner
	// lingers says whether this user's services run without a login.
	lingers func() bool
}

func newSystemdManager() systemdManager {
	return systemdManager{unitDir: systemdUserUnitDir, runner: execRunner{}, lingers: userLingers}
}

// userLingers reads the mark logind keeps for a user whose services start at
// boot and stay after the last logout.
func userLingers() bool {
	u, err := user.Current()
	if err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join("/var/lib/systemd/linger", u.Username))
	return err == nil
}

func (m systemdManager) BootStart(d Definition) BootStart {
	if d.System || m.lingers() {
		return BootStartOn
	}
	return BootStartOff
}

// StartAtBoot lets this user's services run without a login. logind allows
// every user to ask that for themselves, without an administrator. The receipt
// comes first, so a crash can't leave the setting on with nobody knowing.
func (m systemdManager) StartAtBoot(ctx context.Context, d Definition, receipt string) error {
	if m.BootStart(d) == BootStartOn {
		return nil
	}
	starting, err := m.starting()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(receipt), 0o700); err != nil {
		return err
	}
	if err := platformgo.WriteFileAtomic(receipt, []byte(strings.Join(starting, "\n")), 0o600); err != nil {
		return err
	}
	if _, err := m.runner.run(ctx, "loginctl", "enable-linger"); err != nil {
		return errors.Join(fmt.Errorf("let services start before anybody signs in: %w", err), os.Remove(receipt))
	}
	return nil
}

func (m systemdManager) UndoStartAtBoot(ctx context.Context, receipt string) error {
	raw, err := os.ReadFile(receipt) // #nosec G304 -- a path compiled into this agent.
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	starting, err := m.starting()
	if err != nil {
		return err
	}
	before := strings.Split(string(raw), "\n")
	for _, unit := range starting {
		if !slices.Contains(before, unit) {
			// It was set up while services started by themselves, so the
			// setting is no longer only ours to take back.
			return os.Remove(receipt)
		}
	}
	if m.lingers() {
		out, err := m.runner.run(ctx, "loginctl", "show-user", strconv.Itoa(os.Getuid()), "--property=State")
		if err != nil {
			return err
		}
		if state := parseSystemctlShow(out)["State"]; state != "active" && state != "online" {
			return ErrNobodySignedIn
		}
		if _, err := m.runner.run(ctx, "loginctl", "disable-linger"); err != nil {
			return err
		}
	}
	return os.Remove(receipt)
}

// starting lists the units this user's service manager starts by itself.
func (m systemdManager) starting() ([]string, error) {
	dir, err := m.unitDir()
	if err != nil {
		return nil, err
	}
	links, err := filepath.Glob(filepath.Join(dir, "*.wants", "*"))
	for i, link := range links {
		links[i] = filepath.Base(link)
	}
	return links, err
}

func (systemdManager) Kind() platform.ServiceManagerKind { return platform.ServiceManagerSystemd }

func (systemdManager) Render(d Definition) (string, error) { return SystemdUnit(d) }

func (systemdManager) unitName(d Definition) string { return d.Name + ".service" }

func (m systemdManager) unitPath(d Definition) (string, error) {
	dir, err := m.unitDirFor(d)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, m.unitName(d)), nil
}

func (m systemdManager) unitDirFor(d Definition) (string, error) {
	if d.System {
		return "/etc/systemd/system", nil
	}
	return m.unitDir()
}

func systemdArgs(d Definition, command ...string) []string {
	if d.System {
		return append([]string{"systemctl"}, command...)
	}
	return append([]string{"systemctl", "--user"}, command...)
}

func (m systemdManager) Install(ctx context.Context, d Definition) (InstallResult, error) {
	artifact, err := d.Artifact("linux")
	if err != nil {
		return InstallResult{}, err
	}
	// Ask systemd whether it would load the render before the unit
	// directory is touched: a rejected render must never replace a working
	// unit. An unavailable validator is not a rejection.
	if verdict := platformgo.ValidateArtifact(artifact, systemdScope(d)); verdict.Rejected() {
		return InstallResult{}, fmt.Errorf("systemd rejected the rendered %s unit: %s", d.Name, verdict.Output)
	}
	unit := artifact.Primary().Content
	dir, err := m.unitDirFor(d)
	if err != nil {
		return InstallResult{}, err
	}
	unitName := m.unitName(d)
	unitPath := filepath.Join(dir, unitName)
	// Rewrite the whole unit every time (never append) so the on-disk unit always
	// reflects the current Definition and the write itself is replay-safe.
	if err := platformgo.WriteFileAtomic(unitPath, []byte(unit), 0o644); err != nil { // #nosec G306 -- unit files contain no secrets and must be readable by the supervisor.
		return InstallResult{}, fmt.Errorf("write systemd user unit %q: %w", unitPath, err)
	}
	if _, err := m.runner.run(ctx, systemdArgs(d, "daemon-reload")...); err != nil {
		return InstallResult{}, err
	}
	if _, err := m.runner.run(ctx, systemdArgs(d, "enable", unitName)...); err != nil {
		return InstallResult{}, err
	}
	// restart, not start: on a re-install the service may already be running an
	// older unit, and only restart re-execs it with the freshly-written content.
	// On a first install restart simply starts it. This is the idempotent
	// converge point — running Install twice ends in the same live state.
	if _, err := m.runner.run(ctx, systemdArgs(d, "restart", unitName)...); err != nil {
		return InstallResult{}, err
	}
	return InstallResult{
		Kind:       platform.ServiceManagerSystemd,
		UnitName:   unitName,
		UnitPath:   unitPath,
		Configured: true,
		Enabled:    true,
		Running:    true,
	}, nil
}

func (m systemdManager) Status(ctx context.Context, d Definition) (StatusResult, error) {
	unitPath, err := m.unitPath(d)
	if err != nil {
		return StatusResult{}, err
	}
	res := StatusResult{Kind: platform.ServiceManagerSystemd, UnitName: m.unitName(d), UnitPath: unitPath}
	if _, statErr := os.Stat(unitPath); statErr == nil {
		res.Installed = true
		res.Configured = true
	}
	// `systemctl show` exits 0 even for an unknown unit (LoadState=not-found), so
	// its output — not the exit code — is the source of truth; ignore the error.
	out, _ := m.runner.run(ctx, append(systemdArgs(d, "show", m.unitName(d)), "--property=ActiveState,UnitFileState,MainPID,LoadState")...)
	props := parseSystemctlShow(out)
	res.Running = props["ActiveState"] == "active"
	res.Enabled = strings.HasPrefix(props["UnitFileState"], "enabled")
	res.PID = atoiSafe(props["MainPID"])
	res.Detail = fmt.Sprintf("ActiveState=%s UnitFileState=%s MainPID=%s",
		props["ActiveState"], props["UnitFileState"], props["MainPID"])
	return res, nil
}

func (m systemdManager) Uninstall(ctx context.Context, d Definition) (UninstallResult, error) {
	unitPath, err := m.unitPath(d)
	if err != nil {
		return UninstallResult{}, err
	}
	unitName := m.unitName(d)
	// Stop + disable first; ignore the error so uninstall is idempotent even when
	// the unit was never installed or is already stopped.
	_, _ = m.runner.run(ctx, systemdArgs(d, "disable", "--now", unitName)...)
	res := UninstallResult{Kind: platform.ServiceManagerSystemd, UnitName: unitName, UnitPath: unitPath}
	if err := os.Remove(unitPath); err == nil {
		res.Removed = true
	} else if !os.IsNotExist(err) {
		return UninstallResult{}, fmt.Errorf("remove systemd user unit %q: %w", unitPath, err)
	}
	// Reload so the user manager forgets the removed unit; best-effort.
	_, _ = m.runner.run(ctx, systemdArgs(d, "daemon-reload")...)
	return res, nil
}

func systemdUserUnitDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config dir: %w", err)
	}
	return filepath.Join(base, "systemd", "user"), nil
}

// parseSystemctlShow parses `systemctl show`'s KEY=VALUE lines into a map.
func parseSystemctlShow(out string) map[string]string {
	props := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			props[k] = v
		}
	}
	return props
}

func atoiSafe(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}

// ---------------------------------------------------------------------------
// launchd (macOS)
// ---------------------------------------------------------------------------

// launchdManager installs the agent as a per-user launchd LaunchAgent under
// ~/Library/LaunchAgents and bootstraps it into the user's gui/<uid> domain.
//
// A LaunchAgent only runs while its user is logged in to a GUI session — so a
// headless Mac mini must have auto-login enabled for the agent to come up after
// reboot (the operator-assisted step in the phase-8 runbook; there is no headless
// equivalent of systemd linger for a gui-domain agent). The darwin path is
// covered by argv-level unit tests here and awaits the real mac run in phase 8;
// no mac evidence is fabricated.
type launchdManager struct {
	agentDir        func() (string, error)
	uid             func() int
	domain          func() string
	installedDaemon func(Definition) bool
	runner          commandRunner
}

func newLaunchdManager() launchdManager {
	return launchdManager{agentDir: launchdAgentDir, uid: os.Getuid, domain: func() string { return resolveLaunchdDomain(os.Getuid()) },
		installedDaemon: func(d Definition) bool {
			info, err := os.Lstat(launchdSystemPath(d))
			return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0022 == 0
		}, runner: execRunner{}}
}

func (launchdManager) Kind() platform.ServiceManagerKind { return platform.ServiceManagerLaunchd }

func (m launchdManager) Render(d Definition) (string, error) {
	d, err := m.launchDefinition(d)
	if err != nil {
		return "", err
	}
	return LaunchdPlist(d)
}

// A graphical login appearing after enrollment must not move a paired
// machine daemon into the GUI domain and leave two Bridge processes running.
func (m launchdManager) machineScope(d Definition, domain string) bool {
	return d.System || strings.HasPrefix(domain, "user/") ||
		(m.installedDaemon != nil && m.installedDaemon(d))
}

func (m launchdManager) launchDefinition(d Definition) (Definition, error) {
	if d.System || !m.machineScope(d, m.domainTarget()) {
		return d, nil
	}
	d.System = true
	if strings.TrimSpace(d.User) == "" {
		u, err := user.Current()
		if err != nil {
			return d, fmt.Errorf("resolve paired launchd account: %w", err)
		}
		if u.Username == "" || u.Uid == "0" || !filepath.IsAbs(u.HomeDir) {
			return d, errors.New("a paired user account is required for the Bridge daemon")
		}
		d.User, d.Home = u.Username, u.HomeDir
	}
	return d, nil
}

// BootStart is never for a service in somebody's desktop session, which launchd
// starts only after that person signs in.
func (m launchdManager) BootStart(d Definition) BootStart {
	if m.machineScope(d, m.domainTarget()) {
		return BootStartOn
	}
	return BootStartNever
}

func (m launchdManager) StartAtBoot(_ context.Context, d Definition, _ string) error {
	if m.BootStart(d) == BootStartNever {
		return errors.New("it belongs to a desktop session, so it starts only after somebody signs in")
	}
	return nil
}

func (launchdManager) UndoStartAtBoot(context.Context, string) error { return nil }

func (m launchdManager) domainTarget() string {
	if m.domain != nil {
		return m.domain()
	}
	return fmt.Sprintf("gui/%d", m.uid())
}

func (m launchdManager) plistPath(d Definition) (string, error) {
	if d.System {
		return launchdSystemPath(d), nil
	}
	dir, err := m.agentDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, LaunchdLabel(d.Name)+".plist"), nil
}

const launchdSystemDir = "/Library/LaunchDaemons"

func launchdSystemPath(d Definition) string {
	return filepath.Join(launchdSystemDir, LaunchdLabel(d.Name)+".plist")
}

// launchdUserDomains returns the two per-user namespaces that can contain a
// stale Bridge LaunchAgent. An SSH-only install converges on a system
// LaunchDaemon, but a previous GUI-session install may still be loaded under
// gui/<uid>, and older headless installs may be under user/<uid>. Evicting only
// this exact managed label prevents two agents with different node identities
// from running concurrently after a re-enrollment.
func launchdUserDomains(uid int) []string {
	if uid < 0 {
		return nil
	}
	return []string{fmt.Sprintf("gui/%d", uid), fmt.Sprintf("user/%d", uid)}
}

func runSudo(ctx context.Context, runner commandRunner, argv ...string) (string, error) {
	return runner.run(ctx, append([]string{"sudo", "-n"}, argv...)...)
}

func (m launchdManager) Install(ctx context.Context, d Definition) (InstallResult, error) {
	d, err := m.launchDefinition(d)
	if err != nil {
		return InstallResult{}, err
	}
	plist, err := validatedLaunchdPlist(d)
	if err != nil {
		return InstallResult{}, err
	}
	domain := m.domainTarget()
	systemScope := d.System
	plistPath := ""
	stagedPath := ""
	if systemScope {
		stagedFile, createErr := os.CreateTemp("", "vrooli-bridge-agent-*.plist")
		if createErr != nil {
			return InstallResult{}, fmt.Errorf("stage launchd daemon plist: %w", createErr)
		}
		stagedPath = stagedFile.Name()
		if closeErr := stagedFile.Close(); closeErr != nil {
			_ = os.Remove(stagedPath)
			return InstallResult{}, fmt.Errorf("close staged launchd daemon plist: %w", closeErr)
		}
		if err := os.WriteFile(stagedPath, []byte(plist), 0o644); err != nil { // #nosec G306 -- staged plist contains no secrets and is immediately installed as a root-owned unit.
			_ = os.Remove(stagedPath)
			return InstallResult{}, fmt.Errorf("write staged launchd daemon plist: %w", err)
		}
		defer os.Remove(stagedPath)
		plistPath = launchdSystemPath(d)
		if _, err := runSudo(ctx, m.runner, "/usr/bin/install", "-o", "root", "-g", "wheel", "-m", "0644", stagedPath, plistPath); err != nil {
			return InstallResult{}, fmt.Errorf("install launchd daemon plist %q: %w", plistPath, err)
		}
	} else {
		dir, dirErr := m.agentDir()
		if dirErr != nil {
			return InstallResult{}, dirErr
		}
		plistPath = filepath.Join(dir, LaunchdLabel(d.Name)+".plist")
		if err := platformgo.WriteFileAtomic(plistPath, []byte(plist), 0o644); err != nil { // #nosec G306 -- plist contains no secrets and launchd reads it as the supervisor.
			return InstallResult{}, fmt.Errorf("write launchd plist %q: %w", plistPath, err)
		}
	}
	serviceDomain := domain
	if systemScope {
		serviceDomain = "system"
	}
	target := serviceDomain + "/" + LaunchdLabel(d.Name)
	run := m.runner.run
	if systemScope {
		run = func(ctx context.Context, argv ...string) (string, error) {
			return runSudo(ctx, m.runner, argv...)
		}
	}
	// Bootstrapping an already-loaded agent errors, so boot it out first and
	// ignore the "not loaded" failure on a fresh install. This is what makes a
	// re-install idempotent: it always converges on the freshly-written plist.
	_, _ = run(ctx, "launchctl", "bootout", target)
	if systemScope {
		// A system daemon is the canonical service for SSH/headless installs.
		// Remove any same-label per-user service as well; otherwise launchd can
		// keep an older node process alive and race the freshly installed daemon.
		// These are exact fixed Bridge labels, and failures are intentionally
		// ignored because either domain may not exist on this host.
		for _, userDomain := range launchdUserDomains(m.uid()) {
			_, _ = runSudo(ctx, m.runner, "launchctl", "bootout", userDomain+"/"+LaunchdLabel(d.Name))
		}
		// Remove the same-label LaunchAgent file too. Unloaded, it still loads
		// at the owner's next GUI login and starts a second agent with whatever
		// node identity it was written for (minimouse carried one for a deleted
		// node from Aug 8 to Sep 15).
		if dir, dirErr := m.agentDir(); dirErr == nil {
			_ = os.Remove(filepath.Join(dir, LaunchdLabel(d.Name)+".plist"))
		}
	}
	if _, err := run(ctx, "launchctl", "bootstrap", serviceDomain, plistPath); err != nil {
		return InstallResult{}, err
	}
	// A launchd service must be loaded before its per-service enable state can
	// be changed. Enabling before bootstrap is rejected by modern macOS with
	// exit 125 ("Domain does not support specified action").
	if _, err := run(ctx, "launchctl", "enable", target); err != nil {
		return InstallResult{}, err
	}
	// Bootout above already retired the prior process. Keep RunAtLoad's new
	// process alive while macOS attributes its first local network request.
	if _, err := run(ctx, "launchctl", "kickstart", target); err != nil {
		return InstallResult{}, err
	}
	return InstallResult{
		Kind:       platform.ServiceManagerLaunchd,
		UnitName:   LaunchdLabel(d.Name),
		UnitPath:   plistPath,
		Configured: true,
		Enabled:    true,
		Running:    true,
	}, nil
}

func (m launchdManager) Status(ctx context.Context, d Definition) (StatusResult, error) {
	domain := m.domainTarget()
	systemScope := m.machineScope(d, domain)
	plistPath, err := m.plistPath(d)
	if err != nil {
		return StatusResult{}, err
	}
	if systemScope {
		plistPath = launchdSystemPath(d)
	}
	res := StatusResult{Kind: platform.ServiceManagerLaunchd, UnitName: LaunchdLabel(d.Name), UnitPath: plistPath}
	if _, statErr := os.Stat(plistPath); statErr == nil {
		res.Installed = true
		res.Configured = true
		// The plist is present and Install always enables + bootstraps it, so a
		// present plist means it is set to run at load.
		res.Enabled = true
	}
	// `launchctl print` exits non-zero when the label is not bootstrapped; parse
	// the output rather than the exit code.
	serviceDomain := domain
	if systemScope {
		serviceDomain = "system"
	}
	target := serviceDomain + "/" + LaunchdLabel(d.Name)
	var out string
	if systemScope {
		out, _ = runSudo(ctx, m.runner, "launchctl", "print", target)
	} else {
		out, _ = m.runner.run(ctx, "launchctl", "print", target)
	}
	res.Running = strings.Contains(out, "state = running")
	res.PID = parseLaunchctlPID(out)
	res.Detail = serviceDomain + " " + launchctlStateDetail(out)
	return res, nil
}

func (m launchdManager) Uninstall(ctx context.Context, d Definition) (UninstallResult, error) {
	domain := m.domainTarget()
	systemScope := m.machineScope(d, domain)
	plistPath, err := m.plistPath(d)
	if err != nil {
		return UninstallResult{}, err
	}
	if systemScope {
		plistPath = launchdSystemPath(d)
	}
	// Ignore bootout failure: the agent may already be unloaded, and removing the
	// plist below is the durable part of the uninstall.
	serviceDomain := domain
	if systemScope {
		serviceDomain = "system"
	}
	target := serviceDomain + "/" + LaunchdLabel(d.Name)
	if systemScope {
		_, _ = runSudo(ctx, m.runner, "launchctl", "bootout", target)
	} else {
		_, _ = m.runner.run(ctx, "launchctl", "bootout", target)
	}
	res := UninstallResult{Kind: platform.ServiceManagerLaunchd, UnitName: LaunchdLabel(d.Name), UnitPath: plistPath}
	if systemScope {
		if _, rmErr := runSudo(ctx, m.runner, "/bin/rm", "-f", plistPath); rmErr != nil {
			return UninstallResult{}, fmt.Errorf("remove launchd daemon plist %q: %w", plistPath, rmErr)
		}
		res.Removed = true
		return res, nil
	}
	if err := os.Remove(plistPath); err == nil {
		res.Removed = true
	} else if !os.IsNotExist(err) {
		return UninstallResult{}, fmt.Errorf("remove launchd plist %q: %w", plistPath, err)
	}
	return res, nil
}

func launchdAgentDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home dir: %w", err)
	}
	return filepath.Join(home, "Library", "LaunchAgents"), nil
}

// resolveLaunchdDomain selects the per-user launchd namespace that exists in
// the current session. A logged-in desktop user has a gui/<uid> bootstrap;
// SSH-only/headless sessions on modern macOS expose user/<uid> instead. Using
// gui/<uid> unconditionally makes bootstrap fail with exit 125 on a headless
// Mac mini even though the user launchd domain is available.
func resolveLaunchdDomain(uid int) string {
	gui := fmt.Sprintf("gui/%d", uid)
	if exec.Command("launchctl", "print", gui).Run() == nil { // #nosec G204 -- launchctl is fixed and gui is a locally-derived numeric domain.
		return gui
	}
	return fmt.Sprintf("user/%d", uid)
}

// parseLaunchctlPID extracts the `pid = N` line from `launchctl print` output.
func parseLaunchctlPID(out string) int {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, "pid = "); ok {
			return atoiSafe(rest)
		}
	}
	return 0
}

// Keep diagnostics to supervisor facts. The full launchctl record can
// include inherited environment variables, command arguments and paths.
func launchctlStateDetail(out string) string {
	var facts []string
	seen := make(map[string]bool)
	for _, line := range strings.Split(out, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), " = ")
		if !ok || seen[key] {
			continue
		}
		switch key {
		case "state":
			if len(value) > 40 || strings.ContainsAny(value, "/\\:=") {
				continue
			}
		case "runs", "last exit code", "last terminating signal":
			if _, err := strconv.Atoi(value); err != nil {
				continue
			}
		default:
			continue
		}
		seen[key] = true
		facts = append(facts, key+" = "+value)
	}
	return strings.Join(facts, ", ")
}

// ---------------------------------------------------------------------------
// Windows Task Scheduler
// ---------------------------------------------------------------------------

// windowsNativeServiceOps is the shared platform-go native-service seam. Tests
// inject a fake to assert the exact options passed to Task Scheduler without
// pretending to be a Windows host.
type windowsNativeServiceOps interface {
	Install(platformgo.NativeServiceOptions) (platformgo.NativeServiceResult, error)
	Uninstall(platformgo.NativeServiceOptions) (platformgo.NativeServiceResult, error)
	Status(platformgo.NativeServiceOptions) (platformgo.NativeServiceResult, error)
}

type platformWindowsNativeServiceOps struct{}

func (platformWindowsNativeServiceOps) Install(options platformgo.NativeServiceOptions) (platformgo.NativeServiceResult, error) {
	return platformgo.InstallNativeService(options)
}

func (platformWindowsNativeServiceOps) Uninstall(options platformgo.NativeServiceOptions) (platformgo.NativeServiceResult, error) {
	return platformgo.UninstallNativeService(options)
}

func (platformWindowsNativeServiceOps) Status(options platformgo.NativeServiceOptions) (platformgo.NativeServiceResult, error) {
	return platformgo.NativeServiceStatus(options)
}

// windowsManager drives the shared platform-go Task Scheduler definition and
// installer. A daemon becomes a boot-triggered S4U task running as the
// configured user without storing a password, which is the Windows analogue of
// a systemd user unit and keeps the two trust tiers intact.
type windowsManager struct {
	ops      windowsNativeServiceOps
	taskPath func(Definition) (string, error)
}

func newWindowsManager() windowsManager {
	return windowsManager{ops: platformWindowsNativeServiceOps{}, taskPath: defaultWindowsTaskDefinitionPath}
}

func defaultWindowsTaskDefinitionPath(d Definition) (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve Windows task definition dir: %w", err)
	}
	return nodestate.WindowsTaskDefinitionPath(base, d.Name), nil
}

func (windowsManager) Kind() platform.ServiceManagerKind { return platform.ServiceManagerWindows }

// Every task has a boot trigger and runs as its user without a login.
func (windowsManager) BootStart(Definition) BootStart { return BootStartOn }

func (windowsManager) StartAtBoot(context.Context, Definition, string) error { return nil }

func (windowsManager) UndoStartAtBoot(context.Context, string) error { return nil }

func (windowsManager) Render(d Definition) (string, error) {
	return WindowsTask(d)
}

func (m windowsManager) options(d Definition, artifact platformgo.RenderedArtifact, taskPath string) platformgo.NativeServiceOptions {
	return platformgo.NativeServiceOptions{
		Name:       d.Name,
		Path:       taskPath,
		Content:    artifact.Primary().Content,
		User:       true,
		Executable: d.ExecPath,
		Args:       append([]string(nil), d.Args...),
		Kind:       platformgo.KindDaemon,
	}
}

func (m windowsManager) taskPathFor(d Definition) (string, error) {
	if m.taskPath != nil {
		return m.taskPath(d)
	}
	return defaultWindowsTaskDefinitionPath(d)
}

func (m windowsManager) Install(ctx context.Context, d Definition) (InstallResult, error) {
	if err := d.validate(); err != nil {
		return InstallResult{}, err
	}
	if strings.TrimSpace(d.User) == "" {
		return InstallResult{}, errors.New("windows service user is required")
	}
	if m.ops == nil {
		return InstallResult{}, errors.New("windows native service operations are required")
	}
	artifact, err := d.Artifact("windows")
	if err != nil {
		return InstallResult{}, err
	}
	if verdict := platformgo.ValidateArtifact(artifact, systemdScope(d)); verdict.Rejected() {
		return InstallResult{}, fmt.Errorf("task scheduler rejected the rendered %s task: %s", d.Name, verdict.Output)
	}
	taskPath, err := m.taskPathFor(d)
	if err != nil {
		return InstallResult{}, err
	}
	if err := os.MkdirAll(filepath.Dir(taskPath), 0o700); err != nil {
		return InstallResult{}, fmt.Errorf("create Windows task definition dir: %w", err)
	}
	result, err := m.ops.Install(m.options(d, artifact, taskPath))
	if err != nil {
		return InstallResult{}, fmt.Errorf("install Windows task %q: %w", d.Name, err)
	}
	if result.State == platformgo.ServiceStateFailed {
		return InstallResult{}, fmt.Errorf("Windows task %q failed to start: %s", d.Name, result.Evidence.Detail)
	}
	return InstallResult{
		Kind:       platform.ServiceManagerWindows,
		UnitName:   d.Name,
		UnitPath:   taskPath,
		Configured: true,
		Enabled:    result.Enabled,
		Running:    result.Running || result.State == platformgo.ServiceStateRunning,
	}, nil
}

func (m windowsManager) Status(ctx context.Context, d Definition) (StatusResult, error) {
	if err := d.validate(); err != nil {
		return StatusResult{}, err
	}
	if strings.TrimSpace(d.User) == "" {
		return StatusResult{}, errors.New("windows service user is required")
	}
	if m.ops == nil {
		return StatusResult{}, errors.New("windows native service operations are required")
	}
	artifact, err := d.Artifact("windows")
	if err != nil {
		return StatusResult{}, err
	}
	taskPath, err := m.taskPathFor(d)
	if err != nil {
		return StatusResult{}, err
	}
	res := StatusResult{Kind: platform.ServiceManagerWindows, UnitName: d.Name, UnitPath: taskPath}
	content, readErr := os.ReadFile(taskPath)
	if readErr != nil {
		if os.IsNotExist(readErr) {
			res.Detail = "TASK_DEFINITION=not-installed"
			return res, nil
		}
		return StatusResult{}, fmt.Errorf("read Windows task definition %q: %w", taskPath, readErr)
	}
	res.Installed = true
	res.Configured = strings.TrimSpace(string(content)) == strings.TrimSpace(artifact.Primary().Content)
	state, statusErr := m.ops.Status(m.options(d, artifact, taskPath))
	if statusErr != nil {
		res.Detail = fmt.Sprintf("CONFIGURED=%t; status query failed: %v", res.Configured, statusErr)
		return res, nil
	}
	res.Running = state.Running || state.State == platformgo.ServiceStateRunning
	res.Enabled = state.Enabled
	res.Detail = fmt.Sprintf("STATE=%s CONFIGURED=%t", state.State, res.Configured)
	if state.Evidence.Detail != "" {
		res.Detail += " " + state.Evidence.Detail
	}
	if !res.Configured {
		res.Detail += " CONFIGURATION_MISMATCH"
	}
	return res, nil
}

func (m windowsManager) Uninstall(ctx context.Context, d Definition) (UninstallResult, error) {
	if err := d.validate(); err != nil {
		return UninstallResult{}, err
	}
	if strings.TrimSpace(d.User) == "" {
		return UninstallResult{}, errors.New("windows service user is required")
	}
	if m.ops == nil {
		return UninstallResult{}, errors.New("windows native service operations are required")
	}
	artifact, err := d.Artifact("windows")
	if err != nil {
		return UninstallResult{}, err
	}
	taskPath, err := m.taskPathFor(d)
	if err != nil {
		return UninstallResult{}, err
	}
	res := UninstallResult{Kind: platform.ServiceManagerWindows, UnitName: d.Name, UnitPath: taskPath}
	record, readErr := platformgo.MatchWindowsTaskDefinition(taskPath, artifact.Primary().Content)
	if readErr != nil && !os.IsNotExist(readErr) {
		return UninstallResult{}, fmt.Errorf("verify Windows task definition %q: %w", taskPath, readErr)
	}
	_, err = m.ops.Uninstall(m.options(d, artifact, taskPath))
	if err != nil {
		return UninstallResult{}, fmt.Errorf("uninstall Windows task %q: %w", d.Name, err)
	}
	current, err := platformgo.MatchWindowsTaskDefinition(taskPath, artifact.Primary().Content)
	if os.IsNotExist(err) {
		res.Removed = record != nil
		return res, nil
	}
	if err != nil || record == nil || !os.SameFile(record, current) {
		return UninstallResult{}, fmt.Errorf("Windows task definition changed during removal: %w", platformgo.ErrOperationIdentity)
	}
	if err := os.Remove(taskPath); err != nil && !os.IsNotExist(err) {
		return UninstallResult{}, fmt.Errorf("remove Windows task definition %q: %w", taskPath, err)
	}
	res.Removed = true
	return res, nil
}

// unsupportedManager is returned for a GOOS with no native service manager; the
// agent runs in the foreground instead.
type unsupportedManager struct{}

func (unsupportedManager) Kind() platform.ServiceManagerKind { return platform.ServiceManagerUnknown }

func (unsupportedManager) BootStart(Definition) BootStart { return BootStartNever }

func (unsupportedManager) StartAtBoot(context.Context, Definition, string) error {
	return errRenderOnly(runtime.GOOS)
}

func (unsupportedManager) UndoStartAtBoot(context.Context, string) error { return nil }

func (unsupportedManager) Render(Definition) (string, error) {
	return "", fmt.Errorf("no native service manager for GOOS %q; run the agent in the foreground", runtime.GOOS)
}

func (unsupportedManager) Install(context.Context, Definition) (InstallResult, error) {
	return InstallResult{}, errRenderOnly(runtime.GOOS)
}

func (unsupportedManager) Status(context.Context, Definition) (StatusResult, error) {
	return StatusResult{}, errRenderOnly(runtime.GOOS)
}

func (unsupportedManager) Uninstall(context.Context, Definition) (UninstallResult, error) {
	return UninstallResult{}, errRenderOnly(runtime.GOOS)
}

// systemdScope maps the Definition's namespace onto the validator's.
func systemdScope(d Definition) platformgo.Scope {
	if d.System {
		return platformgo.ScopeSystem
	}
	return platformgo.ScopeUser
}

// validatedLaunchdPlist renders the plist and runs it through plutil where
// available; a rejected plist is never written.
func validatedLaunchdPlist(d Definition) (string, error) {
	artifact, err := d.Artifact("darwin")
	if err != nil {
		return "", err
	}
	if verdict := platformgo.ValidateArtifact(artifact, systemdScope(d)); verdict.Rejected() {
		return "", fmt.Errorf("plutil rejected the rendered %s plist: %s", d.Name, verdict.Output)
	}
	return artifact.Primary().Content, nil
}
