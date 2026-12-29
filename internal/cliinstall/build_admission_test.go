package cliinstall

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	platform "github.com/vrooli/platform-go"
	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/buildadmission"
	internalcapacity "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/hostinventory"
	testscenario "github.com/vrooli/vrooli/internal/scenario/scenariotest"
	publiccapacity "github.com/vrooli/vrooli/packages/capacity"
)

type admissionTestBroker struct {
	lease   publiccapacity.RenewableLease
	verdict publiccapacity.Verdict
	err     error
}

func (b admissionTestBroker) Admit(context.Context, publiccapacity.Work) (publiccapacity.RenewableLease, publiccapacity.Verdict, error) {
	return b.lease, b.verdict, b.err
}
func (admissionTestBroker) Close() error { return nil }

type admissionTestLease struct {
	heartbeatErr error
	releaseErr   error
	releaseCheck func(context.Context) error
	heartbeats   atomic.Int32
	releases     atomic.Int32
}

func (l *admissionTestLease) Heartbeat(context.Context) error {
	l.heartbeats.Add(1)
	return l.heartbeatErr
}

func (l *admissionTestLease) Release(ctx context.Context) error {
	l.releases.Add(1)
	if l.releaseCheck != nil {
		l.releaseErr = l.releaseCheck(ctx)
	}
	return l.releaseErr
}

func withAdmissionFactory(t *testing.T, factory func(context.Context) (cliAdmissionBroker, error), interval time.Duration) {
	t.Helper()
	oldFactory := openCLIBuildBroker
	oldMaintain := maintainCLIBuild
	openCLIBuildBroker = factory
	maintainCLIBuild = func(ctx context.Context, lease publiccapacity.RenewableLease) *publiccapacity.Scope {
		return publiccapacity.MaintainWithInterval(ctx, lease, interval)
	}
	t.Cleanup(func() {
		openCLIBuildBroker = oldFactory
		maintainCLIBuild = oldMaintain
	})
}

func TestCLIInstallAdmissionDenialDoesNotStartInstaller(t *testing.T) {
	withAdmissionFactory(t, func(context.Context) (cliAdmissionBroker, error) {
		return admissionTestBroker{verdict: publiccapacity.Verdict{Kind: internalcapacity.VerdictDeny, Reason: "fixture capacity denial"}}, nil
	}, time.Millisecond)

	started := false
	err := withCLIInstallAdmission(context.Background(), "scenario-demo", func(context.Context) error {
		started = true
		return nil
	})
	var refused *buildadmission.RefusedError
	if !errors.As(err, &refused) || refused.Verdict.Reason != "fixture capacity denial" {
		t.Fatalf("withCLIInstallAdmission() error = %v, want capacity denial", err)
	}
	if started {
		t.Fatal("denied CLI install started compiler work")
	}
}

// admittedInstaller builds nothing, and asks for room as the real one does.
type admittedInstaller struct{ refreshTestInstaller }

func (i *admittedInstaller) Install(ctx context.Context, item InstallableCLI, dir string) error {
	return withCLIInstallAdmission(ctx, item.Name, func(ctx context.Context) error { return i.refreshTestInstaller.Install(ctx, item, dir) })
}

func TestARefusedBuildLeavesTheOlderCommandAtWork(t *testing.T) {
	refuse := true
	withAdmissionFactory(t, func(context.Context) (cliAdmissionBroker, error) {
		if refuse {
			return admissionTestBroker{verdict: publiccapacity.Verdict{Kind: internalcapacity.VerdictDeny}}, nil
		}
		return admissionTestBroker{lease: &admissionTestLease{}, verdict: publiccapacity.Verdict{Kind: internalcapacity.VerdictGrant}}, nil
	}, time.Hour)
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })

	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	fixture.WriteScenarioStub(t, "alpha")
	writeGoScenarioCLIManifest(t, fixture.Root, "alpha")
	testscenario.WriteScenarioCLIGoMod(t, fixture.Root, "alpha", "alpha/cli")
	manager := mustManager(t, fixture.Root, fixture.Home)
	installer := &admittedInstaller{}
	manager.Installer = installer
	item, err := manager.DiscoverScenarioCLI("alpha")
	if err != nil {
		t.Fatal(err)
	}
	path := manager.InstalledBinaryPath(item)
	refused := func(err error) bool { return errors.As(err, new(*buildadmission.RefusedError)) }
	edit := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(item.ModulePath, name), []byte("package main"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := manager.EnsureScenarioCLI("alpha"); !refused(err) {
		t.Errorf("without any command: %v", err)
	}
	refuse = false
	first, err := manager.RefreshCLIReceipt(t.Context(), item.Kind, item.Name, path)
	if err != nil || first == "" || installer.calls != 1 {
		t.Fatalf("%q, %v, %d built", first, err, installer.calls)
	}

	refuse = true
	edit("one.go")
	if err := manager.EnsureScenarioCLI("alpha"); err != nil {
		t.Errorf("with an older command: %v", err)
	}
	if !strings.Contains(log.String(), "an older command is used") || !strings.Contains(log.String(), "name=alpha") {
		t.Errorf("the log does not say it: %s", log.String())
	}
	if digest, err := manager.RefreshCLIReceipt(t.Context(), item.Kind, item.Name, path); err != nil || digest != first {
		t.Errorf("a running command gets %q, %v, want the receipt of what is installed, %q", digest, err, first)
	}
	if err := manager.InstallScenarioCLI("alpha"); !refused(err) {
		t.Errorf("somebody who asks for a new one is told %v", err)
	}

	// Later there is room.
	refuse = false
	if err := manager.EnsureScenarioCLI("alpha"); err != nil || installer.calls != 2 {
		t.Errorf("a later call: %v, %d built", err, installer.calls)
	}
	later, err := manager.RefreshCLIReceipt(t.Context(), item.Kind, item.Name, path)
	if err != nil || later == first || installer.calls != 2 {
		t.Errorf("a later receipt: %q, %v, %d built", later, err, installer.calls)
	}

	// Nobody can say what these bytes are, so no command starts again as them.
	refuse = true
	edit("two.go")
	if err := os.WriteFile(path, append(validNativeExecutableHeader(), 9), 0o755); err != nil {
		t.Fatal(err)
	}
	if digest, err := manager.RefreshCLIReceipt(t.Context(), item.Kind, item.Name, path); !refused(err) || digest != "" {
		t.Errorf("an unknown command gets %q, %v", digest, err)
	}
}

