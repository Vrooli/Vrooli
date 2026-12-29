package nodebootstrap

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/platform-go/desktopowner"
	nodestate "github.com/vrooli/platform-go/nodestate"
	"github.com/vrooli/vrooli/internal/cliinstall"
	nodebundle "github.com/vrooli/vrooli/packages/node-bundle"
)

func (e *Engine) effectiveVrooliBin() string {
	if e.runtimeCLI != "" {
		return e.runtimeCLI
	}
	if e.installedCLI != "" {
		return e.installedCLI
	}
	return e.vrooliBin
}

func (e *Engine) resolveUID(ctx context.Context, name string) (int, bool) {
	if uid, ok := lookupUserID(name); ok {
		return uid, true
	}
	result, err := e.runCapture(ctx, "id", []string{"-u", name})
	if err != nil || result.ExitCode != 0 {
		return -1, false
	}
	var uid int
	if _, scanErr := fmt.Sscanf(strings.TrimSpace(result.Stdout), "%d", &uid); scanErr != nil {
		return -1, false
	}
	return uid, true
}

func (e *Engine) agentServiceArgs(ctx context.Context) []string {
	args := []string{
		"--control-plane-url", e.opts.ControlPlaneURL,
		"--node-id", e.nodeID,
		"--state-dir", e.stateDir,
	}
	if e.opts.WorkDir != "" {
		args = append(args, "--work-dir", e.opts.WorkDir)
	}
	if e.opts.ServiceUser != "" {
		args = append(args, "--service-user", e.opts.ServiceUser)
	}
	if bin := e.effectiveVrooliBin(); bin != "" {
		args = append(args, "--vrooli-bin", bin)
	}
	if e.goos != platformWindows && e.opts.ProvisionServiceUser != "" {
		args = append(args, "--provision-socket", e.opts.ProvisionSocket)
		if uid, ok := e.resolveUID(ctx, e.opts.ProvisionServiceUser); ok {
			args = append(args, "--provision-helper-uid", fmt.Sprintf("%d", uid))
		}
	}
	// Installing a binary is never a grant. Persist only the operator's
	// explicit desktop opt-in in the paired agent's own service arguments.
	if e.desktopEnabled() {
		args = append(args, "--desktop-companion")
	}
	if e.opts.Capabilities != "" {
		args = append(args, "--capabilities", e.opts.Capabilities)
	}
	return e.agentArguments(args)
}

// helperServiceArgs builds the provisioning helper service argv. The helper
// principal and runner identity are explicit so the Windows install path and
// the POSIX sudo-resolved path share one definition instead of drifting.
func (e *Engine) helperServiceArgs(ctx context.Context, helperUser string, runnerUID int) []string {
	args := []string{
		"--state-dir", e.stateDir,
		"--provision-helper",
		"--provision-socket", e.opts.ProvisionSocket,
	}
	if e.goos == platformWindows {
		args = append(args, "--provision-client-user", e.opts.ServiceUser)
	} else {
		if runnerUID < 0 {
			if resolved, ok := e.resolveUID(ctx, e.opts.ServiceUser); ok {
				runnerUID = resolved
			} else if e.opts.ServiceUser == "" {
				runnerUID = e.rt.Uid
			}
		}
		args = append(args, "--provision-client-uid", fmt.Sprintf("%d", runnerUID))
	}
	return append(args,
		"--provision-client-home", e.home,
		"--service-user", helperUser,
		"--system-service",
		"--work-dir", e.opts.WorkDir,
		"--vrooli-bin", e.effectiveVrooliBin(),
	)
}

func (e *Engine) serviceManagerKind(status agentServiceResult) string {
	if status.Kind != "" {
		return status.Kind
	}
	return e.defaultServiceManager()
}

