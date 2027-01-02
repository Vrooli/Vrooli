package lifecycle

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	platform "github.com/vrooli/platform-go"
	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

func openWaitTestStore(t *testing.T, home string) *scenarioruntime.SQLiteStore {
	t.Helper()
	store, err := scenarioruntime.NewSQLiteStore(context.Background(), scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatalf("open runtime registry: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close wait test store: %v", err)
		}
	})
	return store
}

func seedRunningStartOperation(t *testing.T, store *scenarioruntime.SQLiteStore, scenarioName string, pid int) scenarioruntime.StartOperation {
	t.Helper()
	op, err := store.BeginStartOperation(context.Background(), scenarioruntime.StartOperation{
		Scenario:     scenarioName,
		Operation:    "start",
		InitiatorPID: &pid,
	})
	if err != nil {
		t.Fatalf("seed start operation: %v", err)
	}
	return op
}

func newWaitTestRunner(t *testing.T, alivePIDs func(int) bool) (*Runner, *fakeAwaitClock, string) {
	t.Helper()
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixture(t, root, "alpha")
	clock := newFakeAwaitClock()
	runner, err := newRunnerWithDeps(root, home, io.Discard, io.Discard, lifecycleDeps{
		now:          clock.Now,
		sleep:        clock.Sleep,
		isPIDRunning: alivePIDs,
	})
	if err != nil {
		t.Fatalf("newRunnerWithDeps: %v", err)
	}
	return runner, clock, home
}

// TestWaitScenarioNoInFlightReturnsImmediately: no operation record and no
// running instance → immediate not_running verdict, zero sleeps.
func TestWaitScenarioNoInFlightReturnsImmediately(t *testing.T) {
	runner, clock, _ := newWaitTestRunner(t, func(int) bool { return true })
	outcome, err := runner.WaitScenario("alpha", WaitOptions{})
	if err != nil {
		t.Fatalf("WaitScenario: %v", err)
	}
	if outcome.Attached {
		t.Fatal("must not attach with no in-flight operation")
	}
	if outcome.Verdict != WaitVerdictNotRunning {
		t.Fatalf("verdict = %q, want %q", outcome.Verdict, WaitVerdictNotRunning)
	}
	if len(clock.sleeps) != 0 {
		t.Fatalf("expected immediate return, slept %v", clock.sleeps)
	}
}

// TestWaitScenarioAttachesUntilOwnerFinishes: a live in-flight record is
// awaited; when the owner marks it failed, the attacher returns that verdict
// with the owner's error.
func TestWaitScenarioAttachesUntilOwnerFinishes(t *testing.T) {
	runner, clock, home := newWaitTestRunner(t, func(int) bool { return true })
	store := openWaitTestStore(t, home)
	op := seedRunningStartOperation(t, store, "alpha", 99999)

	transitions := 0
	finishAfter := 3
	origSleep := clock.Sleep
	_ = origSleep
	sleeps := 0
	runner.deps.sleep = func(d time.Duration) {
		clock.Sleep(d)
		sleeps++
		if sleeps == finishAfter {
			op.Status = scenarioruntime.StartOperationStatusFailed
			op.Error = "develop exploded"
			now := clock.Now()
			op.FinishedAt = &now
			if _, err := store.UpdateStartOperation(context.Background(), op); err != nil {
				t.Errorf("finish op: %v", err)
			}
		}
	}

	outcome, err := runner.WaitScenario("alpha", WaitOptions{
		OnTransition: func(StartOperationView) { transitions++ },
	})
	if err != nil {
		t.Fatalf("WaitScenario: %v", err)
	}
	if !outcome.Attached {
		t.Fatal("expected attach to in-flight operation")
	}
	if outcome.Verdict != WaitVerdictFailed || outcome.Error != "develop exploded" {
		t.Fatalf("outcome = %+v, want failed/develop exploded", outcome)
	}
	if transitions == 0 {
		t.Fatal("expected at least one transition callback")
	}
}

