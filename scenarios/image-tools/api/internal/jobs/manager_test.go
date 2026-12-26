package jobs

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
	testdb "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
)

type modeTrackingExecutor struct {
	SQLExecutor
	mu     sync.Mutex
	writes []bool
}

type failTerminalUpdateExecutor struct {
	SQLExecutor
}

type failOnceProgressExecutor struct {
	SQLExecutor
	attempts atomic.Int32
}

func (e *failOnceProgressExecutor) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if strings.HasPrefix(strings.TrimSpace(strings.ToUpper(query)), "UPDATE JOBS") && len(args) > 2 && args[2] == "retry marker" {
		if e.attempts.Add(1) == 1 {
			return nil, errors.New("injected progress update failure")
		}
	}
	return e.SQLExecutor.ExecContext(ctx, query, args...)
}

func (e *failTerminalUpdateExecutor) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if strings.HasPrefix(strings.TrimSpace(strings.ToUpper(query)), "UPDATE JOBS") && len(args) > 0 {
		state, _ := args[0].(string)
		if state == string(StateFailed) || state == string(StateCanceled) {
			return nil, errors.New("injected terminal update failure")
		}
	}
	return e.SQLExecutor.ExecContext(ctx, query, args...)
}

func (e *modeTrackingExecutor) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if strings.HasPrefix(strings.TrimSpace(strings.ToUpper(query)), "INSERT INTO JOBS") || strings.HasPrefix(strings.TrimSpace(strings.ToUpper(query)), "UPDATE JOBS") {
		e.mu.Lock()
		e.writes = append(e.writes, database.IsTestMode(ctx))
		e.mu.Unlock()
	}
	return e.SQLExecutor.ExecContext(ctx, query, args...)
}

func newJobsDB(t *testing.T) *sql.DB {
	t.Helper()
	d := testdb.NewSQLite(t)
	if _, err := d.ExecContext(context.Background(), schemaSQL); err != nil {
		t.Fatalf("apply schema: %v", err)
	}
	return d
}

