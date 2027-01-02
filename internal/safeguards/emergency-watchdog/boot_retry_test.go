package emergencywatchdog

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	platform "github.com/vrooli/platform-go"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/buildinfo"
	autohealwatchdog "github.com/vrooli/vrooli/internal/safeguards/autoheal-watchdog"
)

func startLimitState(path string) string {
	return "LoadState=loaded\nActiveState=failed\nSubState=failed\nResult=start-limit-hit\nUnitFileState=enabled\nFragmentPath=" + path + "\nNeedDaemonReload=no\nJob=\nMainPID=0\nControlPID=0\nStartLimitAction=none\nFailureAction=none\nRestart=on-failure\nNRestarts=2\nStartLimitBurst=5\n"
}

func TestOnlyEnabledCanonicalStartLimitFailuresQualify(t *testing.T) {
	path := platform.SystemdUserUnitPath(t.TempDir(), "vrooli-autoheal.service")
	valid := startLimitState(path)
	if !eligibleBootRetry(valid, path) {
		t.Fatal("canonical exhausted unit should qualify")
	}
	for _, change := range [][2]string{
		{"LoadState=loaded", "LoadState=masked"},
		{"ActiveState=failed", "ActiveState=inactive"},
		{"ActiveState=failed", "ActiveState=active"},
		{"Result=start-limit-hit", "Result=exit-code"},
		{"UnitFileState=enabled", "UnitFileState=disabled"},
		{"UnitFileState=enabled", "UnitFileState=enabled-runtime"},
		{path, filepath.Join(t.TempDir(), "shadow.service")},
		{"NeedDaemonReload=no", "NeedDaemonReload=yes"},
		{"SubState=failed", "SubState=failed-before-auto-restart"},
		{"MainPID=0", "MainPID=42"},
		{"ControlPID=0", "ControlPID=42"},
		{"StartLimitAction=none", "StartLimitAction=exit"},
		{"FailureAction=none", "FailureAction=exit"},
		{"Restart=on-failure", "Restart=no"},
		{"Job=", "Job=42"},
		{"Job=\n", ""},
		{"Job=", "Job=\nActiveState=failed"},
	} {
		t.Run(change[1], func(t *testing.T) {
			if eligibleBootRetry(strings.Replace(valid, change[0], change[1], 1), path) {
				t.Fatal("unsafe or incomplete observation qualified")
			}
		})
	}
}

func TestCoreBootRetryRecognizesRetainedSystemdProcessResult(t *testing.T) {
	path := platform.SystemdUserUnitPath(t.TempDir(), "vrooli-autoheal.service")
	retained := strings.Replace(startLimitState(path), "Result=start-limit-hit", "Result=exit-code", 1)
	exhausted := strings.Replace(retained, "NRestarts=2", "NRestarts=5", 1)
	if !eligibleBootRetry(exhausted, path) {
		t.Fatal("systemd 255 can preserve the prior exit result when the queued restart exhausts the burst")
	}
	if eligibleBootRetry(strings.Replace(exhausted, "Restart=on-failure", "Restart=no", 1), path) {
		t.Fatal("failure with native automatic restart deliberately disabled qualified")
	}
	if eligibleBootRetry(retained, path) {
		t.Fatal("ordinary exit before the restart counter exhausted the burst qualified")
	}
}

func TestStartLimitRetryUsesOnlyFixedNonReplacingStartAndCanRetryLater(t *testing.T) {
	home := t.TempDir()
	units := platform.CoreDaemonUnits()
	limited := errors.New("still rate limited")
	var starts [][]string
	startErr := error(limited)
	probe := func(_ context.Context, args ...string) (string, error) {
		unit := args[len(args)-1]
		if args[0] == "show" {
			state := startLimitState(platform.SystemdUserUnitPath(home, unit))
			if unit == units[1] {
				state = strings.Replace(state, "UnitFileState=enabled", "UnitFileState=disabled", 1)
			}
			return state, nil
		}
		starts = append(starts, args)
		return "", startErr
	}
	if requested, err := retryCoreStartLimits(context.Background(), home, probe); len(requested) != 0 || !errors.Is(err, limited) {
		t.Fatalf("first attempt = %v, %v", requested, err)
	}
	startErr = nil
	if requested, err := retryCoreStartLimits(context.Background(), home, probe); !reflect.DeepEqual(requested, units[:1]) || err != nil {
		t.Fatalf("subsequent attempt = %v, %v", requested, err)
	}
	want := []string{"--no-block", "--job-mode=fail", "start", "--", units[0]}
	if !reflect.DeepEqual(starts, [][]string{want, want}) {
		t.Fatalf("scheduler effects = %v", starts)
	}
}

func TestCoreBootRetryDefersToUpdateOwner(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("systemd update owner locks")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	ctx := context.Background()
	bin, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, acquire := range []func(context.Context, string) (func(), error){
		buildinfo.AcquireRebaselineTransition, autohealwatchdog.AcquireNativeUpdateLock,
	} {
		unlock, err := acquire(ctx, home)
		if err != nil {
			t.Fatal(err)
		}
		_, fenceErr := acquireBootRetryFence(ctx, home)
		unlock()
		if fenceErr == nil || !strings.Contains(fenceErr.Error(), "deferred by update lock") {
			t.Fatalf("busy update did not fence watchdog: %v", fenceErr)
		}
	}
	release, err := acquireBootRetryFence(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	p := resolvePaths(home)
	// An initialized store whose record cannot be read must fail closed.
	state, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyState)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(state, "core-activation")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "current.json"), []byte("unreadable record"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkBootRetryFence(ctx, p.Home); err == nil {
		t.Fatal("unresolved activation journal did not fence watchdog")
	}
}