func (e *Engine) recordService(status agentServiceResult) error {
	if status.UnitPath == "" || !filepath.IsAbs(status.UnitPath) {
		return nil
	}
	return e.recordEntries(cliinstall.InstallEntry{
		Scope: cliinstall.ScopeAgent, Kind: cliinstall.EntryService,
		Path: status.UnitPath, Prefix: filepath.Dir(status.UnitPath),
		ServiceManager: e.serviceManagerKind(status), ServiceName: status.UnitName,
	})
}

func (e *Engine) recordEntries(entries ...cliinstall.InstallEntry) error {
	normalized := make([]cliinstall.InstallEntry, 0, len(entries))
	for _, entry := range entries {
		if strings.TrimSpace(entry.Path) == "" {
			continue
		}
		if !filepath.IsAbs(entry.Path) {
			return fmt.Errorf("refusing to record non-absolute install path: %s", entry.Path)
		}
		entry.Path = filepath.Clean(entry.Path)
		if entry.Prefix == "" {
			entry.Prefix = filepath.Dir(entry.Path)
		}
		if !filepath.IsAbs(entry.Prefix) {
			return fmt.Errorf("refusing to record non-absolute install prefix: %s", entry.Prefix)
		}
		entry.Prefix = filepath.Clean(entry.Prefix)
		normalized = append(normalized, entry)
	}
	if len(normalized) == 0 {
		return nil
	}
	return cliinstall.RecordInstallEntries(e.home, normalized...)
}

