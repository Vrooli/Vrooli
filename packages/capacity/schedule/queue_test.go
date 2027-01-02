package schedule

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	ledger "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/hostinventory"
	capacity "github.com/vrooli/vrooli/packages/capacity"
)

// eventually waits for something another goroutine makes true.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("never happened: %s", what)
}

// A sender that never heard the answer sends again, perhaps much later. It gets
// the first record and its outcome, and nothing runs twice.
func TestAnIDIsRememberedForGood(t *testing.T) {
	h := newGrantHarness(t, Policy{Mode: ModeOn})
	ctx := context.Background()
	h.submit(t, jobSpec("render-1", "embed", "owner"))
	h.mustTick(t)

	h.clock.Advance(DetailsKept + time.Hour)
	if _, err := h.store.DropDetails(ctx, h.clock.Now().Add(-DetailsKept)); err != nil {
		t.Fatal(err)
	}
	again, created, err := h.store.Submit(ctx, jobSpec("render-1", "embed", "someone-else"))
	if err != nil || created {
		t.Fatalf("second submit created=%t err=%v, want the first record", created, err)
	}
	if again.State != StateCompleted || again.Owner != "owner" {
		t.Fatalf("second submit = %s of %s, want the first job's outcome", again.State, again.Owner)
	}
	if result := h.mustTick(t); result.Started != 0 {
		t.Fatalf("tick = %+v, want nothing to run twice", result)
	}
}

func TestDroppedDetailsKeepTheOutcome(t *testing.T) {
	store, clock := newTestStore(t)
	ctx := context.Background()
	secret := jobSpec("old", KindCommand, "owner", func(j *Job) {
		j.Command = &Command{Argv: []string{"true"}, Env: map[string]string{"TOKEN": "x"}}
	})
	if err := submitAll(store, secret, jobSpec("waiting", "embed", "owner", func(j *Job) { j.PayloadRef = "ref" })); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Cancel(ctx, "old", "not needed"); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Hour)
	if n, err := store.DropDetails(ctx, clock.Now()); err != nil || n != 1 {
		t.Fatalf("dropped %d, %v; want only the finished job", n, err)
	}
	if job := mustGet(t, store, "old"); job.Command != nil || job.State != StateCanceled || job.LastReason != "not needed" {
		t.Fatalf("job = %+v, want its outcome without its command", job)
	}
	if job := mustGet(t, store, "waiting"); job.PayloadRef != "ref" {
		t.Fatal("a waiting job lost its payload")
	}
}

func TestSubmitNextQueuesOneRoundAtATime(t *testing.T) {
	store, _ := newTestStore(t)
	ctx := context.Background()
	next := func() (string, bool) {
		t.Helper()
		job, created, err := store.SubmitNext(ctx, jobSpec("train", "embed", "owner"))
		if err != nil {
			t.Fatal(err)
		}
		return job.ID, created
	}
	for _, want := range []string{"train", "train#2", "train#3"} {
		if id, created := next(); id != want || !created {
			t.Fatalf("round = %s created=%t, want a new %s", id, created, want)
		}
		if id, created := next(); id != want || created {
			t.Fatalf("a second press = %s created=%t, want the waiting %s", id, created, want)
		}
		if _, err := store.Cancel(ctx, want, "done with it"); err != nil {
			t.Fatal(err)
		}
	}
}