func TestListPageStableCursorAndInvalidCursor(t *testing.T) {
	db := newJobsDB(t)
	st := newStore(db)
	ctx := context.Background()
	newest := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	for _, job := range []Job{
		{ID: "a", Operation: "crop", Lane: LaneCPU, State: StateSucceeded, CreatedAt: newest},
		{ID: "b", Operation: "crop", Lane: LaneCPU, State: StateSucceeded, CreatedAt: newest},
		{ID: "c", Operation: "crop", Lane: LaneCPU, State: StateSucceeded, CreatedAt: newest.Add(-time.Second)},
	} {
		if err := st.insert(ctx, job); err != nil {
			t.Fatalf("insert %s: %v", job.ID, err)
		}
	}

	first, cursor, err := st.listPage(ctx, 2, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 2 || first[0].ID != "b" || first[1].ID != "a" || cursor == "" {
		t.Fatalf("first page = %#v, cursor %q", first, cursor)
	}
	second, next, err := st.listPage(ctx, 2, cursor)
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 1 || second[0].ID != "c" || next != "" {
		t.Fatalf("second page = %#v, next cursor %q", second, next)
	}
	if _, _, err := st.listPage(ctx, 2, "not-a-cursor"); !errors.Is(err, ErrInvalidListCursor) {
		t.Fatalf("invalid cursor error = %v", err)
	}
}

func startManager(t *testing.T, cfg Config) *Manager {
	t.Helper()
	m := New(newJobsDB(t), cfg)
	if err := m.Start(context.Background()); err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(m.Close)
	return m
}

func TestSubmitWaitSuccess(t *testing.T) {
	m := startManager(t, Config{
		Runner: func(ctx context.Context, j Job, emit func(int, string)) (Result, error) {
			emit(50, "halfway")
			return Result{Ref: "out/result.png"}, nil
		},
	})
	job, err := m.Submit(context.Background(), Spec{Operation: "resize", Lane: LaneCPU, EstimatedSeconds: 3})
	if err != nil {
		t.Fatal(err)
	}
	if job.State != StateQueued || job.EstimatedSeconds != 3 {
		t.Fatalf("submit returned %+v", job)
	}
	done, err := m.Wait(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if done.State != StateSucceeded || done.ResultRef != "out/result.png" || done.Progress != 100 {
		t.Fatalf("final job %+v", done)
	}
}

func TestRepeatedProgressDoesNotFloodSubscribersOrStorage(t *testing.T) {
	started, proceed := make(chan struct{}), make(chan struct{})
	tracked := &modeTrackingExecutor{SQLExecutor: newJobsDB(t)}
	clock := schedule.NewFake(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	m := New(tracked, Config{Clock: clock, Runner: func(_ context.Context, _ Job, emit func(int, string)) (Result, error) {
		close(started)
		<-proceed
		for i := 0; i < 1000; i++ {
			emit(25, "downloading")
		}
		clock.Advance(duplicateProgressInterval)
		emit(25, "downloading")
		emit(25, "verifying")
		return Result{Ref: "out/result"}, nil
	}})
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	job, err := m.Submit(context.Background(), Spec{Operation: "resize", Lane: LaneCPU})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	events, unsubscribe, err := m.Subscribe(t.Context(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer unsubscribe()
	tracked.mu.Lock()
	before := len(tracked.writes)
	tracked.mu.Unlock()
	close(proceed)
	if _, err := m.Wait(context.Background(), job.ID); err != nil {
		t.Fatal(err)
	}
	tracked.mu.Lock()
	writes := len(tracked.writes) - before
	tracked.mu.Unlock()
	if writes != 4 {
		t.Fatalf("progress, heartbeat and terminal writes = %d, want 4", writes)
	}
	var downloading, verifying int
	for event := range events {
		if event.Message == "downloading" {
			downloading++
		}
		if event.Message == "verifying" {
			verifying++
		}
	}
	if downloading != 2 || verifying != 1 {
		t.Fatalf("progress events: downloading=%d verifying=%d", downloading, verifying)
	}
}

func TestRepeatedProgressRetriesFailedPersistence(t *testing.T) {
	tracked := &failOnceProgressExecutor{SQLExecutor: newJobsDB(t)}
	m := New(tracked, Config{Runner: func(_ context.Context, _ Job, emit func(int, string)) (Result, error) {
		emit(25, "retry marker")
		emit(25, "retry marker")
		return Result{Ref: "out/result"}, nil
	}})
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	job, err := m.Submit(context.Background(), Spec{Operation: "resize", Lane: LaneCPU})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Wait(context.Background(), job.ID); err != nil {
		t.Fatal(err)
	}
	if attempts := tracked.attempts.Load(); attempts != 2 {
		t.Fatalf("progress persistence attempts = %d, want 2", attempts)
	}
}

func TestTestModeSubmissionKeepsAsyncWorkAndJobWritesRouted(t *testing.T) {
	db := newJobsDB(t)
	tracked := &modeTrackingExecutor{SQLExecutor: db}
	runnerMode := make(chan bool, 1)
	m := New(tracked, Config{Runner: func(ctx context.Context, job Job, _ func(int, string)) (Result, error) {
		runnerMode <- database.IsTestMode(ctx) && job.TestMode
		return Result{Ref: "out/routed.png"}, nil
	}})
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	job, err := m.Submit(database.WithTestMode(context.Background()), Spec{Operation: "text_to_image", Lane: LaneGPU})
	if err != nil {
		t.Fatal(err)
	}
	if !job.TestMode {
		t.Fatal("submitted job did not persist test-mode intent")
	}
	if _, err := m.Wait(context.Background(), job.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("primary route exposed a test job: %v", err)
	}
	done, err := m.Wait(database.WithTestMode(context.Background()), job.ID)
	if err != nil || done.State != StateSucceeded {
		t.Fatalf("wait job=%+v err=%v", done, err)
	}
	if ok := <-runnerMode; !ok {
		t.Fatal("async runner lost routed test mode")
	}
	var persisted bool
	if err := db.QueryRowContext(context.Background(), "SELECT test_mode FROM jobs WHERE id=?", job.ID).Scan(&persisted); err != nil || !persisted {
		t.Fatalf("persisted test_mode=%v err=%v", persisted, err)
	}
	tracked.mu.Lock()
	writes := append([]bool(nil), tracked.writes...)
	tracked.mu.Unlock()
	if len(writes) < 3 {
		t.Fatalf("observed only %d job writes", len(writes))
	}
	for i, testMode := range writes {
		if !testMode {
			t.Fatalf("job write %d did not carry test mode: %v", i, writes)
		}
	}
}

func TestClientOperationIDDeduplicatesAndRejectsChangedInput(t *testing.T) {
	var runs atomic.Int32
	m := startManager(t, Config{Runner: func(context.Context, Job, func(int, string)) (Result, error) {
		runs.Add(1)
		return Result{Ref: "out/one.png"}, nil
	}})
	spec := Spec{Operation: "text_to_image", Lane: LaneGPU, Payload: []byte(`{"prompt":"a red chair"}`), ClientOperationID: "op-1", RequestFingerprint: "sha256:a"}
	first, err := m.Submit(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.Submit(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID {
		t.Fatalf("duplicate created job %s; original %s", second.ID, first.ID)
	}
	if _, err := m.Wait(context.Background(), first.ID); err != nil {
		t.Fatal(err)
	}
	if runs.Load() != 1 {
		t.Fatalf("runner executed %d times", runs.Load())
	}
	spec.RequestFingerprint = "sha256:b"
	if _, err := m.Submit(context.Background(), spec); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("changed input error=%v", err)
	}
	readback, err := m.GetByClientOperation(context.Background(), "op-1")
	if err != nil || readback.ID != first.ID || readback.State != StateSucceeded {
		t.Fatalf("readback=%+v err=%v", readback, err)
	}
}

func TestExecutionTimeoutFailsInsteadOfReportingUserCancellation(t *testing.T) {
	m := startManager(t, Config{Runner: func(ctx context.Context, _ Job, _ func(int, string)) (Result, error) {
		<-ctx.Done()
		return Result{}, ctx.Err()
	}})
	job, err := m.Submit(context.Background(), Spec{Operation: "bounded", Lane: LaneCPU, ExecutionTimeoutSeconds: 1})
	if err != nil {
		t.Fatal(err)
	}
	final, err := m.Wait(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if final.State != StateFailed || final.Error != "execution time limit exceeded" {
		t.Fatalf("timeout reported as %+v", final)
	}
}

// releasingAdmit admits with a context its owner can end, the way a warm worker's
// reservation does when the engine releases it before the output review.
func releasingAdmit(end func(context.CancelCauseFunc)) func(context.Context, Job) (Admission, error) {
	return func(ctx context.Context, _ Job) (Admission, error) {
		admitted, cancel := context.WithCancelCause(ctx)
		end(cancel)
		return Admission{Context: admitted}, nil
	}
}

func TestOwnerReleasingTheAdmittedContextAfterAFinishedRunDoesNotFailTheJob(t *testing.T) {
	var cancel context.CancelCauseFunc
	m := startManager(t, Config{
		Admit: releasingAdmit(func(c context.CancelCauseFunc) { cancel = c }),
		Runner: func(context.Context, Job, func(int, string)) (Result, error) {
			cancel(context.Canceled) // inference done: the owner releases its reservation
			return Result{Ref: "out/reviewed.png"}, nil
		},
	})
	job, err := m.Submit(context.Background(), Spec{Operation: "face_swap", Lane: LaneCPU})
	if err != nil {
		t.Fatal(err)
	}
	final, err := m.Wait(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if final.State != StateSucceeded || final.ResultRef != "out/reviewed.png" {
		t.Fatalf("a deliberate release failed the job: %+v", final)
	}
}

// The reason a run failed is the whole error: the owner releasing its
// reservation afterwards is not a second cause and must not be appended.
func TestFailedRunKeepsItsOwnReasonWhenTheOwnerReleasesTheReservation(t *testing.T) {
	var cancel context.CancelCauseFunc
	m := startManager(t, Config{
		Admit: releasingAdmit(func(c context.CancelCauseFunc) { cancel = c }),
		Runner: func(context.Context, Job, func(int, string)) (Result, error) {
			cancel(context.Canceled)
			return Result{}, errors.New("this parser has no label for 'book'")
		},
	})
	job, err := m.Submit(context.Background(), Spec{Operation: "segment", Lane: LaneCPU})
	if err != nil {
		t.Fatal(err)
	}
	final, err := m.Wait(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if final.State != StateFailed || final.Error != "this parser has no label for 'book'" {
		t.Fatalf("the failure reason was altered: state=%s error=%q", final.State, final.Error)
	}
}

func TestFailedRunStillReportsALostLeaseAsItsCause(t *testing.T) {
	var cancel context.CancelCauseFunc
	m := startManager(t, Config{
		Admit: releasingAdmit(func(c context.CancelCauseFunc) { cancel = c }),
		Runner: func(context.Context, Job, func(int, string)) (Result, error) {
			cancel(errors.New("capacity renewal lost"))
			return Result{}, errors.New("sidecar killed")
		},
	})
	job, err := m.Submit(context.Background(), Spec{Operation: "segment", Lane: LaneCPU})
	if err != nil {
		t.Fatal(err)
	}
	final, err := m.Wait(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if final.State != StateFailed || !strings.Contains(final.Error, "sidecar killed") || !strings.Contains(final.Error, "capacity renewal lost") {
		t.Fatalf("a lost lease must be named beside the failure: %q", final.Error)
	}
}

func TestALostLeaseStillFailsAJobThatReturnedSuccess(t *testing.T) {
	var cancel context.CancelCauseFunc
	m := startManager(t, Config{
		Admit: releasingAdmit(func(c context.CancelCauseFunc) { cancel = c }),
		Runner: func(context.Context, Job, func(int, string)) (Result, error) {
			cancel(errors.New("capacity renewal lost"))
			return Result{Ref: "out/unreliable.png"}, nil
		},
	})
	job, err := m.Submit(context.Background(), Spec{Operation: "face_swap", Lane: LaneCPU})
	if err != nil {
		t.Fatal(err)
	}
	final, err := m.Wait(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if final.State != StateFailed || !strings.Contains(final.Error, "capacity renewal lost") {
		t.Fatalf("a lost lease must fail the job: %+v", final)
	}
}

func TestHeavyJobSnapshotTracksLiveWaitAndWatchConsumers(t *testing.T) {
	started := make(chan struct{})
	finish := make(chan struct{})
	m := startManager(t, Config{Runner: func(ctx context.Context, _ Job, _ func(int, string)) (Result, error) {
		close(started)
		select {
		case <-finish:
			return Result{}, nil
		case <-ctx.Done():
			return Result{}, ctx.Err()
		}
	}})
	job, err := m.Submit(context.Background(), Spec{Operation: "text_to_image", Lane: LaneGPU})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("heavy job did not start")
	}

	snapshot := m.HeavyJobSnapshot(context.Background())
	if !snapshot.Complete || len(snapshot.Jobs) != 1 || snapshot.Jobs[0].JobID != job.ID || snapshot.Jobs[0].OwnerID != "image-tools" || snapshot.Jobs[0].WaiterCount != 0 {
		t.Fatalf("initial owner snapshot = %+v", snapshot)
	}

	waitCtx, cancelWait := context.WithCancel(context.Background())
	waitDone := make(chan struct{})
	go func() { defer close(waitDone); _, _ = m.Wait(waitCtx, job.ID) }()
	watch, unsubscribe, err := m.Subscribe(t.Context(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if watch == nil {
		t.Fatal("watch channel is nil")
	}
	waitForWaiterCount(t, m, job.ID, 2)
	cancelWait()
	select {
	case <-waitDone:
	case <-time.After(time.Second):
		t.Fatal("canceled waiter did not return")
	}
	unsubscribe()
	waitForWaiterCount(t, m, job.ID, 0)
	close(finish)
	if final, err := m.Wait(context.Background(), job.ID); err != nil || final.State != StateSucceeded {
		t.Fatalf("job outcome after waiters left = %+v, %v", final, err)
	}
}

func waitForWaiterCount(t *testing.T, m *Manager, id string, want int) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		for _, job := range m.HeavyJobSnapshot(context.Background()).Jobs {
			if job.JobID == id && job.WaiterCount == want {
				return
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("waiter count did not reach %d: %+v", want, m.HeavyJobSnapshot(context.Background()))
}

func TestClientOperationIDSurvivesManagerRestart(t *testing.T) {
	db := newJobsDB(t)
	cfg := Config{Runner: func(context.Context, Job, func(int, string)) (Result, error) {
		return Result{Ref: "out/recovered.png"}, nil
	}}
	first := New(db, cfg)
	if err := first.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	accepted, err := first.Submit(context.Background(), Spec{Operation: "text_to_image", Lane: LaneCPU, ClientOperationID: "durable-op", RequestFingerprint: "fingerprint"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = first.Wait(context.Background(), accepted.ID); err != nil {
		t.Fatal(err)
	}
	first.Close()
	second := New(db, cfg)
	if err := second.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	recovered, err := second.GetByClientOperation(context.Background(), "durable-op")
	if err != nil || recovered.ID != accepted.ID || recovered.State != StateSucceeded {
		t.Fatalf("recovered=%+v err=%v", recovered, err)
	}
}

func TestOperationReadbackPreservesDatabaseFailure(t *testing.T) {
	db := newJobsDB(t)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	m := New(db, Config{Runner: func(context.Context, Job, func(int, string)) (Result, error) { return Result{}, nil }})
	if _, err := m.GetByClientOperation(context.Background(), "operation"); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("database failure was hidden as not found: %v", err)
	}
}

func TestSubmitWaitFailure(t *testing.T) {
	m := startManager(t, Config{
		Runner: func(ctx context.Context, j Job, emit func(int, string)) (Result, error) {
			return Result{}, errors.New("boom")
		},
	})
	job, _ := m.Submit(context.Background(), Spec{Operation: "upscale", Lane: LaneCPU})
	done, err := m.Wait(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if done.State != StateFailed || done.Error != "boom" {
		t.Fatalf("final job %+v", done)
	}
}

func TestFailedRunnerPersistsOnlyGatewayExecutionEvidence(t *testing.T) {
	evidence := `{"schema_version":1,"complete":false,"requested_variations":2,"variations":[{"index":0,"outcome":"succeeded","gateway_execution_id":"gw-1","gateway_status":"SUCCEEDED","cost_state":"known","cost_usd":0},{"index":1,"outcome":"outcome_unknown","gateway_execution_id":"gw-2","cost_state":"unknown"}]}`
	m := startManager(t, Config{Runner: func(context.Context, Job, func(int, string)) (Result, error) {
		return Result{Ref: "out/should-not-surface.png", Meta: map[string]string{
			MetaGatewayExecutionEvidence: evidence,
			"cost_usd":                   "0",
			"cost_provenance":            "provider_reported_v1",
			"result_refs":                "out/a.png,out/b.png",
			"unrelated_backend_metadata": "must-not-copy",
		}}, errors.New("second variation failed")
	}})
	job, err := m.Submit(context.Background(), Spec{Operation: "text_to_image", Lane: LaneCPU})
	if err != nil {
		t.Fatal(err)
	}
	final, err := m.Wait(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if final.State != StateFailed || final.ResultRef != "" {
		t.Fatalf("failed job state/ref = %s/%q", final.State, final.ResultRef)
	}
	// Runner metadata is narrowed to the gateway evidence; the only fact the
	// manager adds is whose fault the failure was.
	if len(final.Meta) != 2 || final.Meta[MetaGatewayExecutionEvidence] != evidence || final.Meta[MetaFailureKind] != string(FailureFault) {
		t.Fatalf("failed metadata = %#v", final.Meta)
	}
	loaded, err := m.st.get(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.State != StateFailed || loaded.ResultRef != "" || loaded.Meta[MetaGatewayExecutionEvidence] != evidence {
		t.Fatalf("persisted job = %+v", loaded)
	}
}

func TestCanceledRunnerPersistsGatewayEvidence(t *testing.T) {
	started := make(chan struct{})
	evidence := `{"schema_version":1,"complete":false,"requested_variations":1,"variations":[{"index":0,"outcome":"outcome_unknown","gateway_execution_id":"gw-canceled","cost_state":"unknown"}]}`
	m := startManager(t, Config{Runner: func(ctx context.Context, _ Job, _ func(int, string)) (Result, error) {
		close(started)
		<-ctx.Done()
		return Result{Meta: map[string]string{MetaGatewayExecutionEvidence: evidence}}, ctx.Err()
	}})
	job, err := m.Submit(context.Background(), Spec{Operation: "text_to_image", Lane: LaneCPU})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	if err := m.Cancel(t.Context(), job.ID); err != nil {
		t.Fatal(err)
	}
	final, err := m.Wait(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if final.State != StateCanceled || final.ResultRef != "" || final.Meta[MetaGatewayExecutionEvidence] != evidence {
		t.Fatalf("canceled job = %+v", final)
	}
}

func TestTerminalUpdateFailureDoesNotClaimDurableEvidence(t *testing.T) {
	db := newJobsDB(t)
	wrapped := &failTerminalUpdateExecutor{SQLExecutor: db}
	evidence := `{"schema_version":1,"complete":false,"requested_variations":1,"variations":[{"index":0,"outcome":"failed","cost_state":"unknown"}]}`
	m := New(wrapped, Config{Runner: func(context.Context, Job, func(int, string)) (Result, error) {
		return Result{Meta: map[string]string{MetaGatewayExecutionEvidence: evidence}}, errors.New("failed")
	}})
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	job, err := m.Submit(context.Background(), Spec{Operation: "text_to_image", Lane: LaneCPU})
	if err != nil {
		t.Fatal(err)
	}
	final, err := m.Wait(context.Background(), job.ID)
	if err == nil || !strings.Contains(err.Error(), "terminal update failure") {
		t.Fatalf("terminal persistence failure was hidden: %v", err)
	}
	if final.State != StateFailed || final.Meta[MetaGatewayExecutionEvidence] != evidence {
		t.Fatalf("in-memory terminal result = %+v", final)
	}
	loaded, err := m.st.get(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.State != StateRunning || loaded.Meta[MetaGatewayExecutionEvidence] != "" {
		t.Fatalf("expected previous durable RUNNING row after injected failed update; got %+v", loaded)
	}
}

func TestCancelRunningJob(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	m := startManager(t, Config{
		Runner: func(ctx context.Context, j Job, emit func(int, string)) (Result, error) {
			close(started)
			select {
			case <-ctx.Done():
				return Result{}, ctx.Err()
			case <-release:
				return Result{Ref: "done"}, nil
			}
		},
	})
	job, _ := m.Submit(context.Background(), Spec{Operation: "generate", Lane: LaneGPU})
	<-started
	if err := m.Cancel(t.Context(), job.ID); err != nil {
		t.Fatal(err)
	}
	done, err := m.Wait(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if done.State != StateCanceled {
		t.Fatalf("want canceled, got %+v", done)
	}
	close(release)
}

func TestCancelQueuedJob(t *testing.T) {
	// Use one local slot so the second local job stays queued.
	block := make(chan struct{})
	m := startManager(t, Config{
		CPUWorkers: 1,
		Runner: func(ctx context.Context, j Job, emit func(int, string)) (Result, error) {
			if j.Operation == "blocker" {
				<-block
			}
			return Result{Ref: "ok"}, nil
		},
	})
	blocker, _ := m.Submit(context.Background(), Spec{Operation: "blocker", Lane: LaneGPU})
	queued, _ := m.Submit(context.Background(), Spec{Operation: "queued", Lane: LaneGPU})

	if err := m.Cancel(t.Context(), queued.ID); err != nil {
		t.Fatal(err)
	}
	done, err := m.Wait(context.Background(), queued.ID)
	if err != nil {
		t.Fatal(err)
	}
	if done.State != StateCanceled {
		t.Fatalf("queued cancel: %+v", done)
	}
	if done.ResultRef != "" || len(done.Meta) != 0 {
		t.Fatalf("queued cancellation unexpectedly has result metadata: %+v", done)
	}
	close(block)
	if _, err := m.Wait(context.Background(), blocker.ID); err != nil {
		t.Fatal(err)
	}
}

// Local model jobs share the configured ceiling instead of a serial lane.
func TestLocalModelsCanRunConcurrently(t *testing.T) {
	var concurrent, maxConcurrent int32
	var mu sync.Mutex
	gate := make(chan struct{})
	m := startManager(t, Config{
		CPUWorkers: 4,
		Runner: func(ctx context.Context, j Job, emit func(int, string)) (Result, error) {
			c := atomic.AddInt32(&concurrent, 1)
			mu.Lock()
			if c > maxConcurrent {
				maxConcurrent = c
			}
			mu.Unlock()
			<-gate
			atomic.AddInt32(&concurrent, -1)
			return Result{Ref: "ok"}, nil
		},
	})
	ids := make([]string, 3)
	for i := range ids {
		j, _ := m.Submit(context.Background(), Spec{Operation: "gpu", Lane: LaneGPU})
		ids[i] = j.ID
	}
	// Give the worker a moment to pick up; then release all.
	time.Sleep(50 * time.Millisecond)
	close(gate)
	for _, id := range ids {
		if _, err := m.Wait(context.Background(), id); err != nil {
			t.Fatal(err)
		}
	}
	if maxConcurrent != 3 {
		t.Fatalf("admitted local models ran %d concurrently, want 3", maxConcurrent)
	}
}

// CPU lane must run multiple jobs concurrently.
func TestCPUConcurrent(t *testing.T) {
	const n = 4
	var running int32
	reached := make(chan struct{}, n)
	gate := make(chan struct{})
	m := startManager(t, Config{
		CPUWorkers: n,
		Runner: func(ctx context.Context, j Job, emit func(int, string)) (Result, error) {
			atomic.AddInt32(&running, 1)
			reached <- struct{}{}
			<-gate
			return Result{Ref: "ok"}, nil
		},
	})
	ids := make([]string, n)
	for i := range ids {
		j, _ := m.Submit(context.Background(), Spec{Operation: "cpu", Lane: LaneCPU})
		ids[i] = j.ID
	}
	// All n should reach the runner concurrently.
	for i := 0; i < n; i++ {
		select {
		case <-reached:
		case <-time.After(2 * time.Second):
			t.Fatalf("only %d of %d CPU jobs started concurrently", atomic.LoadInt32(&running), n)
		}
	}
	close(gate)
	for _, id := range ids {
		if _, err := m.Wait(context.Background(), id); err != nil {
			t.Fatal(err)
		}
	}
}

// A waiter giving up (ctx canceled) must NOT cancel the job — it keeps running
// server-side and completes (the disconnect-survival property).
func TestWaitGiveUpDoesNotCancelJob(t *testing.T) {
	release := make(chan struct{})
	m := startManager(t, Config{
		Runner: func(ctx context.Context, j Job, emit func(int, string)) (Result, error) {
			<-release
			return Result{Ref: "survived"}, nil
		},
	})
	job, _ := m.Submit(context.Background(), Spec{Operation: "slow", Lane: LaneCPU})

	waitCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := m.Wait(waitCtx, job.ID); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline exceeded, got %v", err)
	}
	// Job still running; complete it and confirm success.
	close(release)
	done, err := m.Wait(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if done.State != StateSucceeded || done.ResultRef != "survived" {
		t.Fatalf("job should have survived the waiter giving up: %+v", done)
	}
}

func TestProgressSubscribe(t *testing.T) {
	gate := make(chan struct{})
	m := startManager(t, Config{
		Runner: func(ctx context.Context, j Job, emit func(int, string)) (Result, error) {
			emit(25, "quarter")
			<-gate
			emit(75, "three-quarter")
			return Result{Ref: "ok"}, nil
		},
	})
	job, _ := m.Submit(context.Background(), Spec{Operation: "x", Lane: LaneCPU})
	ch, unsub, err := m.Subscribe(t.Context(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer unsub()

	var sawTerminal bool
	var maxProgress int
	done := make(chan struct{})
	go func() {
		for ev := range ch {
			if ev.Progress > maxProgress {
				maxProgress = ev.Progress
			}
			if ev.State.Terminal() {
				sawTerminal = true
			}
		}
		close(done)
	}()
	close(gate)
	<-done
	if !sawTerminal {
		t.Fatal("expected a terminal event on the stream")
	}
	if maxProgress < 75 {
		t.Fatalf("expected to observe progress >= 75, got %d", maxProgress)
	}
}

// Durability: a job left non-terminal by a prior process is recovered as failed.
func TestRecoveryMarksOrphansFailed(t *testing.T) {
	d := newJobsDB(t)
	st := newStore(d)
	now := time.Now()
	orphan := Job{ID: "orphan-1", Operation: "generate", Lane: LaneGPU, State: StateRunning, CreatedAt: now}
	if err := st.insert(context.Background(), orphan); err != nil {
		t.Fatal(err)
	}

	m := New(d, Config{Runner: func(context.Context, Job, func(int, string)) (Result, error) { return Result{}, nil }})
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer m.Close()

	got, err := m.Get(context.Background(), "orphan-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.State != StateFailed || got.Error == "" {
		t.Fatalf("orphan not recovered: %+v", got)
	}
}

func TestSubmitBeforeStart(t *testing.T) {
	m := New(newJobsDB(t), Config{Runner: func(context.Context, Job, func(int, string)) (Result, error) { return Result{}, nil }})
	if _, err := m.Submit(context.Background(), Spec{Operation: "x"}); !errors.Is(err, ErrNotStarted) {
		t.Fatalf("want ErrNotStarted, got %v", err)
	}
}

// A backend's record of the run has to survive the trip through the store, or
// the cost of a cloud generation is knowable only inside the goroutine that
// paid for it. This asserts the round trip rather than the in-memory hand-off:
// Get reads back through SQLite, which is where the fact would be lost.
func TestRunRecordSurvivesTheStore(t *testing.T) {
	m := startManager(t, Config{
		Runner: func(ctx context.Context, j Job, emit func(int, string)) (Result, error) {
			return Result{Ref: "out/gen.png", Meta: map[string]string{
				"model":    "openrouter-image",
				"tier":     "byok-cloud",
				"cost_usd": "0.042",
			}}, nil
		},
	})
	job, err := m.Submit(context.Background(), Spec{Operation: "text_to_image", Lane: LaneGPU})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Wait(context.Background(), job.ID); err != nil {
		t.Fatal(err)
	}
	persisted, err := m.Get(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := persisted.Meta["cost_usd"]; got != "0.042" {
		t.Fatalf("cost_usd = %q, want 0.042 (run record: %v)", got, persisted.Meta)
	}
	if got := persisted.Meta["model"]; got != "openrouter-image" {
		t.Fatalf("model = %q, want openrouter-image", got)
	}
}

// A runner that reports nothing must leave no record, so a caller can tell
// "this route cost nothing" from "nobody reported a cost". Recording an empty
// map as {} would erase that distinction at the first read.
func TestARunnerThatReportsNothingLeavesNoRecord(t *testing.T) {
	m := startManager(t, Config{
		Runner: func(ctx context.Context, j Job, emit func(int, string)) (Result, error) {
			return Result{Ref: "out/resize.png"}, nil
		},
	})
	job, err := m.Submit(context.Background(), Spec{Operation: "resize", Lane: LaneCPU})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Wait(context.Background(), job.ID); err != nil {
		t.Fatal(err)
	}
	persisted, err := m.Get(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.Meta != nil {
		t.Fatalf("meta = %v, want nil for a runner that reported nothing", persisted.Meta)
	}
}

// TestNetworkLaneDoesNotQueueBehindGPU is the F7 regression: a remote-tier job
// must run while a local job holds the single serialized local worker.
func TestNetworkLaneDoesNotQueueBehindGPU(t *testing.T) {
	ctx := context.Background()
	gpuStarted := make(chan struct{})
	releaseGPU := make(chan struct{})
	m := startManager(t, Config{
		NetworkWorkers: 2,
		Runner: func(_ context.Context, j Job, _ func(int, string)) (Result, error) {
			if j.Lane == LaneNetwork {
				return Result{Ref: "out/net.png"}, nil
			}
			close(gpuStarted)
			<-releaseGPU
			return Result{Ref: "out/gpu.png"}, nil
		},
	})

	gpu, err := m.Submit(ctx, Spec{Operation: "text_to_image", Lane: LaneGPU})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-gpuStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("gpu job never started")
	}

	netJob, err := m.Submit(ctx, Spec{Operation: "text_to_image", Lane: LaneNetwork})
	if err != nil {
		t.Fatal(err)
	}
	if netJob.Lane != LaneNetwork {
		t.Fatalf("lane = %s, want network", netJob.Lane)
	}
	done, err := m.Wait(ctx, netJob.ID)
	if err != nil {
		t.Fatalf("network job did not finish behind a blocked gpu job: %v", err)
	}
	if done.State != StateSucceeded {
		t.Fatalf("network job state = %s", done.State)
	}

	close(releaseGPU)
	if _, err := m.Wait(ctx, gpu.ID); err != nil {
		t.Fatalf("gpu wait: %v", err)
	}
}

func TestListManagedOutputsReturnsOnlySucceededManagedResultsOldestFirst(t *testing.T) {
	m := startManager(t, Config{Runner: func(ctx context.Context, j Job, emit func(int, string)) (Result, error) {
		return Result{}, nil
	}})
	mustRecord := func(ref string, runErr error) {
		t.Helper()
		if _, err := m.RecordContext(t.Context(), Spec{Operation: "resize", Lane: LaneCPU}, ref, runErr); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	mustRecord("out/first.png", nil)
	mustRecord("/home/user/owned.png", nil)
	mustRecord("input/source.png", nil)
	mustRecord("", errors.New("boom"))
	mustRecord("out/second.png", nil)

	got, err := m.ListManagedOutputs(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ResultRef != "out/first.png" || got[1].ResultRef != "out/second.png" {
		refs := make([]string, 0, len(got))
		for _, j := range got {
			refs = append(refs, j.ResultRef)
		}
		t.Fatalf("managed outputs = %v, want [out/first.png out/second.png]", refs)
	}
	active, err := m.ListActive(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 0 {
		t.Fatalf("recorded jobs are terminal; active = %d", len(active))
	}
}

// A run that loses GPU memory to another process says nothing about the model: the job
// returns to the queue once, after a backoff, and runs again instead of failing for a
// user who waited for it. A second loss fails it, as a capacity failure.
func TestRunThatLosesCapacityRunsAgainOnceThenFails(t *testing.T) {
	lost := Kinded(FailureCapacity, errors.New("CUDA out of memory\nGPU memory held when it failed: pid 7"))
	var runs atomic.Int32
	clock := schedule.NewFake(time.Date(2026, 11, 23, 9, 0, 0, 0, time.UTC))
	m := startManager(t, Config{
		Clock: clock,
		Runner: func(context.Context, Job, func(int, string)) (Result, error) {
			if runs.Add(1) <= 2 {
				return Result{}, lost
			}
			return Result{Ref: "out/ok"}, nil
		},
	})
	job, err := m.Submit(context.Background(), Spec{Operation: "model", Lane: LaneGPU})
	if err != nil {
		t.Fatal(err)
	}
	waitFor := func(what string, ok func(Job) bool) Job {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for {
			current, _ := m.Get(context.Background(), job.ID)
			if ok(current) {
				return current
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: %+v (runs=%d)", what, current, runs.Load())
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	queued := waitFor("not requeued after the lost run", func(j Job) bool { return j.State == StateQueued && runs.Load() == 1 })
	if queued.Meta[MetaCapacityRetries] != "1" || !strings.Contains(queued.Meta[MetaCapacityRetryReason], "CUDA out of memory") || strings.Contains(queued.Meta[MetaCapacityRetryReason], "\n") {
		t.Fatalf("retry not recorded: %+v", queued.Meta)
	}
	// Backoff: nothing runs until the wait has passed.
	clock.Advance(runCapacityBackoff - time.Second)
	clock.Tick()
	time.Sleep(150 * time.Millisecond)
	if runs.Load() != 1 {
		t.Fatalf("the job ran again before its backoff (runs=%d)", runs.Load())
	}
	clock.Advance(time.Second)
	clock.Tick()
	failed := waitFor("second loss did not fail the job", func(j Job) bool { return j.State == StateFailed })
	if runs.Load() != 2 || failed.Meta[MetaFailureKind] != string(FailureCapacity) {
		t.Fatalf("want 2 runs and a capacity failure: runs=%d meta=%+v", runs.Load(), failed.Meta)
	}
	if failed.Meta[MetaCapacityRetries] != "1" {
		t.Fatalf("the failed job lost its retry record: %+v", failed.Meta)
	}
}

func TestRunThatLosesCapacityThenSucceedsKeepsTheRetryRecord(t *testing.T) {
	var runs atomic.Int32
	clock := schedule.NewFake(time.Date(2026, 11, 23, 9, 0, 0, 0, time.UTC))
	m := startManager(t, Config{
		Clock: clock,
		Runner: func(context.Context, Job, func(int, string)) (Result, error) {
			if runs.Add(1) == 1 {
				return Result{}, Kinded(FailureCapacity, errors.New("CUDA out of memory"))
			}
			return Result{Ref: "out/ok", Meta: map[string]string{"backend": "diffusers"}}, nil
		},
	})
	job, err := m.Submit(context.Background(), Spec{Operation: "model", Lane: LaneGPU})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		current, _ := m.Get(context.Background(), job.ID)
		if current.State == StateQueued && runs.Load() == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not requeued: %+v", current)
		}
		time.Sleep(5 * time.Millisecond)
	}
	clock.Advance(runCapacityBackoff)
	clock.Tick()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	final, err := m.Wait(ctx, job.ID)
	if err != nil || final.State != StateSucceeded || final.Meta[MetaCapacityRetries] != "1" || final.Meta["backend"] != "diffusers" {
		t.Fatalf("final=%+v err=%v", final, err)
	}
}

func TestGPUOOMCPUPreferenceSurvivesCapacityRequeue(t *testing.T) {
	clock := schedule.NewFake(time.Date(2026, 11, 23, 9, 0, 0, 0, time.UTC))
	var runs atomic.Int32
	admissions := make(chan Job, 2)
	m := startManager(t, Config{Clock: clock, Admit: func(ctx context.Context, job Job) (Admission, error) {
		admissions <- job
		return Admission{Context: ctx}, nil
	}, Runner: func(context.Context, Job, func(int, string)) (Result, error) {
		if runs.Add(1) == 1 {
			return Result{}, Kinded(FailureCapacity, errors.Join(errors.New("CUDA out of memory"), ErrRetryOnCPU))
		}
		return Result{Ref: "out/ok"}, nil
	}})
	job, err := m.Submit(context.Background(), Spec{Operation: "model", Lane: LaneGPU})
	if err != nil {
		t.Fatal(err)
	}
	<-admissions
	deadline := time.Now().Add(3 * time.Second)
	for {
		current, _ := m.Get(context.Background(), job.ID)
		if current.State == StateQueued && current.Meta[MetaCapacityRetryDevice] == "cpu" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not queued with CPU preference: %+v", current)
		}
		time.Sleep(5 * time.Millisecond)
	}
	clock.Advance(runCapacityBackoff)
	clock.Tick()
	select {
	case next := <-admissions:
		if next.Meta[MetaCapacityRetryDevice] != "cpu" {
			t.Fatalf("retry admission lost preference: %+v", next.Meta)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("retry admission did not start")
	}
	result, err := m.Wait(context.Background(), job.ID)
	if err != nil || result.State != StateSucceeded || result.Meta[MetaCapacityRetryDevice] != "cpu" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}
