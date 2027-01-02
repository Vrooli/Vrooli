package jobs

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
	"image-tools/internal/access"
)

// A queued job could go hours before the next update.
func TestSubscribeReplaysQueuedJob(t *testing.T) {
	ctx := t.Context()
	m := startManager(t, Config{Runner: noWork, Resumable: always})
	if err := m.Quiesce(ctx); err != nil {
		t.Fatal(err)
	}
	j, err := m.Submit(ctx, Spec{Operation: "queued"})
	if err != nil {
		t.Fatal(err)
	}
	ch, cancel, err := m.Subscribe(ctx, j.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	select {
	case first := <-ch:
		if first.JobID != j.ID || first.State != StateQueued {
			t.Fatalf("replay = %+v", first)
		}
	default:
		t.Fatal("subscription did not replay the current state")
	}
}

func TestCancelWaitsForCleanupBeforeReportingCanceled(t *testing.T) {
	ctx := t.Context()
	release, entered := make(chan struct{}), make(chan struct{})
	m := startManager(t, Config{Runner: func(ctx context.Context, _ Job, _ func(int, string)) (Result, error) {
		close(entered)
		<-ctx.Done()
		<-release
		return Result{}, ctx.Err()
	}})
	defer close(release)
	j, err := m.Submit(ctx, Spec{Operation: "busy"})
	if err != nil {
		t.Fatal(err)
	}
	<-entered
	if err := m.Cancel(ctx, j.ID); err != nil {
		t.Fatal(err)
	}
	if got := state(t, m, j.ID); got.State != StateCanceling || got.Message == "canceled" {
		t.Fatalf("reported completion while still releasing resources: %s, %s", got.State, got.Message)
	}
}

func TestWaitCannotReturnAnOrphanAsSuccess(t *testing.T) {
	ctx := t.Context()
	st := newStore(newJobsDB(t))
	job := Job{ID: "orphan", Operation: "resize", State: StateQueued, CreatedAt: time.Now()}
	if err := st.insert(ctx, job); err != nil {
		t.Fatal(err)
	}
	m := New(st.db, Config{})
	if got, err := m.Wait(ctx, job.ID); err == nil {
		t.Fatalf("returned nonterminal job from Wait: %+v", got)
	}
}

func TestInlineFailureCarriesTheSameKindAsAsyncFailure(t *testing.T) {
	m := startManager(t, Config{Runner: noWork})
	j, err := m.RecordContext(t.Context(), Spec{Operation: "crop"}, "", Kinded(FailureInvalidInput, errors.New("invalid size")))
	if err != nil || j.Meta[MetaFailureKind] != string(FailureInvalidInput) {
		t.Fatalf("got %+v, %v", j, err)
	}
}

func TestActivityPutsAllLiveJobsBeforeCompletionHistoryWithinPartition(t *testing.T) {
	m := startManager(t, Config{Runner: noWork})
	now := time.Now()
	for i, id := range []string{"paused", "downloading", "two", "one", "foreign", "test"} {
		ctx := t.Context()
		j := Job{ID: id, State: StateQueued, CreatedAt: now.Add(time.Duration(i) * time.Hour), Operation: "resize"}
		switch id {
		case "foreign":
			ctx = access.WithOwner(ctx, "someone-else")
		case "test":
			ctx = database.WithTestMode(ctx)
			j.TestMode = true
		case "one", "two":
			j.State = StateSucceeded
			finished := now.Add((9 * time.Hour) - time.Duration(i)*time.Minute)
			j.FinishedAt = &finished
		case "downloading":
			j.State = StateRunning
		case "paused":
			j.Meta = map[string]string{scheduleKey: "paused"}
		}
		if err := m.st.insert(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	got, cursor, err := m.ActivityPage(t.Context(), 1, "")
	if err != nil || len(got) != 3 || got[0].ID != "paused" || got[1].ID != "downloading" || got[2].ID != "two" || cursor == "" {
		t.Fatalf("activity = %+v cursor %q err %v", got, cursor, err)
	}
	if _, _, err := m.ListPage(t.Context(), 1, cursor); !errors.Is(err, ErrInvalidListCursor) {
		t.Fatal("used activity cursor for regular job list")
	}
	last, next, err := m.ActivityPage(t.Context(), 1, cursor)
	if err != nil || len(last) != 1 || last[0].ID != "one" || next != "" {
		t.Fatalf("second page = %+v cursor %q err %v", last, next, err)
	}
}

func TestRefusalKeepsBudgetFailureSeparateFromOutputReview(t *testing.T) {
	capErr := Refused("spending", errors.New("limit"))
	offline := Refused("spending_unavailable", fmt.Errorf("ledger: %w", capErr))
	if !errors.Is(offline, capErr) || KindOf(offline) != FailureRefused || Refused("unknown", nil) != nil {
		t.Fatal("refusal lost the policy cause")
	}
	m := startManager(t, Config{Runner: func(context.Context, Job, func(int, string)) (Result, error) {
		return Result{}, fmt.Errorf("check: %w", offline)
	}})
	j, err := m.Submit(t.Context(), Spec{Operation: "test"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := m.Wait(t.Context(), j.ID)
	if err != nil || got.State != StateFailed || got.Meta[MetaFailureKind] != "refused" || got.Meta["refusal_reason"] != "spending_unavailable" {
		t.Fatalf("result = %+v, %v", got, err)
	}
	saved, err := m.st.get(t.Context(), j.ID)
	if err != nil || saved.Meta["refusal_reason"] != "spending_unavailable" {
		t.Fatalf("receipt = %+v, %v", saved, err)
	}
}

func TestFailedTerminalWriteCannotPublishAnUnsavedVerdict(t *testing.T) {
	ctx := t.Context()
	m := New(&failTerminalUpdateExecutor{SQLExecutor: newJobsDB(t)}, Config{Runner: noWork, Resumable: always})
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.Quiesce(ctx); err != nil {
		t.Fatal(err)
	}
	job, err := m.Submit(ctx, Spec{Operation: "resize"})
	if err != nil {
		t.Fatal(err)
	}
	ch, cancel, err := m.Subscribe(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	if err := m.Cancel(ctx, job.ID); err == nil {
		t.Fatal("injected failed write did not fail")
	}
	for event := range ch {
		if event.State.Terminal() {
			t.Errorf("unsaved terminal event = %v", event)
		}
	}
	if _, unsubscribe, err := m.Subscribe(ctx, job.ID); err == nil {
		unsubscribe()
		t.Error("replayed unsaved terminal event")
	}
	if _, err := m.Get(ctx, job.ID); err == nil {
		t.Error("Get claimed the terminal state was saved")
	}
	if _, err := m.Wait(ctx, job.ID); err == nil {
		t.Error("Wait claimed the terminal state was saved")
	}
}
