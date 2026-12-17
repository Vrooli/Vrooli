// Package emergencywatchdog installs the last-line-of-defense watchdog: the

// portable vrooli-watchdog binary plus the native scheduler that runs it every
// five minutes (systemd on Linux, launchd on macOS, and Task Scheduler on
// Windows).
//
// The watchdog itself is not new. It existed as scripts/emergency-watchdog.sh,
// was referenced by three runbooks, and was installed by nothing — its unit had
// been hand-created and hard-coded one operator's repository path, so no other
// host had it and `vrooli setup` could not reason about it. This safeguard
// makes setup the owner, which is the whole point of the setup contract. The
// shell script is gone (2026-09-02): the Go binary in cmd/vrooli-watchdog
// senses, writes ~/.vrooli/state/emergency-watchdog/last-report.json, and
// owns the unit-restart escalation the script used to carry.
//
// It runs as the invoking user, not root. The units it watches are systemd
// *user* units, and everything it writes lives under the user's own home, so
// requesting privilege here would be privilege for its own sake.
//
// Escalation is gated on host saturation. On 2026-08-19 this host reached a
// load average of 110 on 32 CPUs and autoheal restarted itself into it; the
// restart could not schedule and the machine got no better. A watchdog that
// restarts a saturated host is adding load to a load problem, so under
// sustained CPU pressure this one reports and waits.
package emergencywatchdog

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/repocontractmeta"
	"github.com/vrooli/vrooli/internal/safeguards"
	setpointpkg "github.com/vrooli/vrooli/internal/setpoint"
	"github.com/vrooli/vrooli/internal/tuning"

	platformgo "github.com/vrooli/platform-go"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/watchdoginstall"
)

const (
	serviceName = "vrooli-emergency-watchdog.service"
	timerName   = "vrooli-emergency-watchdog.timer"

	defaultDiskFloorMB   = 10240
	defaultUnitThreshold = 600
)

// settings is the resolved operator configuration.
type settings struct {
	DiskFloorMB   int
	UnitThreshold int
}

func resolveSettings(config map[string]any) settings {
	s := settings{
		DiskFloorMB:   defaultDiskFloorMB,
		UnitThreshold: defaultUnitThreshold,
	}
	if config == nil {
		return s
	}
	if v, ok := safeguards.IntFromConfig(config["disk_floor_mb"]); ok && v > 0 {
		s.DiskFloorMB = v
	}
	if v, ok := safeguards.IntFromConfig(config["unit_threshold_seconds"]); ok && v > 0 {
		s.UnitThreshold = v
	}
	return s
}

// paths groups the user-scoped install locations.
type paths struct {
	Home        string
	Binary      string
	ServiceUnit string
	TimerUnit   string
	LaunchAgent string
}

func resolvePaths(home string) paths {
	binaryName := "vrooli-watchdog"
	if os.PathSeparator == '\\' {
		binaryName += ".exe"
	}
	return paths{
		Home:        home,
		Binary:      filepath.Join(home, repocontractmeta.ProjectConfigDir, "libexec", binaryName),
		ServiceUnit: filepath.Join(home, ".config", "systemd", "user", serviceName),
		TimerUnit:   filepath.Join(home, ".config", "systemd", "user", timerName),
		LaunchAgent: filepath.Join(home, "Library", "LaunchAgents", "com.vrooli.emergency-watchdog.plist"),
	}
}

type handler struct {
	manifest hostreqkit.SafeguardManifest
}

func NewHandler(manifest hostreqkit.SafeguardManifest) hostreqkit.Handler {
	return handler{manifest: manifest}
}

func (h handler) Name() string           { return h.manifest.Name }
func (h handler) Kind() hostreqspec.Kind { return hostreqspec.KindSafeguard }

// homeDir is stubbed in tests.
var homeDir = func() (string, error) {
	return config.HomeDir()
}

var resolveWatchdogRootFn = repocontract.ResolveRepoRoot

// expectedWatchdogVersion is the version string a binary built from this
// checkout carries.
func expectedWatchdogVersion(root string) (string, error) {
	fingerprint, err := buildinfo.ComputeSourceFingerprintForPaths(root, buildinfo.FingerprintTargetsForExecutable("vrooli-watchdog")...)
	if err != nil {
		return "", fmt.Errorf("fingerprint watchdog sources: %w", err)
	}
	return buildinfo.ManagedWatchdogVersion(fingerprint), nil
}

