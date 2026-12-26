package lifecycle

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

func TestStartTicketBindsAllMutationInputs(t *testing.T) {
	r := &Runner{Root: t.TempDir()}
	key := scenarioruntime.InstanceKey{Scenario: "alpha", Variant: "test"}
	digest := func(opts StartOptions) string {
		t.Helper()
		ticket, err := r.startTicket(key, opts)
		if err != nil {
			t.Fatal(err)
		}
		return ticket.digest
	}
	base := digest(StartOptions{})
	if got := digest(StartOptions{Context: t.Context(), Operation: "start", Variant: "test"}); got != base {
		t.Fatal("caller context or equivalent spelling changed identity")
	}
	for _, opts := range []StartOptions{
		{ForceSetup: true}, {BestEffort: true}, {DemandManaged: true}, {CleanStale: true},
		{CustomPath: "other"}, {InstanceStorageRoot: "store"}, {VariantDependencies: []string{"dep"}},
		{RetainedReleaseID: "release"}, {ExpectedRetainedReleaseID: "source"},
		{AcceptCredentialLoss: true}, {ForceLifecycle: true}, {LifecycleOverrideReason: "approved"},
		{Operation: "restart"}, {stopFirst: true}, {ForceSetupScenario: "alpha"},
	} {
		if digest(opts) == base {
			t.Fatalf("request ignored %+v", opts)
		}
	}
	key.Variant = "other"
	if digest(StartOptions{}) == base {
		t.Fatal("variant lost")
	}
}

func TestStartTicketTerminalBeforeFirstRead(t *testing.T) {
	r, clock, home := newWaitTestRunner(t, func(int) bool { return true })
	store := openWaitTestStore(t, home)
	op := seedRunningStartOperation(t, store, "alpha", os.Getpid())
	ticket, err := r.startTicket(scenarioruntime.InstanceKey{Scenario: "alpha"}, StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ticket.id = op.OperationID
	release, err := r.acquireScenarioLockWithMode("alpha", false, ticket)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	start := clock.Now()
	original := r.runtimeDeps().runtimeRegistry
	r.deps.runtimeRegistry = func(ctx context.Context, home string) (scenarioRuntimeStore, error) {
		clock.Sleep(time.Millisecond)
		now := clock.Now()
		op.FinishedAt = &now
		op.Status = scenarioruntime.StartOperationStatusFailed
		op.Error = "exact owner failure"
		if _, err := store.UpdateStartOperation(ctx, op); err != nil {
			t.Fatal(err)
		}
		return original(ctx, home)
	}
	result, err := r.Start("alpha", StartOptions{})
	if err == nil || !strings.Contains(err.Error(), op.Error) || result.StartOperation == nil || result.StartOperation.OperationID != op.OperationID {
		t.Fatalf("lost terminal owner result %+v: %v", result, err)
	}
	if clock.Now().Sub(start) != time.Millisecond {
		t.Fatal("terminal receipt spent time waiting for a running state")
	}
}

func TestStartTicketRejectsDifferentIntentAndCancellationDetaches(t *testing.T) {
	r, _, home := newWaitTestRunner(t, func(int) bool { return true })
	store := openWaitTestStore(t, home)
	op := seedRunningStartOperation(t, store, "alpha", os.Getpid())
	ticket, err := r.startTicket(scenarioruntime.InstanceKey{Scenario: "alpha"}, StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ticket.id = op.OperationID
	release, err := r.acquireScenarioLockWithMode("alpha", false, ticket)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := r.Start("alpha", StartOptions{ForceSetup: true}); !errors.Is(err, ErrScenarioBusy) {
		t.Fatalf("forced setup joined plain start: %v", err)
	}
	if _, err := r.Restart("alpha", StartOptions{}); !errors.Is(err, ErrScenarioBusy) {
		t.Fatalf("restart joined plain start: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r.deps.sleep = func(time.Duration) { cancel() }
	if _, err := r.StartContext(ctx, "alpha", StartOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("detach err=%v", err)
	}
	latest, err := store.GetLatestStartOperation(t.Context(), "alpha", "live")
	if err != nil || latest.OperationID != op.OperationID || latest.IsTerminal() {
		t.Fatalf("waiter affected owner: %+v %v", latest, err)
	}
}

// Registration may take longer than the grace period for a lock holder to
// identify itself. Once identified, the default wait ceiling covers both.
func TestStartTicketWaitsForSlowAdmissionAndIgnoresPreviousSuccess(t *testing.T) {
	r, clock, home := newWaitTestRunner(t, func(int) bool { return true })
	store := openWaitTestStore(t, home)
	previous := seedRunningStartOperation(t, store, "alpha", os.Getpid())
	before := clock.Now().Add(-time.Second)
	previous.Status, previous.FinishedAt = scenarioruntime.StartOperationStatusSucceeded, &before
	if _, err := store.UpdateStartOperation(t.Context(), previous); err != nil {
		t.Fatal(err)
	}
	ticket, err := r.startTicket(scenarioruntime.InstanceKey{Scenario: "alpha"}, StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	release, err := r.acquireScenarioLockWithMode("alpha", false, ticket)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	started := clock.Now()
	admitted := false
	r.deps.sleep = func(d time.Duration) {
		clock.Sleep(d)
		if admitted || clock.Now().Sub(started) <= attachGracePolicy.Timeout {
			return
		}
		admitted = true
		pid := os.Getpid()
		op, err := store.BeginStartOperation(t.Context(), scenarioruntime.StartOperation{Scenario: "alpha", OperationID: ticket.id, InitiatorPID: &pid})
		if err != nil {
			t.Fatal(err)
		}
		now := clock.Now()
		op.Status, op.FinishedAt, op.Error = scenarioruntime.StartOperationStatusFailed, &now, "late admission"
		if _, err := store.UpdateStartOperation(t.Context(), op); err != nil {
			t.Fatal(err)
		}
		release()
	}
	result, err := r.Start("alpha", StartOptions{})
	if err == nil || !strings.Contains(err.Error(), "late admission") || result.StartOperation == nil || result.StartOperation.OperationID != ticket.id {
		t.Fatalf("late receipt %+v: %v", result, err)
	}
}