// TestWaitScenarioTimeoutLeavesOwnerUnaffected: ceiling expiry returns the
// timeout verdict and the owner's record is still running.
func TestWaitScenarioTimeoutLeavesOwnerUnaffected(t *testing.T) {
	runner, _, home := newWaitTestRunner(t, func(int) bool { return true })
	store := openWaitTestStore(t, home)
	seedRunningStartOperation(t, store, "alpha", 99999)

	outcome, err := runner.WaitScenario("alpha", WaitOptions{Timeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("WaitScenario: %v", err)
	}
	if !outcome.TimedOut || outcome.Verdict != WaitVerdictTimeout {
		t.Fatalf("outcome = %+v, want timeout", outcome)
	}
	after, err := store.GetLatestStartOperation(context.Background(), "alpha", "")
	if err != nil {
		t.Fatalf("GetLatestStartOperation: %v", err)
	}
	if after.Status != scenarioruntime.StartOperationStatusRunning {
		t.Fatalf("owner record = %q after wait timeout, want running (unaffected)", after.Status)
	}
}

// TestWaitScenarioReportsAbandonedOwner: a running record with a dead
// initiator resolves immediately as abandoned.
func TestWaitScenarioReportsAbandonedOwner(t *testing.T) {
	runner, clock, home := newWaitTestRunner(t, func(int) bool { return false })
	store := openWaitTestStore(t, home)
	seedRunningStartOperation(t, store, "alpha", 99999)

	outcome, err := runner.WaitScenario("alpha", WaitOptions{})
	if err != nil {
		t.Fatalf("WaitScenario: %v", err)
	}
	if outcome.Verdict != WaitVerdictAbandoned {
		t.Fatalf("verdict = %q, want abandoned", outcome.Verdict)
	}
	if len(clock.sleeps) != 0 {
		t.Fatalf("dead-owner record must resolve immediately, slept %v", clock.sleeps)
	}
}

// TestStartBusyLockWithoutStartRecordStaysBusy: a busy lock whose holder is
// NOT a start (no operation record appears within the grace window) keeps
// ErrScenarioBusy — the true-conflict path (e.g. concurrent stop).
func TestStartBusyLockWithoutStartRecordStaysBusy(t *testing.T) {
	runner, _, _ := newWaitTestRunner(t, func(int) bool { return true })
	origLock := lockFileFn
	defer func() { lockFileFn = origLock }()
	lockFileFn = func(_ *os.File, nonBlocking bool) (func(), error) {
		if !nonBlocking {
			return func() {}, nil
		}
		return nil, platform.ErrLockUnavailable
	}

	_, err := runner.Start("alpha", StartOptions{})
	if !errors.Is(err, ErrScenarioBusy) {
		t.Fatalf("error = %v, want ErrScenarioBusy", err)
	}
}

// TestStartAttachesAndReturnsOwnersFailure: a busy lock with a live in-flight
// record attaches; the owner's failure becomes this caller's error instead of
// ErrScenarioBusy.
func TestStartAttachesAndReturnsOwnersFailure(t *testing.T) {
	runner, clock, home := newWaitTestRunner(t, func(int) bool { return true })
	store := openWaitTestStore(t, home)
	op := seedRunningStartOperation(t, store, "alpha", os.Getpid())

	ticket, err := runner.startTicket(scenarioruntime.InstanceKey{Scenario: "alpha"}, StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ticket.id = op.OperationID
	release, err := runner.acquireScenarioLockWithMode("alpha", false, ticket)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	sleeps := 0
	runner.deps.sleep = func(d time.Duration) {
		clock.Sleep(d)
		sleeps++
		if sleeps == 5 {
			op.Status = scenarioruntime.StartOperationStatusFailed
			op.Error = "owner failed"
			now := clock.Now()
			op.FinishedAt = &now
			if _, err := store.UpdateStartOperation(context.Background(), op); err != nil {
				t.Errorf("finish op: %v", err)
			}
		}
	}

	_, err = runner.Start("alpha", StartOptions{})
	if err == nil {
		t.Fatal("expected owner's failure to surface")
	}
	if errors.Is(err, ErrScenarioBusy) {
		t.Fatalf("attach must replace ErrScenarioBusy, got %v", err)
	}
	if !strings.Contains(err.Error(), "owner failed") {
		t.Fatalf("error = %v, want owner's failure detail", err)
	}
}

// seedAbandonedStartOperation stores a terminal abandoned record, the corpse a
// Ctrl-C'd start leaves behind ("start interrupted (signal)").
func seedAbandonedStartOperation(t *testing.T, store *scenarioruntime.SQLiteStore, scenarioName string, pid int) {
	t.Helper()
	op := seedRunningStartOperation(t, store, scenarioName, pid)
	op.Status = scenarioruntime.StartOperationStatusAbandoned
	op.Error = "start interrupted (signal)"
	finished := time.Now().UTC()
	op.FinishedAt = &finished
	if _, err := store.UpdateStartOperation(context.Background(), op); err != nil {
		t.Fatalf("abandon start operation: %v", err)
	}
}

// writeLockHolderPID pre-seeds the advisory lock file with a holder PID, the way
// a live holder does after it acquires the lock.
func writeLockHolderPID(t *testing.T, home, scenarioName string, pid int) {
	t.Helper()
	lockDir := testScenarioLockDir(t, home)
	if err := os.MkdirAll(lockDir, 0o755); err != nil {
		t.Fatalf("mkdir lock dir: %v", err)
	}
	path := filepath.Join(lockDir, "scenario-"+sanitizeScenarioName(scenarioName)+".lock")
	if err := os.WriteFile(path, []byte(strconv.Itoa(pid)+"\n"), 0o644); err != nil {
		t.Fatalf("write lock holder: %v", err)
	}
}

// Regression: a dependency-driven start holds the lock without writing a
// start-operation record for the scenario, so the newest record on file can be a
// terminal corpse from an unrelated earlier run. Reading that corpse as "the
// owner died" made every caller attempt a takeover it could never win — the live
// holder kept the lock, the retry loop burned its attempts, and the scenario
// became permanently unstartable. The live holder must win over the stale record.
func TestStartDoesNotTakeOverWhenLockHolderIsLive(t *testing.T) {
	const holderPID = 4242
	runner, _, home := newWaitTestRunner(t, func(int) bool { return false }) // record initiator is dead
	store := openWaitTestStore(t, home)
	seedAbandonedStartOperation(t, store, "alpha", 999999)
	writeLockHolderPID(t, home, "alpha", holderPID)

	origAlive := scenarioLockHolderAlive
	defer func() { scenarioLockHolderAlive = origAlive }()
	scenarioLockHolderAlive = func(pid int) bool { return pid == holderPID }

	origLock := lockFileFn
	defer func() { lockFileFn = origLock }()
	flockAttempts := 0
	lockFileFn = func(_ *os.File, nonBlocking bool) (func(), error) {
		if !nonBlocking {
			return func() {}, nil
		}
		flockAttempts++
		return nil, platform.ErrLockUnavailable // the live holder never lets go
	}

	_, err := runner.Start("alpha", StartOptions{})
	if !errors.Is(err, ErrScenarioBusy) {
		t.Fatalf("error = %v, want ErrScenarioBusy naming the live holder", err)
	}
	if !strings.Contains(err.Error(), strconv.Itoa(holderPID)) {
		t.Fatalf("error = %v, want the live holder pid %d reported", err, holderPID)
	}
	if flockAttempts != 1 {
		t.Fatalf("flock attempts = %d, want 1: a proven-live holder must not burn takeover retries", flockAttempts)
	}
}

// The busy error must carry the holder identity so callers can reason about it
// (and so operators are not sent hunting for a dead process).
func TestAcquireScenarioLockReportsHolderPID(t *testing.T) {
	const holderPID = 5150
	runner, _, home := newWaitTestRunner(t, func(int) bool { return true })
	writeLockHolderPID(t, home, "alpha", holderPID)

	origLock := lockFileFn
	defer func() { lockFileFn = origLock }()
	lockFileFn = func(_ *os.File, nonBlocking bool) (func(), error) {
		if !nonBlocking {
			return func() {}, nil
		}
		return nil, platform.ErrLockUnavailable
	}

	_, err := runner.acquireScenarioLock("alpha")
	var busy *ScenarioBusyError
	if !errors.As(err, &busy) {
		t.Fatalf("error = %v, want *ScenarioBusyError", err)
	}
	if busy.HolderPID != holderPID {
		t.Fatalf("HolderPID = %d, want %d", busy.HolderPID, holderPID)
	}
	if !errors.Is(err, ErrScenarioBusy) {
		t.Fatalf("error = %v, want it to still satisfy errors.Is(ErrScenarioBusy)", err)
	}
}

// TestStartTakesOverAbandonedInFlightStart: busy lock + dead-owner record →
// the attacher takes over: it retries the lock and runs the start itself.
func TestStartTakesOverAbandonedInFlightStart(t *testing.T) {
	if runtime.GOOS != "linux" {
		testkitgo.SkipPlatform(t, "lifecycle process management currently targets linux")
	}
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixture(t, root, "alpha")
	runner := newNativeFixtureRunner(t, root, home, io.Discard)
	runner.deps.isPIDRunning = nil // real liveness; seeded pid below is dead
	cleanupRunner(t, runner, "alpha", StopOptions{})

	store := openWaitTestStore(t, home)
	seedRunningStartOperation(t, store, "alpha", 999999) // dead pid

	origLock := lockFileFn
	defer func() { lockFileFn = origLock }()
	flockAttempts := 0
	lockFileFn = func(_ *os.File, nonBlocking bool) (func(), error) {
		if !nonBlocking {
			return func() {}, nil
		}
		flockAttempts++
		if flockAttempts == 1 {
			return nil, platform.ErrLockUnavailable // simulate the (now dead) owner's lock
		}
		return func() {}, nil
	}

	result, err := runner.Start("alpha", StartOptions{})
	if err != nil {
		t.Fatalf("takeover start failed: %v", err)
	}
	if result.Health != "healthy" {
		t.Fatalf("health = %q, want healthy after takeover", result.Health)
	}
	final := latestStartOperation(t, home, "alpha")
	if final.Status != scenarioruntime.StartOperationStatusSucceeded {
		t.Fatalf("final record = %q, want succeeded from the takeover start", final.Status)
	}
}

type countingWaitStore struct {
	scenarioRuntimeStore
	estimates, latest, exact int
}

func (s *countingWaitStore) PhaseDurationEstimates(ctx context.Context, scenario, variant string) (map[string]time.Duration, error) {
	s.estimates++
	return s.scenarioRuntimeStore.PhaseDurationEstimates(ctx, scenario, variant)
}
func (s *countingWaitStore) GetLatestStartOperation(ctx context.Context, scenario, variant string) (scenarioruntime.StartOperation, error) {
	s.latest++
	return s.scenarioRuntimeStore.GetLatestStartOperation(ctx, scenario, variant)
}
func (s *countingWaitStore) GetStartOperation(ctx context.Context, id string) (scenarioruntime.StartOperation, error) {
	s.exact++
	return s.scenarioRuntimeStore.GetStartOperation(ctx, id)
}

func TestWaitScenarioOneReaderAcrossDeadlineAndExactReattach(t *testing.T) {
	runner, clock, home := newWaitTestRunner(t, func(int) bool { return true })
	writer := openWaitTestStore(t, home)
	original := seedRunningStartOperation(t, writer, "alpha", 99999)
	open := runner.runtimeDeps().runtimeRegistry
	var readers []*countingWaitStore
	runner.deps.runtimeRegistry = func(ctx context.Context, home string) (scenarioRuntimeStore, error) {
		store, err := open(ctx, home)
		if err != nil {
			return nil, err
		}
		reader := &countingWaitStore{scenarioRuntimeStore: store}
		readers = append(readers, reader)
		return reader, nil
	}
	timeout := 5*time.Second + 123*time.Millisecond
	result, err := runner.WaitScenario("alpha", WaitOptions{Timeout: timeout})
	if err != nil || !result.TimedOut || result.Waited != timeout || result.Operation == nil || result.Operation.OperationID != original.OperationID {
		t.Fatalf("timeout = %+v, %v", result, err)
	}
	if len(readers) != 1 || readers[0].estimates != 1 || readers[0].latest != 1 || readers[0].exact != len(clock.sleeps) {
		t.Fatalf("readers = %d, want one initial record and one exact read per sleep (%d)", len(readers), len(clock.sleeps))
	}
	next := seedRunningStartOperation(t, writer, "alpha", 99998)
	result, err = runner.WaitScenario("alpha", WaitOptions{OperationID: original.OperationID})
	if err != nil || result.Verdict != WaitVerdictAbandoned || result.Operation == nil || result.Operation.OperationID != original.OperationID || result.Waited != 0 {
		t.Fatalf("resumed wait = %+v, %v", result, err)
	}
	if readers[1].estimates != 0 || readers[1].latest != 0 || readers[1].exact != 1 {
		t.Fatal("terminal reattach should only read the requested attempt")
	}
	current, err := writer.GetLatestStartOperation(t.Context(), "alpha", "")
	if err != nil || current.OperationID != next.OperationID || current.IsTerminal() {
		t.Fatalf("successor changed: %+v, %v", current, err)
	}
}

func TestWaitScenarioMissingOrMismatchedAttemptCannotFallBack(t *testing.T) {
	runner, clock, home := newWaitTestRunner(t, func(int) bool { return true })
	store := openWaitTestStore(t, home)
	other := seedRunningStartOperation(t, store, "beta", 99999)
	variant, err := store.BeginStartOperation(t.Context(), scenarioruntime.StartOperation{Scenario: "alpha", Variant: "shadow"})
	if err != nil {
		t.Fatal(err)
	}
	seedRunningStartOperation(t, store, "alpha", 99999)
	for _, id := range []string{"missing", other.OperationID, variant.OperationID} {
		if out, err := runner.WaitScenario("alpha", WaitOptions{OperationID: id}); err == nil || out.Healthy() || len(clock.sleeps) != 0 {
			t.Fatalf("wait(%q) = %+v, %v", id, out, err)
		}
	}
}

func TestWaitScenarioRequiresTheAdmittedGeneration(t *testing.T) {
	view := StartOperationView{OperationID: "reuse-2", Steps: []scenarioruntime.StartOperationStep{{Name: scenarioruntime.StartStepRuntimeIdentity, Status: scenarioruntime.StartStepDone, Evidence: map[string]string{"runtime_instance_id": "instance-1"}}}}
	if !waitMatchesInstance(view, scenarioruntime.Instance{InstanceID: "instance-1", StartOperationID: "first-start"}) {
		t.Fatal("reuse must accept the same serving generation")
	}
	if waitMatchesInstance(view, scenarioruntime.Instance{InstanceID: "instance-2", StartOperationID: "later-start"}) {
		t.Fatal("successor instance cannot attest to historical success")
	}
	view.Steps = nil
	if waitMatchesInstance(view, scenarioruntime.Instance{InstanceID: "instance-2", StartOperationID: "later-start"}) {
		t.Fatal("legacy operation without matching evidence cannot prove pinned success")
	}
	if !waitMatchesInstance(view, scenarioruntime.Instance{InstanceID: "instance-2", StartOperationID: view.OperationID}) {
		t.Fatal("registry operation ID proves the original launch")
	}
}

func TestWaitScenarioCancellationDetachesWithoutMutatingOwner(t *testing.T) {
	runner, clock, home := newWaitTestRunner(t, func(int) bool { return true })
	store := openWaitTestStore(t, home)
	op := seedRunningStartOperation(t, store, "alpha", 99999)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	runner.deps.sleep = func(d time.Duration) { clock.Sleep(d); cancel() }
	if _, err := runner.WaitScenarioContext(ctx, "alpha", WaitOptions{OperationID: op.OperationID}); !errors.Is(err, context.Canceled) || len(clock.sleeps) != 1 {
		t.Fatalf("cancelled wait = %v, sleeps=%v", err, clock.sleeps)
	}
	current, err := store.GetStartOperation(t.Context(), op.OperationID)
	if err != nil || current.Status != scenarioruntime.StartOperationStatusRunning {
		t.Fatalf("owner = %+v, %v", current, err)
	}
}