func (e *Engine) stepProvisionerInstall(ctx context.Context) (stepResult, error) {
	if e.goos == platformWindows {
		if e.opts.ProvisionServiceUser == "" {
			return skip("BRIDGE_PROVISION_SERVICE_USER is unset"), nil
		}
		args := append([]string{"service", "install"}, e.helperServiceArgs(ctx, e.opts.ProvisionServiceUser, -1)...)
		args = append(args, "--json")
		result, err := e.runCapture(ctx, e.agentBin, args)
		if err != nil || result.ExitCode != 0 {
			e.writeLog(result)
			code := result.ExitCode
			if code == 0 {
				code = 1
			}
			return stepResult{}, failf(1, "privileged provisioning helper install failed (exit %d)", code)
		}
		parsed, parsedOK := parseAgentServiceResult(result.Stdout)
		if !parsedOK {
			return stepResult{}, failf(1, "privileged provisioning helper install returned no service result")
		}
		if !parsed.Running {
			return stepResult{}, failf(1, "provisioning helper installed but is not running")
		}
		if err := e.recordService(parsed); err != nil {
			return stepResult{}, failf(1, "could not record privileged provisioning service install: %v", err)
		}
		return ok(fmt.Sprintf("helper running as %s; runner %s; pipe %s", e.opts.ProvisionServiceUser, e.opts.ServiceUser, e.opts.ProvisionSocket)), nil
	}

	if e.opts.ProvisionHelper == provisionHelperOff {
		return skip("disabled with --no-provision-helper; Bridge cannot update this node to a pushed revision"), nil
	}
	helperUser := e.opts.ProvisionServiceUser
	if helperUser == "" {
		if e.canSudo(ctx) {
			helperUser = "root"
		} else {
			return skip("no passwordless sudo and no BRIDGE_PROVISION_SERVICE_USER; Bridge cannot update this node to a pushed revision"), nil
		}
	}
	helperUID, found := e.resolveUID(ctx, helperUser)
	if !found {
		return stepResult{}, failf(1, "provisioning service user %s does not exist; create a dedicated non-login OS principal before onboarding", helperUser)
	}
	runnerUser := e.opts.ServiceUser
	if runnerUser == "" {
		runnerUser = CurrentUserName()
	}
	runnerUID, found := e.resolveUID(ctx, runnerUser)
	if !found {
		return stepResult{}, failf(1, "could not resolve runner service user %s", runnerUser)
	}
	if !e.canSudo(ctx) {
		return stepResult{}, failf(1, "installing the machine-wide provisioning helper requires non-interactive sudo (or root); no privileged fallback is attempted")
	}
	if !strings.HasPrefix(e.opts.ProvisionSocket, "/") {
		return stepResult{}, failf(2, "--provision-socket must be an absolute path")
	}
	socketDir := filepath.Dir(e.opts.ProvisionSocket)
	if info, err := os.Stat(socketDir); err != nil || !info.IsDir() {
		installDir, installErr := e.runAsRoot(ctx, ExecSpec{Name: "install", Args: []string{"-d", "-m", "0755", socketDir}, Combined: true})
		if installErr != nil || installDir.ExitCode != 0 {
			e.writeLog(installDir)
			return stepResult{}, failf(1, "could not create provisioning socket directory %s", socketDir)
		}
	}
	rootGroup := "root"
	if e.goos == platformDarwin {
		rootGroup = "wheel"
	}
	helperDir := "/usr/local/libexec/vrooli-bridge"
	_, _, agentName := e.bundlePaths()
	helperBin := filepath.Join(helperDir, agentName)
	if out, err := e.runAsRoot(ctx, ExecSpec{Name: "install", Args: []string{"-d", "-o", "root", "-g", rootGroup, "-m", "0755", helperDir}, Combined: true}); err != nil || out.ExitCode != 0 {
		e.writeLog(out)
		return stepResult{}, failf(1, "could not create %s", helperDir)
	}
	if out, err := e.runAsRoot(ctx, ExecSpec{Name: "install", Args: []string{"-o", "root", "-g", rootGroup, "-m", "0755", e.agentBin, helperBin}, Combined: true}); err != nil || out.ExitCode != 0 {
		e.writeLog(out)
		return stepResult{}, failf(1, "could not install the root-owned helper binary at %s", helperBin)
	}
	args := append([]string{"service", "install"}, e.helperServiceArgs(ctx, helperUser, runnerUID)...)
	args = append(args, "--json")
	result, err := e.runAsRoot(ctx, ExecSpec{Name: helperBin, Args: args})
	if err != nil || result.ExitCode != 0 {
		e.writeLog(result)
		code := result.ExitCode
		if code == 0 {
			code = 1
		}
		return stepResult{}, failf(1, "privileged provisioning helper install failed (exit %d)", code)
	}
	parsed, parsedOK := parseAgentServiceResult(result.Stdout)
	if !parsedOK {
		return stepResult{}, failf(1, "privileged provisioning helper install returned no service result")
	}
	if !parsed.Running {
		return stepResult{}, failf(1, "provisioning helper installed but is not running — inspect the %s.service service", nodestate.ProvisionerServiceName)
	}
	if err := e.recordEntries(cliinstall.InstallEntry{
		Scope: cliinstall.ScopeAgent, Kind: cliinstall.EntryBinary,
		Path: helperBin, Prefix: helperDir,
	}); err != nil {
		return stepResult{}, failf(1, "could not record the root-owned helper binary: %v", err)
	}
	if err := e.recordService(parsed); err != nil {
		return stepResult{}, failf(1, "could not record privileged provisioning service install: %v", err)
	}
	return ok(fmt.Sprintf("helper running as %s (uid %d) from %s; runner uid %d; socket %s", helperUser, helperUID, helperBin, runnerUID, e.opts.ProvisionSocket)), nil
}

func (e *Engine) serviceArtifactMarkerPath() string {
	return filepath.Join(e.bootstrapDir(), "service-artifacts.identity")
}

// serviceArtifactIdentity fingerprints the exact binaries the installed service
// will execute. A release upgrade replaces those files in place at the same
// path; without this identity the unit text can still match byte-for-byte while
// the running agent keeps executing the replaced image from memory.
func (e *Engine) serviceArtifactIdentity() string {
	agent := filepath.Clean(strings.TrimSpace(e.agentBin))
	cli := filepath.Clean(strings.TrimSpace(e.effectiveVrooliBin()))
	agentDigest := fileDigest(agent)
	if agentDigest == "" {
		return ""
	}
	identity := fmt.Sprintf("agent=%s:%s|cli=%s:%s", agent, agentDigest, cli, fileDigest(cli))
	if e.desktopEnabled() {
		identity += "|desktop-companion"
	}
	return identity
}

