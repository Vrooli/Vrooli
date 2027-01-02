package emergencywatchdog

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	platform "github.com/vrooli/platform-go"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/coreactivation"
	autohealwatchdog "github.com/vrooli/vrooli/internal/safeguards/autoheal-watchdog"
	"github.com/vrooli/vrooli/internal/shell"
)

// RetryCoreStartLimits requests a start for each enabled core daemon that
// exhausted its systemd start limit. It holds the existing update owner locks
// through dispatch, and leaves the scheduler's rate limiter intact.
func RetryCoreStartLimits(ctx context.Context, home string) ([]string, error) {
	if runtime.GOOS != "linux" || os.Geteuid() == 0 {
		return nil, fmt.Errorf("core boot retry requires the systemd user manager")
	}
	release, err := acquireBootRetryFence(ctx, home)
	if err != nil {
		return nil, err
	}
	defer release()
	if err := checkInstalledBootRetryImage(home); err != nil {
		return nil, err
	}
	return retryCoreStartLimits(ctx, home, bootRetrySystemctl)
}

func checkInstalledBootRetryImage(home string) error {
	path, err := coreactivation.InstalledWatchdogPath(home)
	if err != nil {
		return err
	}
	installed, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("canonical watchdog image: %w", err)
	}
	self, err := currentExecutableInfo()
	if err != nil {
		return fmt.Errorf("running watchdog image: %w", err)
	}
	if !installed.Mode().IsRegular() || !os.SameFile(installed, self) {
		return fmt.Errorf("core boot retry requires the currently installed watchdog image")
	}
	return nil
}

func acquireBootRetryFence(ctx context.Context, home string) (func(), error) {
	lockCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	var releases []func()
	release := func() {
		for i := len(releases) - 1; i >= 0; i-- {
			releases[i]()
		}
	}
	bin, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err != nil {
		return nil, err
	}
	lockRoot := func(ctx context.Context, _ string) (func(), error) {
		return buildinfo.AcquireBinaryInstallLockContext(ctx, filepath.Join(bin, "vrooli"))
	}
	// Autoheal setup may invoke the root CLI. Keep its owner lock outside the
	// bundle, transition, publication and root install locks.
	for _, lock := range []func(context.Context, string) (func(), error){
		autohealwatchdog.AcquireNativeUpdateLock, buildinfo.AcquireRootBundleWorkflow,
		buildinfo.AcquireRebaselineTransition, AcquirePublicationLock, lockRoot,
	} {
		unlock, err := lock(lockCtx, home)
		if err != nil {
			release()
			return nil, fmt.Errorf("core boot retry deferred by update lock: %w", err)
		}
		releases = append(releases, unlock)
	}
	if err := checkBootRetryFence(ctx, home); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

func checkBootRetryFence(ctx context.Context, home string) error {
	p := resolvePaths(home)
	for _, check := range []func() error{
		func() error { return buildinfo.GuardRebaselineCompletion(home) },
		func() error { return buildinfo.GuardPreparedBundle(home, "") },
		func() error { return guardRootActivationOperation(ctx, home) },
		func() error { return guardBaselineRestoration(p) },
	} {
		if err := check(); err != nil {
			return fmt.Errorf("core boot retry deferred by update state: %w", err)
		}
	}
	receipt, err := readWatchdogUpdateReceipt(p)
	if err != nil {
		return err
	}
	if receipt != nil && (receipt.Phase == "publishing" || receipt.Phase == "restoring" || receipt.Phase == "failed_unrecovered") {
		return fmt.Errorf("core boot retry deferred by watchdog publication state %s", receipt.Phase)
	}
	return nil
}

type userSystemctl func(context.Context, ...string) (string, error)

func retryCoreStartLimits(ctx context.Context, home string, systemctl userSystemctl) ([]string, error) {
	var requested []string
	var problems []error
	for _, unit := range platform.CoreDaemonUnits() {
		raw, err := systemctl(ctx, "show",
			"--property=LoadState,ActiveState,SubState,Result,UnitFileState,FragmentPath,NeedDaemonReload,Job,"+
				"MainPID,ControlPID,Restart,NRestarts,StartLimitBurst,StartLimitAction,FailureAction", "--", unit)
		if err != nil {
			problems = append(problems, fmt.Errorf("observe %s: %w", unit, err))
			continue
		}
		if !eligibleBootRetry(raw, platform.SystemdUserUnitPath(home, unit)) {
			continue
		}
		// A conflicting shutdown/stop job wins. Never use reset-failed:
		// systemd owns when the next start attempt is admitted.
		if _, err := systemctl(ctx, "--no-block", "--job-mode=fail", "start", "--", unit); err != nil {
			problems = append(problems, fmt.Errorf("request start of %s: %w", unit, err))
			continue
		}
		requested = append(requested, unit)
	}
	return requested, errors.Join(problems...)
}

func eligibleBootRetry(raw, canonicalUnitPath string) bool {
	values := make(map[string]string)
	for _, line := range strings.Split(strings.TrimRight(raw, "\n"), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if _, duplicate := values[key]; !ok || duplicate {
			return false
		}
		values[key] = value
	}
	job, jobKnown := values["Job"]
	restart := values["Restart"]
	if (restart != "on-failure" && restart != "always") ||
		!jobKnown || (job != "" && job != "0" && !strings.HasPrefix(job, "0 ")) ||
		values["LoadState"] != "loaded" || values["ActiveState"] != "failed" || values["SubState"] != "failed" ||
		values["UnitFileState"] != "enabled" || values["FragmentPath"] != canonicalUnitPath ||
		values["NeedDaemonReload"] != "no" || values["MainPID"] != "0" || values["ControlPID"] != "0" ||
		values["StartLimitAction"] != "none" || values["FailureAction"] != "none" {
		return false
	}
	result := values["Result"]
	if result == "start-limit-hit" {
		return true
	}
	// systemd 255 can retain the previous process failure when the next
	// automatically queued start hits the limit. The restart counter includes
	// that queued job. A settled failure with an exhausted burst and the
	// canonical automatic restart policy is sufficient to make a rate-limited
	// start request. The manager still decides whether a start may proceed.
	restarts, restartErr := strconv.ParseUint(values["NRestarts"], 10, 32)
	burst, burstErr := strconv.ParseUint(values["StartLimitBurst"], 10, 32)
	return result != "" && result != "success" &&
		restartErr == nil && burstErr == nil && burst > 0 && restarts >= burst
}

func bootRetrySystemctl(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := shell.NewCommandContext(ctx, "systemctl", append([]string{"--user"}, args...)...)
	cmd.WaitDelay = time.Second
	var output recoveryStateOutput
	cmd.Stdout = &output
	if err := cmd.Run(); err != nil {
		return "", err
	}
	if output.overflow {
		return "", fmt.Errorf("systemd response exceeded its bound")
	}
	return output.data.String(), nil
}