func TestCLIInstallAdmissionCancelsWorkAndReleasesLease(t *testing.T) {
	lease := &admissionTestLease{}
	withAdmissionFactory(t, func(context.Context) (cliAdmissionBroker, error) {
		return admissionTestBroker{lease: lease, verdict: publiccapacity.Verdict{Kind: internalcapacity.VerdictGrant}}, nil
	}, time.Hour)

	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- withCLIInstallAdmission(ctx, "scenario-demo", func(workCtx context.Context) error {
			close(started)
			<-workCtx.Done()
			return workCtx.Err()
		})
	}()
	<-started
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("withCLIInstallAdmission() error = %v, want context.Canceled", err)
	}
	if got := lease.releases.Load(); got != 1 {
		t.Fatalf("lease releases = %d, want 1", got)
	}
}

func TestCLIInstallAdmissionWaitsForOwnedProcessGroupBeforeRelease(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the platform process-group waiter is not qualified on Windows")
	}
	shellPath, err := exec.LookPath("sh")
	if err != nil {
		t.Skipf("POSIX shell fixture unavailable: %v", err)
	}
	marker := filepath.Join(t.TempDir(), "parent-pid")
	var groupID int
	var releaseCheckErr error
	lease := &admissionTestLease{releaseCheck: func(ctx context.Context) error {
		if groupID <= 0 {
			return errors.New("build process group was not captured")
		}
		releaseCheckErr = platform.WaitProcessGroupContext(ctx, groupID, 10*time.Millisecond)
		return releaseCheckErr
	}}
	withAdmissionFactory(t, func(context.Context) (cliAdmissionBroker, error) {
		return admissionTestBroker{lease: lease, verdict: publiccapacity.Verdict{Kind: internalcapacity.VerdictGrant}}, nil
	}, time.Hour)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		var cmd *exec.Cmd
		done <- withCLIInstallAdmission(ctx, "scenario-process-group", func(workCtx context.Context) error {
			cmd = exec.CommandContext(workCtx, shellPath, "-c", "echo $$ > \"$1\"; sleep 30 & wait", "cli-build-fixture", marker)
			return RunOwnedCLICommand(workCtx, cmd)
		})
	}()

	deadline := time.Now().Add(2 * time.Second)
	for {
		data, readErr := os.ReadFile(marker)
		if readErr == nil {
			groupID, err = strconv.Atoi(strings.TrimSpace(string(data)))
			if err != nil || groupID <= 0 {
				t.Fatalf("fixture process-group id = %q, err = %v", data, err)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("owned build child did not start: %v", readErr)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("owned build cancellation error = %v, want context.Canceled", err)
	}
	if lease.releases.Load() != 1 {
		t.Fatalf("lease releases = %d, want one release after group exit", lease.releases.Load())
	}
	if releaseCheckErr != nil {
		t.Fatalf("lease release observed a live descendant: %v", releaseCheckErr)
	}
}

func TestCLIInstallAdmissionStopsDescendantsAfterSuccessfulRootExit(t *testing.T) {
	shellPath, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("shell fixture requires sh")
	}
	marker := filepath.Join(t.TempDir(), "descendant.pid")
	lease := &admissionTestLease{}
	var releaseCheckErr error
	lease.releaseCheck = func(ctx context.Context) error {
		data, readErr := os.ReadFile(marker)
		if readErr == nil {
			fields := strings.Fields(string(data))
			if len(fields) > 0 {
				groupID, parseErr := strconv.Atoi(fields[0])
				if parseErr == nil && groupID > 0 {
					releaseCheckErr = platform.WaitProcessGroupContext(ctx, groupID, 5*time.Millisecond)
				}
			}
		}
		return releaseCheckErr
	}
	withAdmissionFactory(t, func(context.Context) (cliAdmissionBroker, error) {
		return admissionTestBroker{lease: lease, verdict: publiccapacity.Verdict{Kind: internalcapacity.VerdictGrant}}, nil
	}, time.Hour)

	err = withCLIInstallAdmission(context.Background(), "scenario-root-exits-first", func(workCtx context.Context) error {
		cmd := exec.CommandContext(workCtx, shellPath, "-c", "sleep 30 & echo $$ $! > \"$1\"; exit 0", "cli-build-fixture", marker)
		return RunOwnedCLICommand(workCtx, cmd)
	})
	if err == nil || !strings.Contains(err.Error(), "descendants remained") {
		t.Fatalf("successful root with a live descendant error = %v, want a failed install after stopping the group", err)
	}
	data, readErr := os.ReadFile(marker)
	if readErr != nil {
		t.Fatalf("descendant marker was not written: %v", readErr)
	}
	fields := strings.Fields(string(data))
	if len(fields) != 2 {
		t.Fatalf("expected shell and descendant pids, got %q", data)
	}
	for _, field := range fields {
		pid, parseErr := strconv.Atoi(field)
		if parseErr != nil || pid <= 0 {
			t.Fatalf("fixture pid = %q, err = %v", field, parseErr)
		}
	}
	if releaseCheckErr != nil {
		t.Fatalf("lease release observed a live descendant: %v", releaseCheckErr)
	}
	if lease.releases.Load() != 1 {
		t.Fatalf("lease releases = %d, want one release after group exit", lease.releases.Load())
	}
}