// A restriction takes effect before pairing. Never expand existing access
// until pairing has succeeded. Keep the decision in local state alone so a
// repair follows any later change by the person at this computer.
func (e *Engine) applyLocalLimit(allowIncrease bool) error {
	want := e.opts.Limit
	if want == "" {
		return nil
	}
	current, err := nodestate.AllowedLevel(e.stateDir)
	if err == nil && want == current {
		return nil
	}
	levels := nodestate.Levels()
	if !allowIncrease && slices.Index(levels, want) > slices.Index(levels, current) {
		return nil
	}
	if err := nodestate.LimitAccess(e.stateDir, want, CurrentUserName(), e.rt.Now()); err != nil {
		return failf(1, "could not keep the limit of this computer: %v", err)
	}
	return nil
}

func (e *Engine) stepServiceInstall(ctx context.Context) (stepResult, error) {
	if err := e.applyLocalLimit(true); err != nil {
		return stepResult{}, err
	}
	args := e.agentServiceArgs(ctx)
	identity := e.serviceArtifactIdentity()
	markerPath := e.serviceArtifactMarkerPath()
	markerFresh := identity != "" && readTrim(markerPath) == identity
	statusResult, _ := e.runCapture(ctx, e.agentBin, append([]string{"service", "status"}, append(args, "--json")...))
	existing, existingOK := parseAgentServiceResult(statusResult.Stdout)
	if e.managed != nil {
		if !existingOK {
			return stepResult{}, failf(1, "Windows could not confirm the existing Bridge task. Registration was not attempted")
		}
		if err := e.prepareManagedService(ctx, existing); err != nil {
			return stepResult{}, failf(1, "check managed Bridge task: %v", err)
		}
	}
	existingInstalled := existingOK && existing.Installed
	if existingOK {
		installed := existingInstalled
		running := existing.Running
		configured := existing.Configured
		unitPath := existing.UnitPath
		unitName := existing.UnitName
		if e.goos != platformWindows {
			if installed && running && unitPath != "" && markerFresh {
				if info, err := os.Stat(unitPath); err == nil && !info.IsDir() {
					desired, desiredErr := e.runCapture(ctx, e.agentBin, append([]string{"--print-service-unit"}, args...))
					current := readFileString(unitPath)
					if desiredErr == nil && desired.ExitCode == 0 && strings.TrimSpace(desired.Stdout) == strings.TrimSpace(current) {
						e.agentUnitPath = unitPath
						if err := e.recordService(agentServiceResult{UnitPath: unitPath, UnitName: unitName, Kind: existing.Kind}); err != nil {
							return stepResult{}, failf(1, "could not record existing node-agent service install: %v", err)
						}
						return skip("service already installed, running, and up to date"), nil
					}
				}
			}
		} else if installed && configured && running && markerFresh {
			e.agentUnitPath = unitPath
			if err := e.recordService(existing); err != nil {
				return stepResult{}, failf(1, "could not record existing node-agent service install: %v", err)
			}
			return skip("service already installed, configured, and running"), nil
		}
	}

	// A changed binary, unit definition, or profile requires a converged restart.
	// Windows Task Scheduler cannot reliably restart an already-running task by
	// re-registering it, so remove the prior task before installing the new one.
	if e.goos == platformWindows && existingInstalled && e.managed == nil {
		uninstallArgs := append([]string{"service", "uninstall"}, args...)
		uninstallArgs = append(uninstallArgs, "--json")
		uninstallResult, uninstallErr := e.runCapture(ctx, e.agentBin, uninstallArgs)
		if uninstallErr != nil || uninstallResult.ExitCode != 0 {
			e.writeLog(uninstallResult)
			code := uninstallResult.ExitCode
			if code == 0 {
				code = 1
			}
			return stepResult{}, failf(1, "existing Windows service could not be stopped before reinstall (exit %d)", code)
		}
	}

	// Never let a pre-restart status record satisfy verify-online after a
	// service change. The restarted agent must publish a fresh connected record.
	statusPath := nodestate.FilePath(e.stateDir)
	if removeErr := os.Remove(statusPath); removeErr != nil && !os.IsNotExist(removeErr) {
		return stepResult{}, failf(1, "could not clear stale node status before service restart: %v", removeErr)
	}

	installArgs := append([]string{"service", "install"}, args...)
	installArgs = append(installArgs, "--json")
	result, err := e.runCapture(ctx, e.agentBin, installArgs)
	if err != nil || result.ExitCode != 0 {
		e.writeLog(result)
		code := result.ExitCode
		if code == 0 {
			code = 1
		}
		if e.goos == platformWindows {
			return stepResult{}, failf(1, "Windows service install failed (exit %d)", code)
		}
		return stepResult{}, failf(1, "node-agent service install failed (exit %d)", code)
	}
	parsed, parsedOK := parseAgentServiceResult(result.Stdout)
	if !parsedOK {
		return stepResult{}, failf(1, "node-agent service install returned no service result")
	}
	running := parsed.Running
	if e.goos == platformWindows {
		if e.managed != nil && (!parsed.Enabled || parsed.Kind != existing.Kind || parsed.UnitName != existing.UnitName || parsed.UnitPath != existing.UnitPath) {
			return stepResult{}, failf(1, "the Windows service result differs from the reviewed Bridge task")
		}
		if !running || !parsed.Configured {
			return stepResult{}, failf(1, "Windows service installed but did not reach configured running state")
		}
	} else if !running {
		return stepResult{}, failf(1, "service installed but not running — inspect: journalctl --user -u %s.service", nodestate.AgentServiceName)
	}
	if identity == "" {
		return stepResult{}, failf(1, "node-agent binaries could not be fingerprinted for service convergence")
	}
	if err := writeFile(markerPath, identity+"\n", 0o600); err != nil {
		return stepResult{}, failf(1, "record node-agent service artifact identity: %v", err)
	}
	e.agentUnitPath = parsed.UnitPath
	if err := e.recordService(parsed); err != nil {
		return stepResult{}, failf(1, "could not record node-agent service install: %v", err)
	}
	if e.goos == platformWindows {
		return ok(fmt.Sprintf("service installed and running as %s", e.opts.ServiceUser)), nil
	}
	return ok("service installed and running"), nil
}