// installedWatchdogVersion asks the installed binary for its stamp; "" when
// it cannot answer, which pendingState treats as stale.
var installedWatchdogVersion = func(binary string) string {
	return probeWatchdogVersion(binary)
}

// prebuiltWatchdogPathFn resolves the node-bundle watchdog sibling of the
// running Vrooli CLI. Tests replace it with a fixture path.
var prebuiltWatchdogPathFn = defaultPrebuiltWatchdogPath

func defaultPrebuiltWatchdogPath() string {
	if override := strings.TrimSpace(os.Getenv("VROOLI_PREBUILT_WATCHDOG")); override != "" {
		return override
	}
	executable, err := os.Executable()
	if err != nil {
		return ""
	}
	name := "vrooli-watchdog"
	if strings.EqualFold(filepath.Ext(executable), ".exe") {
		name += ".exe"
	}
	candidate := filepath.Join(filepath.Dir(executable), name)
	info, err := os.Stat(candidate)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return ""
	}
	return candidate
}

// prebuiltWatchdogSource returns a node-bundle watchdog only when its embedded
// source stamp matches the checkout setup is converging. A mismatched prebuilt
// image is ignored (with a note) so source-build profiles can rebuild, while a
// Go-less node fails the normal build with its own actionable diagnostic.
func prebuiltWatchdogSource(root string) (watchdogSource, bool, error) {
	path := strings.TrimSpace(prebuiltWatchdogPathFn())
	if path == "" {
		return watchdogSource{}, false, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return watchdogSource{}, false, nil
		}
		return watchdogSource{}, false, fmt.Errorf("inspect prebuilt watchdog %s: %w", path, err)
	}
	if info.IsDir() || info.Size() == 0 {
		return watchdogSource{}, false, fmt.Errorf("prebuilt watchdog %s is not a non-empty file", path)
	}
	stamp := installedWatchdogVersion(path)
	if !watchdogStampPattern.MatchString(stamp) {
		return watchdogSource{}, false, fmt.Errorf("prebuilt watchdog %s has no managed build stamp", path)
	}
	want, err := expectedWatchdogVersion(root)
	if err != nil {
		return watchdogSource{}, false, err
	}
	if stamp != want {
		return watchdogSource{}, false, fmt.Errorf("prebuilt watchdog %s stamp %s does not match checkout %s", path, stamp, want)
	}
	digest, err := watchdogImageDigest(path)
	if err != nil {
		return watchdogSource{}, false, fmt.Errorf("digest prebuilt watchdog %s: %w", path, err)
	}
	return watchdogSource{prebuilt: path, digest: digest}, true, nil
}

var buildWatchdogFn = func(root, output string) error {
	version, err := expectedWatchdogVersion(root)
	if err != nil {
		return err
	}
	runtimeHomeFlag, err := buildinfo.RuntimeHomeBuildFlag(root)
	if err != nil {
		return err
	}
	if err := hostreqkit.RunAsInvokingUser("go", []string{"-C", root, "build", "-ldflags", "-X main.buildVersion=" + version + " " + runtimeHomeFlag, "-o", output, "./cmd/vrooli-watchdog"}, hostreqkit.EnsureOptions{}); err != nil {
		return fmt.Errorf("build watchdog: %w", err)
	}
	return nil
}