// Programs on one host are updated at different times and share the queue.
func TestStoreAddsColumnsToAQueueThatHoldsWork(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schedule.db")
	ctx := context.Background()
	store, err := NewStore(ctx, Config{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if err := submitAll(store, jobSpec("kept", "embed", "owner")); err != nil {
		t.Fatal(err)
	}
	store.Close()
	db, err := sql.Open("sqlite", buildDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, column := range addedColumns {
		if _, err := db.Exec("ALTER TABLE " + column.table + " DROP COLUMN " + column.name); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()

	store, err = NewStore(ctx, Config{Path: path})
	if err != nil {
		t.Fatalf("open a queue an older program made: %v", err)
	}
	defer store.Close()
	if job := mustGet(t, store, "kept"); job.State != StateQueued || job.Start != StartQuiet || job.LimitSeconds != 0 {
		t.Fatalf("job = %+v, want it waiting for a quiet spell without a limit", job)
	}
}

// A program that knows only the older columns keeps using a queue this one has
// opened: it finds the version it expects, and its own statements still work.
func TestAnOlderProgramKeepsUsingTheQueue(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schedule.db")
	ctx := context.Background()
	store, err := NewStore(ctx, Config{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := submitAll(store, jobSpec("new", "embed", "owner", func(j *Job) { j.Start = StartNow; j.LimitSeconds = 60 })); err != nil {
		t.Fatal(err)
	}
	old, err := sql.Open("sqlite", buildDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	var version int
	if err := old.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 2 {
		t.Fatalf("version = %d, %v; older programs refuse anything but 2", version, err)
	}
	const jobColumns = `job_id, kind, owner, series, tier, ram_bytes, cpu_milli, vram_bytes, gpu_uuid,
		no_reclaim, self_admits, command, model_affinity, est_seconds, est_items, est_tokens,
		value, not_before_at, deadline_at, batch_key, max_batch, max_attempts,
		payload_ref, checkpoint, state, attempts, leases, deferrals, hold, last_reason,
		lease_owner, lease_expires_at, created_at, updated_at, started_at, finished_at`
	for _, statement := range []string{
		`INSERT INTO schedule_jobs (` + jobColumns + `) SELECT 'old', ` + strings.TrimPrefix(jobColumns, "job_id,") + ` FROM schedule_jobs WHERE job_id = 'new'`,
		`UPDATE schedule_jobs SET state = 'running', attempts = 1, leases = 1, lease_owner = 'older', lease_expires_at = '2099-01-01T00:00:00.000000000Z', started_at = created_at WHERE job_id = 'old'`,
		`INSERT INTO schedule_runs (run_id, job_id, kind, owner, series, tier, model_affinity, started_at,
			estimated_seconds, actual_seconds, items, tokens, model_load, outcome)
			SELECT 'older-run', job_id, kind, owner, series, tier, model_affinity, started_at, 1, 0, 0, 0, 0, 'running' FROM schedule_jobs WHERE job_id = 'old'`,
	} {
		if _, err := old.Exec(statement); err != nil {
			t.Fatalf("an older program's statement: %v", err)
		}
	}
	var state string
	if err := old.QueryRow(`SELECT state FROM (SELECT ` + jobColumns + ` FROM schedule_jobs) WHERE job_id = 'new'`).Scan(&state); err != nil || state != "queued" {
		t.Fatalf("it reads %q, %v", state, err)
	}
	if job := mustGet(t, store, "old"); job.State != StateRunning || job.Start != StartQuiet || job.LimitSeconds != 0 {
		t.Fatalf("its job = %+v, want it running with the older behaviour", job)
	}
	if job := mustGet(t, store, "new"); job.Start != StartNow || job.LimitSeconds != 60 {
		t.Fatalf("the newer job lost its settings: %+v", job)
	}
}

func TestAPersonsMomentReachesTheStartRule(t *testing.T) {
	h := newGrantHarness(t, Policy{Mode: ModeOn})
	ctx := context.Background()
	h.submit(t,
		jobSpec("quiet", "embed", "owner"),
		jobSpec("now", "embed", "owner", func(j *Job) { j.Start = StartNow; j.NotBefore = testEpoch.Add(time.Hour) }),
		jobSpec("later", "embed", "owner", func(j *Job) { j.Start = StartAt; j.NotBefore = testEpoch.Add(time.Hour) }),
		jobSpec("agent", "embed", "owner", func(j *Job) { j.AskedByKind = AskedByAgent }),
	)
	h.mustTick(t)
	h.clock.Advance(time.Hour)
	h.mustTick(t)
	requests, _, _ := h.admission.snapshot()
	seen := map[string]StartRequest{}
	for _, request := range requests {
		seen[request.JobIDs[0]] = request
	}
	if len(seen) != 4 || seen["quiet"].Prompt || !seen["now"].Prompt || !seen["later"].Prompt {
		t.Fatalf("requests = %+v, want only now and at to skip the quiet wait", requests)
	}
	if !seen["agent"].ByAgent || seen["quiet"].ByAgent {
		t.Fatalf("requests = %+v, want the agent's request marked", requests)
	}
	if h.job(t, "now").StartedAt.After(testEpoch) || h.job(t, "later").StartedAt.Before(testEpoch.Add(time.Hour)) {
		t.Fatal("now waited, or a chosen time did not")
	}

	h.submit(t, jobSpec("changed", "embed", "owner", func(j *Job) { j.NotBefore = h.clock.Now().Add(24 * time.Hour) }))
	job, err := h.store.Reschedule(ctx, "changed", StartNow, time.Time{})
	if err != nil || job.Start != StartNow || !job.Due(h.clock.Now()) {
		t.Fatalf("start now = %+v, %v", job, err)
	}
	if again, err := h.store.Reschedule(ctx, "changed", StartNow, time.Time{}); err != nil || again.leases != job.leases {
		t.Fatalf("a repeated start now changed the job: %+v, %v", again, err)
	}
}

func TestJobsRunSideBySide(t *testing.T) {
	executor := &fakeExecutor{}
	together := make(chan struct{})
	arrived := make(chan struct{}, 2)
	executor.set(func(ctx context.Context, job Job) (Result, error) {
		arrived <- struct{}{}
		select {
		case <-together:
			return Result{ActualSeconds: 1}, nil
		case <-ctx.Done():
			return Result{}, ctx.Err()
		}
	})
	h := newHarness(t, harnessOptions{Admission: &fakeAdmission{}, Executor: executor, Parallel: true})
	h.submit(t, jobSpec("a", "embed", "one"), jobSpec("b", "embed", "two"))
	go func() {
		// Neither ends until both have started.
		<-arrived
		<-arrived
		close(together)
	}()
	if result := h.mustTick(t); result.Started != 2 || result.Ran != 2 {
		t.Fatalf("tick = %+v, want both to run at once", result)
	}
	if _, active, _ := h.admission.snapshot(); active != 0 {
		t.Fatalf("%d leases left behind", active)
	}
}

// hostWithRAM is a real broker over a pretend 16 GiB computer.
func hostWithRAM(t *testing.T) (*BrokerAdmission, *ledger.SQLiteStore) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	store, err := ledger.NewSQLiteStore(context.Background(), ledger.Config{DBPath: filepath.Join(dir, "ledger.db")})
	if err != nil {
		t.Fatal(err)
	}
	broker := capacity.NewBrokerWithSource(store, ledger.StaticSource{Inventory: hostinventory.Snapshot{
		CPU: hostinventory.CPU{Cores: 8}, Memory: hostinventory.Memory{TotalBytes: 16 << 30, AvailableBytes: 16 << 30},
	}})
	t.Cleanup(func() { _ = broker.Close() })
	admission, err := NewBrokerAdmission(broker, "")
	if err != nil {
		t.Fatal(err)
	}
	return admission, store
}

// A stream of small jobs must not keep a large one waiting for ever, and the
// large one must not idle the rest of the computer.
func TestSmallJobsDoNotStarveALargeOne(t *testing.T) {
	admission, _ := hostWithRAM(t)
	executor := &fakeExecutor{}
	ends := map[string]chan struct{}{}
	for _, id := range []string{"small-1", "small-2", "small-3", "large", "cpu-only", "brief"} {
		ends[id] = make(chan struct{})
	}
	executor.set(func(ctx context.Context, job Job) (Result, error) {
		select {
		case <-ends[job.ID]:
			return Result{ActualSeconds: 1}, nil
		case <-ctx.Done():
			return Result{}, ctx.Err()
		}
	})
	h := newHarness(t, harnessOptions{Admission: admission, Executor: executor, Parallel: true})
	h.clock.Set(time.Now().UTC())
	job := func(id string, demand capacity.Demand, seconds float64) Job {
		return jobSpec(id, "embed", id, func(j *Job) { j.Demand, j.Start, j.Estimate.Seconds = demand, StartNow, seconds })
	}
	gib := func(n int64) capacity.Demand { return capacity.Demand{RAMBytes: n << 30} }
	pass := func() {
		t.Helper()
		if p := h.scheduler.pass(context.Background()); p.err != nil {
			t.Fatal(p.err)
		}
	}
	state := func(id string) State { return h.job(t, id).State }
	finish := func(id string) {
		t.Helper()
		close(ends[id])
		eventually(t, id+" ends", func() bool { return state(id) == StateCompleted })
		// The claims are released just after the outcome is recorded.
		h.scheduler.settling.end(id)
		<-h.scheduler.wake
	}

	h.submit(t, job("small-1", gib(6), 3600), job("small-2", gib(6), 3600))
	pass()
	h.submit(t, job("large", gib(12), 7200))
	pass()
	if got := h.job(t, "large"); got.State != StateQueued || got.Hold != "noRoom" {
		t.Fatalf("large = %s %s", got.State, got.Hold)
	}

	finish("small-1")
	h.submit(t, job("small-3", gib(6), 3600), job("cpu-only", capacity.Demand{CPUMilli: 1000}, 3600), job("brief", gib(1), 60))
	pass()
	if got := h.job(t, "small-3"); got.State != StateQueued {
		t.Fatalf("small-3 = %s, want it behind the large job", got.State)
	}
	if state("cpu-only") != StateRunning || state("brief") != StateRunning {
		t.Fatalf("cpu-only = %s brief = %s, want work that does not delay the large job to run", state("cpu-only"), state("brief"))
	}

	finish("brief")
	finish("small-2")
	pass()
	if got := h.job(t, "large"); got.State != StateRunning {
		t.Fatalf("large = %s (%s), want it to take the room that came free", got.State, got.LastReason)
	}
	for _, id := range []string{"large", "cpu-only", "small-3"} {
		close(ends[id])
	}
	pass()
	h.scheduler.running.Wait()
}

func TestAgentsWaitForTheComputersPerson(t *testing.T) {
	admission, store := hostWithRAM(t)
	h := newHarness(t, harnessOptions{Admission: admission, Executor: &fakeExecutor{}})
	h.clock.Set(time.Now().UTC().Add(-time.Second))
	h.submit(t, jobSpec("asked", "embed", "owner", func(j *Job) { j.Start, j.AskedByKind = StartNow, AskedByAgent }))
	h.mustTick(t)
	if job := h.job(t, "asked"); job.Hold != "permission" || job.State != StateQueued {
		t.Fatalf("job = %s hold=%q, want it held for permission", job.State, job.Hold)
	}
	if _, err := store.SetPolicyKey(context.Background(), "agent_tasks", "on"); err != nil {
		t.Fatal(err)
	}
	if result := h.mustTick(t); result.Ran != 1 {
		t.Fatalf("tick = %+v, want it to run once a person allows it", result)
	}
}

// blockingExecutor runs until it is stopped and reports why it was.
func blockingExecutor(causes chan<- error) ExecutorFunc {
	return func(ctx context.Context, job Job) (Result, error) {
		<-ctx.Done()
		causes <- context.Cause(ctx)
		return Result{Peak: capacity.Demand{RAMBytes: 5 << 30}}, ctx.Err()
	}
}

func TestCancelStopsRunningWorkWithinSeconds(t *testing.T) {
	causes := make(chan error, 1)
	h := newHarness(t, harnessOptions{Admission: &fakeAdmission{}, Executor: blockingExecutor(causes), Parallel: true, LeaseTTL: time.Hour})
	h.submit(t, jobSpec("job", "embed", "owner"))
	p := h.scheduler.pass(context.Background())
	if _, err := h.store.Cancel(context.Background(), "job", "not needed"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-causes:
	case <-time.After(5 * time.Second):
		t.Fatal("the work ran on after it was canceled")
	}
	p.started.Wait()
	if p.err != nil {
		t.Fatalf("a cancel failed the queue: %v", p.err)
	}
	job := h.job(t, "job")
	if job.State != StateCanceled || job.LastReason != "not needed" || job.Peak.RAMBytes != 5<<30 {
		t.Fatalf("job = %+v, want it canceled with what it used", job)
	}
	if _, active, _ := h.admission.snapshot(); active != 0 {
		t.Fatal("a canceled job kept its room")
	}
}

func TestTimeLimitCanBeExtendedWhileRunning(t *testing.T) {
	causes := make(chan error, 1)
	h := newHarness(t, harnessOptions{Admission: &fakeAdmission{}, Executor: blockingExecutor(causes), Parallel: true, LeaseTTL: 24 * time.Hour})
	ctx := context.Background()
	h.submit(t, jobSpec("job", "embed", "owner", func(j *Job) { j.LimitSeconds = 3600 }))
	p := h.scheduler.pass(ctx)
	for range 2 {
		// The whole limit is named, so a repeated press adds nothing.
		if job, err := h.store.SetLimit(ctx, "job", 7200); err != nil || job.LimitSeconds != 7200 {
			t.Fatalf("extend = %+v, %v", job, err)
		}
	}
	h.clock.Advance(90 * time.Minute)
	select {
	case cause := <-causes:
		t.Fatalf("stopped inside its extended limit: %v", cause)
	case <-time.After(200 * time.Millisecond):
	}
	h.clock.Advance(31 * time.Minute)
	select {
	case cause := <-causes:
		if !errors.Is(cause, ErrTimeLimit) {
			t.Fatalf("cause = %v", cause)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("it ran past its limit")
	}
	p.started.Wait()
	job := h.job(t, "job")
	if job.State != StateFailed || job.FailureKind != FailureTimeLimit || job.Attempts != 1 {
		t.Fatalf("job = %s %q attempts=%d, want one attempt that ran out of time", job.State, job.FailureKind, job.Attempts)
	}
	if _, err := h.store.SetLimit(ctx, "job", 9000); !errors.Is(err, ErrNotLeasable) {
		t.Fatalf("extending a finished job = %v", err)
	}
}

func TestLastAttemptWithoutARunnerIsLeaseLost(t *testing.T) {
	h := newGrantHarness(t, Policy{Mode: ModeOn})
	h.submit(t, jobSpec("job", "embed", "owner", func(j *Job) { j.MaxAttempts = 1 }))
	if _, err := h.store.Lease(context.Background(), LeaseOptions{JobIDs: []string{"job"}, Owner: "gone", TTL: time.Minute}); err != nil {
		t.Fatal(err)
	}
	h.clock.Advance(2 * time.Minute)
	h.mustTick(t)
	if job := h.job(t, "job"); job.State != StateFailed || job.FailureKind != FailureLeaseLost {
		t.Fatalf("job = %s %q, want failed as lease_lost", job.State, job.FailureKind)
	}
}

// What a series reached is what the next run is given room for.
func TestASeriesIsAdmittedForWhatItUses(t *testing.T) {
	executor := &fakeExecutor{}
	executor.set(func(context.Context, Job) (Result, error) {
		return Result{ActualSeconds: 60, Peak: capacity.Demand{RAMBytes: 9 << 30, CPUMilli: 500}}, nil
	})
	h := newHarness(t, harnessOptions{Admission: &fakeAdmission{}, Executor: executor})
	for _, id := range []string{"first", "second"} {
		h.submit(t, jobSpec(id, "embed", "owner", func(j *Job) {
			j.Series, j.Demand = "nightly", capacity.Demand{RAMBytes: 4 << 30, CPUMilli: 2000, VRAMBytes: 1 << 30, GPUUUID: "GPU-1"}
		}))
		h.mustTick(t)
	}
	requests, _, _ := h.admission.snapshot()
	want := capacity.Demand{RAMBytes: 9 << 30, CPUMilli: 2000, VRAMBytes: 1 << 30, GPUUUID: "GPU-1"}
	if requests[1].Demand != want {
		t.Fatalf("second run asked for %+v, want %+v: more where it used more, never less than was asked", requests[1].Demand, want)
	}
	measured, err := h.store.Measured(context.Background(), "embed", "owner", "nightly")
	if err != nil || measured.Runs != 2 || measured.Peak.VRAMBytes != 0 {
		t.Fatalf("measured = %+v, %v; want two runs and no claim about the unmeasured GPU", measured, err)
	}
}

// A person who presses "now" does not wait for the runner's interval, whatever
// program queued the job.
func TestRunNoticesNewWorkWithinSeconds(t *testing.T) {
	h := newHarness(t, harnessOptions{Policy: Policy{Mode: ModeOn, Interval: time.Hour}, Admission: &fakeAdmission{}, Executor: &fakeExecutor{}, Parallel: true})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- h.scheduler.Run(ctx) }()
	other, err := NewStore(ctx, Config{Path: h.store.Path(), Clock: h.clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	time.Sleep(50 * time.Millisecond)
	if err := submitAll(other, jobSpec("now", "embed", "owner", func(j *Job) { j.Start = StartNow })); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the job runs", func() bool { return h.job(t, "now").State == StateCompleted })
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestSelfAdmittingWorkMayTakeItsRoomBeforeMoreStarts(t *testing.T) {
	executor := &fakeExecutor{}
	release := make(chan struct{})
	executor.set(func(context.Context, Job) (Result, error) { <-release; return Result{ActualSeconds: 1}, nil })
	h := newHarness(t, harnessOptions{Admission: &fakeAdmission{}, Executor: executor, Parallel: true})
	h.submit(t, jobSpec("trains", "embed", "a", func(j *Job) { j.SelfAdmits, j.Estimate.Seconds = true, 1 }), jobSpec("next", "embed", "b"))
	p := h.scheduler.pass(context.Background())
	started := func() []string {
		var ids []string
		for _, job := range executor.seen() {
			ids = append(ids, job.ID)
		}
		slices.Sort(ids)
		return ids
	}
	eventually(t, "the first starts", func() bool { return len(started()) == 1 })
	if h.job(t, "next").State != StateQueued {
		t.Fatal("more work started before the first could take its claims")
	}
	h.clock.Advance(settleTime)
	q := h.scheduler.pass(context.Background())
	eventually(t, "the next starts", func() bool { return slices.Equal(started(), []string{"next", "trains"}) })
	close(release)
	p.started.Wait()
	q.started.Wait()
}

// Moving work to another computer takes it back only while it still waits.
func TestWithdrawNeverStopsWorkThatBegan(t *testing.T) {
	store, _ := newTestStore(t)
	ctx := context.Background()
	if err := submitAll(store, jobSpec("waits", "embed", "owner"), jobSpec("runs", "embed", "owner")); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Lease(ctx, LeaseOptions{JobIDs: []string{"runs"}, Owner: "runner", TTL: time.Minute}); err != nil {
		t.Fatal(err)
	}
	if job, err := store.Withdraw(ctx, "waits", "moved"); err != nil || job.State != StateCanceled {
		t.Fatalf("waiting: %s, %v", job.State, err)
	}
	if _, err := store.Withdraw(ctx, "runs", "moved"); !errors.Is(err, ErrNotLeasable) {
		t.Fatalf("running: %v, want it refused", err)
	}
	if job := mustGet(t, store, "runs"); job.State != StateRunning {
		t.Fatalf("running work became %s", job.State)
	}
}