func (e *Engine) defaultServiceManager() string {
	switch e.goos {
	case platformDarwin:
		return "launchd"
	case platformWindows:
		return "windows-task"
	default:
		return "systemd"
	}
}

func (e *Engine) stepAutostart(ctx context.Context) (stepResult, error) {
	switch e.goos {
	case platformWindows:
		return ok("Task Scheduler boot trigger provides reboot persistence"), nil
	case platformDarwin:
		if strings.HasPrefix(e.agentUnitPath, "/Library/LaunchDaemons/") {
			return ok("system LaunchDaemon KeepAlive handles restart; no GUI login or auto-login is required"), nil
		}
		return ok("LaunchAgent KeepAlive handles restart; headless reboot requires the macOS user's auto-login policy"), nil
	}
	targetUser := e.opts.ServiceUser
	if targetUser == "" {
		targetUser = CurrentUserName()
	}
	show, err := e.runCapture(ctx, "loginctl", []string{"show-user", targetUser, "-p", "Linger", "--value"})
	if err == nil && show.ExitCode == 0 && strings.TrimSpace(show.Stdout) == "yes" {
		return skip("linger already enabled for " + targetUser), nil
	}
	if result, err := e.runCapture(ctx, "loginctl", []string{"enable-linger", targetUser}); err == nil && result.ExitCode == 0 {
		return ok("enabled linger for " + targetUser), nil
	}
	if e.canSudo(ctx) || e.canPromptSudo() {
		result, err := e.runAsRootInteractive(ctx, ExecSpec{Name: "loginctl", Args: []string{"enable-linger", targetUser}})
		if err == nil && result.ExitCode == 0 {
			return ok("enabled linger for " + targetUser + " (via sudo)"), nil
		}
	}
	if e.rt.Interactive && e.goos != platformWindows && e.rt.Uid != 0 {
		return stepResult{}, failf(1, "could not enable linger for %s (the interactive sudo prompt failed, was cancelled, or sudo is unavailable; needed so the agent survives logout/reboot) — run 'sudo loginctl enable-linger %s' as an admin and re-run", targetUser, targetUser)
	}
	return stepResult{}, failf(1, "could not enable linger for %s without an interactive password prompt (needed so the agent survives logout/reboot): provision passwordless sudo (onboard --provision-sudo) or run 'sudo loginctl enable-linger %s' as an admin and re-run", targetUser, targetUser)
}