func (h handler) Inspect(host hostreqkit.Host, requirement hostreqspec.ResolvedRequirement) hostreqkit.ItemStatus {
	status := hostreqkit.BaseStatus(requirement)
	status.SupportClass = hostreqkit.SupportSupported

	if requirement.Manual {
		status.SupportClass = hostreqkit.SupportManualOnly
		status.ExecutionState = hostreqkit.ExecutionManualActionRequired
		return status
	}
	if hostreqspec.PlatformFromGOOS(host.OS) != hostreqspec.PlatformLinux && !nativeSchedulerAvailable(host.OS) {
		schedule := watchdoginstall.For(host.OS, tuning.EmergencyWatchdogInterval())
		status.SupportClass = hostreqkit.SupportUnsupported
		status.ExecutionState = hostreqkit.ExecutionUnsupported
		status.Notes = append(status.Notes,
			"the native scheduler for "+host.OS+" is unavailable: "+schedule.Remediation)
		return status
	}
	if hostreqspec.PlatformFromGOOS(host.OS) == hostreqspec.PlatformLinux && !host.SupportsSystemd {
		status.SupportClass = hostreqkit.SupportUnsupported
		status.ExecutionState = hostreqkit.ExecutionUnsupported
		status.Notes = append(status.Notes, "the emergency watchdog requires systemd user service/timer support")
		return status
	}
	if host.OS == string(hostreqspec.PlatformDarwin) && !guiLaunchdAvailable() {
		status.SupportClass = hostreqkit.SupportNotApplicable
		status.ExecutionState = hostreqkit.ExecutionNotApplicable
		status.Notes = append(status.Notes, "the invoking user's GUI launchd domain is unavailable; this user LaunchAgent is not applicable to the current SSH/headless session")
		return status
	}

	home, err := homeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		status.ExecutionState = hostreqkit.ExecutionFailed
		status.Notes = append(status.Notes, "could not determine the invoking user's home directory")
		return status
	}

	p := resolvePaths(home)
	resolved := resolveSettings(requirement.Config)
	if hostreqspec.PlatformFromGOOS(host.OS) != hostreqspec.PlatformLinux {
		pending := append(watchdogBinaryPending(p), nativePending(host.OS, p)...)
		if len(pending) == 0 {
			status.Applied = true
			status.ExecutionState = hostreqkit.ExecutionAlreadyPresent
			status.Notes = append(status.Notes, "emergency watchdog is installed in the native "+host.OS+" scheduler")
			return status
		}
		status.Notes = append(status.Notes, "emergency watchdog pending: "+strings.Join(pending, ", "))
		return status
	}
	pending := pendingState(p, resolved)
	if artifact, err := renderedArtifact("linux", p); err == nil {
		recordVerdict(&status, platformgo.ValidateArtifact(artifact, platformgo.ScopeUser))
	}
	if len(pending) == 0 {
		status.Applied = true
		status.ExecutionState = hostreqkit.ExecutionAlreadyPresent
		status.Notes = append(status.Notes, "emergency watchdog binary and timer are installed")
		return status
	}

	status.Notes = append(status.Notes, "emergency watchdog pending: "+strings.Join(pending, ", "))
	return status
}

func pendingState(p paths, s settings) []string {
	_ = s // thresholds are enforced by the standalone watchdog/setpoint.
	pending := watchdogBinaryPending(p)
	service, timer, err := renderedSystemdUnits(p)
	if err != nil {
		return append(pending, "render systemd units: "+err.Error())
	}
	if !hostreqkit.FileContentMatches(p.ServiceUnit, service) {
		pending = append(pending, p.ServiceUnit+" missing or stale")
	}
	if !hostreqkit.FileContentMatches(p.TimerUnit, timer) {
		pending = append(pending, p.TimerUnit+" missing or stale")
	}
	pending = append(pending, timerPending(timerName)...)
	if recovery, err := rootRecoveryArtifact(p); err != nil {
		pending = append(pending, "render root recovery scheduler unavailable")
	} else {
		for _, file := range recovery.Files {
			if !hostreqkit.FileContentMatches(filepath.Join(filepath.Dir(p.ServiceUnit), file.Name), file.Content) {
				pending = append(pending, file.Name+" missing or stale")
			}
		}
		unit, _ := platformgo.CoreUnitByID(platformgo.CoreUnitRootUpdateRecoveryTimer)
		pending = append(pending, timerPending(unit.Systemd)...)
	}
	return pending
}

func watchdogBinaryPending(p paths) []string {
	var pending []string
	receipt, receiptErr := readWatchdogUpdateReceipt(p)
	if receiptErr != nil {
		pending = append(pending, "watchdog executable publication receipt unavailable: "+receiptErr.Error())
	} else if receipt != nil && (receipt.Phase == "publishing" || receipt.Phase == "restoring" || receipt.Phase == "failed_unrecovered") {
		pending = append(pending, "watchdog executable publication remains "+receipt.Phase)
	}
	if info, err := os.Lstat(p.Binary); err != nil {
		pending = append(pending, p.Binary+" missing")
	} else if !info.Mode().IsRegular() {
		pending = append(pending, "watchdog executable is not a regular file")
	} else if root, err := resolveWatchdogRootFn(); err == nil && strings.TrimSpace(root) != "" {
		if want, err := expectedWatchdogVersion(root); err == nil {
			if got := installedWatchdogVersion(p.Binary); got != want {
				pending = append(pending, fmt.Sprintf("%s stale (built %q, source %q)", p.Binary, got, want))
			} else if !watchdogImageCurrent(p, want, receipt) {
				pending = append(pending, "watchdog installed image differs from its publication receipt")
			}
		} else {
			pending = append(pending, "watchdog source fingerprint unavailable")
		}
	} else {
		pending = append(pending, "watchdog source root unavailable")
	}
	return pending
}