func TestCLIInstallAdmissionRetainsLeaseWhenProcessGroupCleanupIsUnverified(t *testing.T) {
	lease := &admissionTestLease{}
	withAdmissionFactory(t, func(context.Context) (cliAdmissionBroker, error) {
		return admissionTestBroker{lease: lease, verdict: publiccapacity.Verdict{Kind: internalcapacity.VerdictGrant}}, nil
	}, time.Hour)
	err := withCLIInstallAdmission(context.Background(), "scenario-unverified-descendants", func(context.Context) error {
		return errCLIProcessGroupCleanupUnverified
	})
	if !errors.Is(err, errCLIProcessGroupCleanupUnverified) {
		t.Fatalf("cleanup-unverified error = %v, want sentinel", err)
	}
	if lease.releases.Load() != 0 {
		t.Fatalf("lease releases = %d, want no release when descendants may remain", lease.releases.Load())
	}
}

func TestCLIInstallAdmissionRenewalFailureCancelsBuildAndReleases(t *testing.T) {
	lease := &admissionTestLease{heartbeatErr: errors.New("renewal unavailable")}
	withAdmissionFactory(t, func(context.Context) (cliAdmissionBroker, error) {
		return admissionTestBroker{lease: lease, verdict: publiccapacity.Verdict{Kind: internalcapacity.VerdictGrant}}, nil
	}, time.Millisecond)

	buildCanceled := make(chan struct{})
	err := withCLIInstallAdmission(context.Background(), "scenario-demo", func(workCtx context.Context) error {
		<-workCtx.Done()
		close(buildCanceled)
		return workCtx.Err()
	})
	<-buildCanceled
	if err == nil || !strings.Contains(err.Error(), "renewal unavailable") {
		t.Fatalf("withCLIInstallAdmission() error = %v, want renewal error", err)
	}
	if got := lease.heartbeats.Load(); got == 0 {
		t.Fatal("lease was not renewed")
	}
	if got := lease.releases.Load(); got != 1 {
		t.Fatalf("lease releases = %d, want 1", got)
	}
}

func withIsolatedCLIAdmission(t *testing.T) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "capacity.db")
	snapshot := hostinventory.Snapshot{Memory: hostinventory.Memory{
		TotalBytes:     700 << 20,
		AvailableBytes: 600 << 20,
	}}
	withAdmissionFactory(t, func(ctx context.Context) (cliAdmissionBroker, error) {
		store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: dbPath})
		if err != nil {
			return nil, err
		}
		return publiccapacity.NewBrokerWithSource(store, internalcapacity.StaticSource{Inventory: snapshot}), nil
	}, time.Hour)
}

func TestCLIInstallAdmissionsShareLedgerBudget(t *testing.T) {
	withIsolatedCLIAdmission(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	firstDone := make(chan error, 1)
	go func() {
		firstDone <- withCLIInstallAdmission(ctx, "scenario-first", func(workCtx context.Context) error {
			close(started)
			<-workCtx.Done()
			return workCtx.Err()
		})
	}()
	<-started

	secondStarted := false
	err := withCLIInstallAdmission(context.Background(), "scenario-second", func(context.Context) error {
		secondStarted = true
		return nil
	})
	var refused *buildadmission.RefusedError
	if !errors.As(err, &refused) || refused.Verdict.Kind != internalcapacity.VerdictDeny {
		t.Fatalf("second shared-ledger admission error = %v, want capacity denial", err)
	}
	if secondStarted {
		t.Fatal("second build started despite insufficient shared-ledger headroom")
	}
	cancel()
	if err := <-firstDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("first build cleanup error = %v, want context.Canceled", err)
	}
}