func (e *Engine) stepRecordInstall(_ context.Context) (stepResult, error) {
	var entries []cliinstall.InstallEntry
	if e.managed == nil {
		// The release installer already owns every signed managed file.
		// A disconnect must not claim the entire release or remove its agent.
		entries = []cliinstall.InstallEntry{
			{Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryDirectory, Path: e.opts.CheckoutDir, Prefix: e.opts.CheckoutDir},
		}
		if e.runtimeCLI != "" {
			entries = append(entries, cliinstall.InstallEntry{Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryBinary, Path: e.runtimeCLI, Prefix: filepath.Dir(e.runtimeCLI)})
		}
		if e.installedCLI != "" {
			entries = append(entries,
				cliinstall.InstallEntry{Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryBinary, Path: e.installedCLI, Prefix: filepath.Dir(e.installedCLI)},
				cliinstall.InstallEntry{Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryFile, Path: e.installedCLI + nodebundle.SidecarSuffix, Prefix: filepath.Dir(e.installedCLI)},
			)
		}
		if e.companionBin != "" {
			entries = append(entries, cliinstall.InstallEntry{Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryBinary, Path: e.companionBin, Prefix: filepath.Dir(e.companionBin)})
		}
		supportDir := nodebundle.RuntimeBinDir(e.home)
		watchdog, loop, loopManifest := e.prebuiltSupportPaths(supportDir)
		for _, item := range []struct {
			path string
			kind cliinstall.InstallEntryKind
		}{
			{watchdog, cliinstall.EntryBinary},
			{loop, cliinstall.EntryBinary},
			{loopManifest, cliinstall.EntryFile},
		} {
			if info, err := os.Stat(item.path); err == nil && !info.IsDir() {
				entries = append(entries, cliinstall.InstallEntry{Scope: cliinstall.ScopeRuntime, Kind: item.kind, Path: item.path, Prefix: supportDir})
			}
		}
		if e.agentBin != "" {
			entries = append(entries, cliinstall.InstallEntry{Scope: cliinstall.ScopeAgent, Kind: cliinstall.EntryBinary, Path: e.agentBin, Prefix: filepath.Dir(e.agentBin)})
		}
		if e.bridgeCLI != "" && !pathWithin(e.bridgeCLI, e.opts.CheckoutDir) {
			entries = append(entries, cliinstall.InstallEntry{Scope: cliinstall.ScopeAgent, Kind: cliinstall.EntryBinary, Path: e.bridgeCLI, Prefix: filepath.Dir(e.bridgeCLI)})
		}
	}
	entries = append(entries, cliinstall.InstallEntry{
		Scope: cliinstall.ScopeAgent, Kind: cliinstall.EntryDirectory,
		Path: e.stateDir, Prefix: e.stateDir, Volatile: true,
	})
	if err := e.recordEntries(entries...); err != nil {
		return stepResult{}, failf(1, "could not record bootstrap-owned artifacts: %v", err)
	}
	recordPath, _ := cliinstall.InstallRecordPath(e.home)
	return ok("bootstrap-owned paths recorded at " + recordPath), nil
}