func timerPending(unit string) []string {
	name, args := hostreqkit.InvokingUserCommand("systemctl", "--user", "is-enabled", unit)
	out, err := hostreqkit.CombinedOutputFn(name, args...)
	if err != nil || strings.TrimSpace(string(out)) != "enabled" {
		return []string{unit + " not enabled"}
	}
	name, args = hostreqkit.InvokingUserCommand("systemctl", "--user", "show", "--property=SubState", "--value", unit)
	out, err = hostreqkit.CombinedOutputFn(name, args...)
	state := strings.TrimSpace(string(out))
	if err != nil || state == "" {
		return []string{unit + " timer state unavailable"}
	}
	switch state {
	case "waiting", "running":
		return nil
	default:
		return []string{unit + " has no scheduled run (state: " + state + ")"}
	}
}

func (h handler) Apply(host hostreqkit.Host, status hostreqkit.ItemStatus, opts hostreqkit.EnsureOptions) (hostreqkit.ItemStatus, error) {
	switch status.SupportClass {
	case hostreqkit.SupportUnsupported:
		status.ExecutionState = hostreqkit.ExecutionUnsupported
		return status, nil
	case hostreqkit.SupportNotApplicable:
		status.ExecutionState = hostreqkit.ExecutionNotApplicable
		return status, nil
	case hostreqkit.SupportManualOnly:
		status.ExecutionState = hostreqkit.ExecutionManualActionRequired
		return status, nil
	}
	if status.Applied {
		status.ExecutionState = hostreqkit.ExecutionAlreadyPresent
		return status, nil
	}

	home, err := homeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		status.ExecutionState = hostreqkit.ExecutionFailed
		status.Notes = append(status.Notes, "could not determine the invoking user's home directory")
		return status, nil
	}
	p := resolvePaths(home)
	if opts.DryRun {
		status.ExecutionState = hostreqkit.ExecutionWouldApply
		status.Notes = append(status.Notes,
			fmt.Sprintf("dry-run: would build %s and install the native watchdog scheduler for %s", p.Binary, host.OS))
		return status, nil
	}
	source := watchdogSource{}
	if root, rootErr := resolveWatchdogRootFn(); rootErr == nil && strings.TrimSpace(root) != "" {
		if prebuilt, found, prebuiltErr := prebuiltWatchdogSource(root); prebuiltErr != nil {
			status.Notes = append(status.Notes, "prebuilt watchdog unavailable: "+prebuiltErr.Error())
		} else if found {
			source = prebuilt
			status.Notes = append(status.Notes, "using node-bundle prebuilt watchdog "+prebuilt.prebuilt)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if hostreqspec.PlatformFromGOOS(host.OS) != hostreqspec.PlatformLinux {
		release, err := AcquirePublicationLock(ctx, home)
		if err != nil {
			status.ExecutionState = hostreqkit.ExecutionFailed
			status.Notes = append(status.Notes, "lock watchdog publication failed")
			return status, nil
		}
		defer release()
		if err := updateWatchdogBinaryLocked(ctx, p, source); err != nil {
			status.ExecutionState = hostreqkit.ExecutionFailed
			status.Notes = append(status.Notes, "watchdog update did not qualify: "+err.Error())
			return status, nil
		}
		return applyNative(host.OS, p, status, opts)
	}
	verdict, err := installLinux(ctx, p, source, opts)
	if verdict != nil {
		recordVerdict(&status, *verdict)
	}
	if err != nil {
		return hostreqkit.FailureStatus(status, err), nil
	}
	status.Applied = true
	status.ExecutionState = hostreqkit.ExecutionApplied
	status.Notes = append(status.Notes, "emergency watchdog installed and timer enabled")
	return status, nil
}

// BuildImage compiles the watchdog from root into output with the governed
// stamps, without publishing it. It refuses when the source changed during
// the build, so the image's stamp describes exactly what was compiled. An
// operator transition builds it up front to qualify it before any effect.
func BuildImage(root, output string) error {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root || !filepath.IsAbs(output) {
		return fmt.Errorf("watchdog build requires a canonical source root and an absolute output")
	}
	want, err := expectedWatchdogVersion(root)
	if err != nil {
		return err
	}
	if err := buildWatchdogFn(root, output); err != nil {
		return err
	}
	if current, err := expectedWatchdogVersion(root); err != nil || current != want || installedWatchdogVersion(output) != want {
		return fmt.Errorf("watchdog source changed during the build; rebuild when the checkout is quiet")
	}
	return nil
}

// PublishImage publishes exactly the watchdog image its caller built and
// qualified, bound by digest, and converges its Linux user scheduler and
// root-recovery definitions under the same receipts, canaries and
// restoration as the safeguard's apply path. The live source tree is not
// consulted. It is idempotent when that image is already current.
func PublishImage(ctx context.Context, home, image, digest string) error {
	return publishImage(ctx, home, image, digest, false, false)
}

// PublishRebaselineImage is used by the owner holding the transition lock.
func PublishRebaselineImage(ctx context.Context, home, image, digest string) error {
	return publishImage(ctx, home, image, digest, true, false)
}

// PublishRebaselineImageLocked requires the caller to hold the watchdog
// publication lock through verification of the new root supervisor.
func PublishRebaselineImageLocked(ctx context.Context, home, image, digest string) error {
	return publishImage(ctx, home, image, digest, true, true)
}

func publishImage(ctx context.Context, home, image, digest string, rebaseline, publicationLocked bool) error {
	if ctx == nil || strings.TrimSpace(home) == "" || !filepath.IsAbs(image) {
		return fmt.Errorf("watchdog publication requires a context, the invoking user's home and an image")
	}
	if hostreqspec.CurrentPlatform() != string(hostreqspec.PlatformLinux) {
		return fmt.Errorf("watchdog publication is supported only for the Linux user scheduler")
	}
	_, err := installLinuxWithLock(ctx, resolvePaths(home), watchdogSource{prebuilt: image, digest: digest, rebaseline: rebaseline}, hostreqkit.EnsureOptions{}, publicationLocked)
	return err
}

// installLinux publishes the qualified watchdog image and then writes and
// enables its units under the shared publication lock. Render once, ask
// systemd whether it would load the result, and only then touch the unit
// directory: a rejected render must never replace a working unit.
func installLinux(ctx context.Context, p paths, source watchdogSource, opts hostreqkit.EnsureOptions) (*platformgo.Verdict, error) {
	return installLinuxWithLock(ctx, p, source, opts, false)
}

func installLinuxWithLock(ctx context.Context, p paths, source watchdogSource, opts hostreqkit.EnsureOptions, publicationLocked bool) (*platformgo.Verdict, error) {
	release := func() {}
	if !publicationLocked {
		var err error
		release, err = AcquirePublicationLock(ctx, p.Home)
		if err != nil {
			return nil, fmt.Errorf("lock watchdog publication failed")
		}
	}
	defer release()
	if err := updateWatchdogBinaryLocked(ctx, p, source); err != nil {
		return nil, fmt.Errorf("watchdog update did not qualify: %w", err)
	}
	artifact, err := renderedArtifact("linux", p)
	if err != nil {
		return nil, fmt.Errorf("render systemd units: %w", err)
	}
	recovery, err := rootRecoveryArtifact(p)
	if err != nil {
		return nil, fmt.Errorf("render root recovery scheduler unavailable")
	}
	artifact.Files = append(artifact.Files, recovery.Files...)
	verdict := platformgo.ValidateArtifact(artifact, platformgo.ScopeUser)
	if verdict.Rejected() {
		return &verdict, fmt.Errorf("systemd rejected the rendered emergency watchdog units; no scheduler definitions were installed (executable publication has a separate receipt): %s", verdict.Output)
	}
	service, _ := artifact.File(serviceName)
	timer, _ := artifact.File(timerName)
	// Everything below writes inside the user's own home, so it uses ordinary
	// file operations. Routing these through the privileged installer would
	// leave root-owned files in a user directory.
	writes := []struct {
		name    string
		path    string
		content string
	}{
		{"systemd service", p.ServiceUnit, service.Content},
		{"systemd timer", p.TimerUnit, timer.Content},
	}
	for _, file := range recovery.Files {
		writes = append(writes, struct{ name, path, content string }{"root recovery scheduler", filepath.Join(filepath.Dir(p.ServiceUnit), file.Name), file.Content})
	}
	for _, w := range writes {
		if err := installUserFile(w.path, w.content, opts); err != nil {
			return &verdict, fmt.Errorf("install %s failed: %w", w.name, err)
		}
	}
	recoveryTimer, _ := platformgo.CoreUnitByID(platformgo.CoreUnitRootUpdateRecoveryTimer)
	for _, args := range [][]string{
		{"--user", "daemon-reload"},
		{"--user", "enable", timerName, recoveryTimer.Systemd},
		{"--user", "restart", timerName, recoveryTimer.Systemd},
	} {
		name, commandArgs := hostreqkit.InvokingUserCommand("systemctl", args...)
		if _, err := hostreqkit.CombinedOutputFn(name, commandArgs...); err != nil {
			return &verdict, fmt.Errorf("systemctl %s failed: %w", strings.Join(args, " "), err)
		}
	}
	if pending := append(timerPending(timerName), timerPending(recoveryTimer.Systemd)...); len(pending) > 0 {
		return &verdict, fmt.Errorf("systemd timers did not arm: %s", strings.Join(pending, ", "))
	}
	return &verdict, nil
}

func rootRecoveryArtifact(p paths) (platformgo.RenderedArtifact, error) {
	d, err := platformgo.RootUpdateRecoveryDefinition("linux", p.Home, p.Binary)
	if err != nil {
		return platformgo.RenderedArtifact{}, err
	}
	return platformgo.RenderDefinition(d, "linux")
}

// definition builds the watchdog's ServiceDefinition for a target. The
// shared definition owns native recovery arguments, and tuning owns cadence.
func definition(target string, p paths) (platformgo.ServiceDefinition, error) {
	setpoint := ""
	if root, err := resolveWatchdogRootFn(); err == nil && strings.TrimSpace(root) != "" {
		setpoint = filepath.Join(root, filepath.FromSlash(setpointpkg.RelativePath))
	}
	return platformgo.EmergencyWatchdogDefinition(target, platformgo.EmergencyWatchdogOptions{
		Home:         p.Home,
		Binary:       p.Binary,
		SetpointPath: setpoint,
		Interval:     tuning.EmergencyWatchdogInterval(),
		Username:     hostreqkit.InvokingUser(),
	})
}

// renderedArtifact renders the watchdog units for a target.
func renderedArtifact(target string, p paths) (platformgo.RenderedArtifact, error) {
	d, err := definition(target, p)
	if err != nil {
		return platformgo.RenderedArtifact{}, err
	}
	return platformgo.RenderDefinition(d, target)
}

// renderedSystemdUnits returns the service and timer bodies the Linux
// install writes, so Inspect compares against exactly what Apply installs.
func renderedSystemdUnits(p paths) (string, string, error) {
	artifact, err := renderedArtifact("linux", p)
	if err != nil {
		return "", "", err
	}
	service, ok := artifact.File(serviceName)
	if !ok {
		return "", "", fmt.Errorf("rendered artifact lacks %s", serviceName)
	}
	timer, ok := artifact.File(timerName)
	if !ok {
		return "", "", fmt.Errorf("rendered artifact lacks %s", timerName)
	}
	return service.Content, timer.Content, nil
}

// recordVerdict stores the native validator's answer as evidence so the
// readiness inspection can read it back, and notes an unavailable
// validator: unproven is not accepted.
func recordVerdict(status *hostreqkit.ItemStatus, verdict platformgo.Verdict) {
	if status.Evidence == nil {
		status.Evidence = map[string]any{}
	}
	status.Evidence["validator_verdict"] = verdict
	if verdict.State == platformgo.VerdictUnavailable {
		status.Notes = append(status.Notes, "native validator unavailable; rendered units are unproven: "+verdict.Output)
	}
}

func buildAndInstallWatchdog(p paths) error {
	return updateWatchdogBinary(p)
}

func installUserFile(path, content string, opts hostreqkit.EnsureOptions) error {
	return hostreqkit.InstallUserFile(path, content, opts)
}