func pathWithin(path, parent string) bool {
	cleanPath := filepath.Clean(path)
	cleanParent := filepath.Clean(parent)
	rel, err := filepath.Rel(cleanParent, cleanPath)
	if err != nil || rel == "." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == ".." {
		return false
	}
	return true
}

func (e *Engine) stepVerifyOnline(ctx context.Context) (stepResult, error) {
	timeout := e.opts.VerifyTimeout
	if timeout <= 0 {
		timeout = 120
	}
	deadline := e.rt.Now().Add(time.Duration(timeout) * time.Second)
	lastObservation := "no node-status record"
	var digest string
	var since int64
	if e.managed != nil {
		digest = e.managed.AgentSHA256
		if digest == "" {
			return stepResult{}, failf(1, "cannot identify the installed connection agent")
		}
		since = e.rt.Now().Unix()
	}
	var localNetwork string
	for {
		status, statusErr := ReadNodeStatus(e.stateDir, e.rt.Now())
		switch {
		case statusErr != nil:
			lastObservation = statusErr.Error()
		case e.managed != nil && status.Fresh && !e.matchManagedAgent(status, digest, since):
			lastObservation = "waiting for a fresh heartbeat from the approved node, release and endpoint"
		case status.Fresh && (e.nodeID == "" || status.NodeID == "" || status.NodeID == e.nodeID):
			if e.managed != nil {
				if err := verifyManagedRegistration(ctx, e.rt, *e.managed, status); err != nil {
					return stepResult{}, failf(1, "the agent connected but the Windows task could not be verified: %v", err)
				}
			}
			return ok("agent connected (node status)"), nil
		case status.State != "":
			lastObservation = fmt.Sprintf("state=%s fresh=%t node_id=%s", status.State, status.Fresh, status.NodeID)
			if status.State == nodestate.StateStarting && strings.HasPrefix(status.Detail, "channel/") {
				lastObservation += fmt.Sprintf(" (%.72s)", status.Detail)
				if e.goos == platformDarwin && e.desktopEnabled() && !e.opts.DesktopLink && status.NodeID == e.nodeID &&
					localNetwork == "" && strings.HasSuffix(status.Detail, "/host-unreachable") {
					localNetwork = e.presentMacNetworkChoice(ctx)
				}
			}
		}
		if !e.rt.Now().Before(deadline) {
			if localNetwork != "" {
				lastObservation += ", " + localNetwork
			}
			if e.goos == platformDarwin {
				args := append([]string{"service", "status"}, e.agentServiceArgs(ctx)...)
				result, _ := e.runCapture(ctx, e.agentBin, append(args, "--json"))
				if live, ok := parseAgentServiceResult(result.Stdout); ok {
					lastObservation += fmt.Sprintf(", launchd running=%t pid=%d %.180s", live.Running, live.PID, live.Detail)
				}
				return stepResult{}, failf(1, "agent did not connect within %ds (%s) — inspect the paired user's launchd service with 'vrooli-bridge-agent service status --json', run 'vrooli node status --state-dir %s --json', and check %s / %s", timeout, lastObservation, e.stateDir, nodestate.StdoutLogPath(e.stateDir), nodestate.StderrLogPath(e.stateDir))
			}
			if e.goos == platformWindows {
				return stepResult{}, failf(1, "agent did not confirm a live dial-out channel within %ds (%s) — inspect the '%s' scheduled task, run 'vrooli node status --state-dir %s --json', and check %s", timeout, lastObservation, nodestate.AgentServiceName, e.stateDir, nodestate.StdoutLogPath(e.stateDir))
			}
			return stepResult{}, failf(1, "agent did not report a live dial-out channel within %ds (%s) — inspect: journalctl --user -u %s.service or %s", timeout, lastObservation, nodestate.AgentServiceName, nodestate.FilePath(e.stateDir))
		}
		e.rt.Sleep(2 * time.Second)
	}
}

func (e *Engine) desktopEnabled() bool {
	return e.opts.DesktopCompanion || e.rt.getenv(desktopowner.OptInEnvironment) == "1"
}
