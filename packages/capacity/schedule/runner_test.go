package schedule

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	capacity "github.com/vrooli/vrooli/packages/capacity"
)

func TestModeOffRunsNothing(t *testing.T) {
	h := newGrantHarness(t, Policy{Mode: ModeOff})
	h.submit(t, jobSpec("job", "embed", "owner"))

	result := h.mustTick(t)
	if result.Ran != 0 || result.Gate != "mode: off" {
		t.Fatalf("tick = %+v, want no work and mode: off", result)
	}
	if job := h.job(t, "job"); job.State != StateQueued {
		t.Fatalf("job state = %q, want queued", job.State)
	}
	if requests, _, _ := h.admission.snapshot(); len(requests) != 0 {
		t.Fatalf("admission was called %d times in off mode", len(requests))
	}
}

func TestPassiveRunsOnlyInteractive(t *testing.T) {
	h := newGrantHarness(t, Policy{Mode: ModePassive})
	h.submit(t,
		jobSpec("interactive", "embed", "owner", func(j *Job) { j.Tier = TierInteractive }),
		jobSpec("batch", "annotate", "owner", func(j *Job) { j.ModelAffinity = "winnow:e4b" }),
	)

	result := h.mustTick(t)
	if result.Ran != 1 || len(result.Executed) != 1 || result.Executed[0] != "interactive" {
		t.Fatalf("executed = %v, want only the interactive job", result.Executed)
	}
	if job := h.job(t, "batch"); job.State != StateQueued {
		t.Fatalf("batch job state = %q, want queued (no background fill)", job.State)
	}
	if next := h.mustTick(t); next.Gate != "queue: no ready jobs" {
		t.Fatalf("second tick gate = %q, want queue: no ready jobs", next.Gate)
	}
}

func TestBudgetSecondsExhaustion(t *testing.T) {
	h := newGrantHarness(t, Policy{
		Mode:              ModeOn,
		MaxSecondsPerHour: 5,
	})
	h.submit(t, jobSpec("job", "embed", "owner", func(j *Job) { j.Estimate.Seconds = 10 }))

	result := h.mustTick(t)
	if result.Ran != 0 || result.Gate != "budget: seconds per hour exhausted" {
		t.Fatalf("tick = %+v, want the seconds budget to refuse the batch", result)
	}
	if job := h.job(t, "job"); job.State != StateQueued {
		t.Fatalf("job state = %q, want queued", job.State)
	}
}

func TestBudgetJobsPerHour(t *testing.T) {
	h := newGrantHarness(t, Policy{
		Mode:           ModeOn,
		MaxJobsPerHour: 1,
	})
	h.submit(t,
		jobSpec("a", "embed", "owner"),
		jobSpec("b", "embed", "owner"),
	)
	result := h.mustTick(t)
	if result.Ran != 1 {
		t.Fatalf("first tick ran %d jobs, want 1", result.Ran)
	}
	result = h.mustTick(t)
	if result.Ran != 0 || result.Gate != "budget: jobs per hour exhausted" {
		t.Fatalf("second tick = %+v, want the jobs budget to stop it", result)
	}
	if job := h.job(t, "b"); job.State != StateQueued {
		t.Fatalf("job b state = %q, want queued", job.State)
	}
}

func TestBudgetModelLoadsPerHour(t *testing.T) {
	h := newGrantHarness(t, Policy{
		Mode:                 ModeOn,
		MaxModelLoadsPerHour: 1,
	})
	h.submit(t,
		jobSpec("first", "embed", "owner", func(j *Job) { j.ModelAffinity = "nomic-embed-text" }),
		jobSpec("second", "annotate", "owner", func(j *Job) { j.ModelAffinity = "winnow:e4b" }),
	)
	result := h.mustTick(t)
	if result.Ran != 1 {
		t.Fatalf("ran %d jobs, want 1 cold model load", result.Ran)
	}
	if !containsSubstring(result.Warnings, "model loads per hour exhausted") {
		t.Fatalf("warnings = %v, want the model-load budget skip to be reported", result.Warnings)
	}
	if job := h.job(t, "second"); job.State != StateQueued {
		t.Fatalf("second job state = %q, want queued", job.State)
	}
}

func TestModelGroupingAndDwell(t *testing.T) {
	h := newGrantHarness(t, Policy{
		Mode:                 ModeOn,
		MaxModelLoadsPerHour: 1,
		ModelDwell:           30 * time.Minute,
		DefaultMaxBatch:      2,
	})
	jobs := []Job{
		jobSpec("a", "embed", "owner", func(j *Job) { j.MaxBatch = 2 }),
		jobSpec("b", "embed", "owner", func(j *Job) { j.MaxBatch = 2 }),
		jobSpec("c", "embed", "owner", func(j *Job) { j.MaxBatch = 2 }),
	}
	h.submit(t, jobs...)

	result := h.mustTick(t)
	if result.Ran != 2 {
		t.Fatalf("first tick ran %d jobs, want a batch of 2", result.Ran)
	}
	requests, _, _ := h.admission.snapshot()
	if len(requests) != 1 {
		t.Fatalf("admission calls = %d, want one call per batch", len(requests))
	}
	if strings.Join(requests[0].JobIDs, ",") != "a,b" {
		t.Fatalf("batched ids = %v, want a,b", requests[0].JobIDs)
	}

	// The third job reuses the resident model: dwell, not a new load.
	result = h.mustTick(t)
	if result.Ran != 1 || result.Gate != "" {
		t.Fatalf("second tick = %+v, want the remaining job on the hot model", result)
	}
	var loads int
	if err := h.store.db.QueryRow(`SELECT COUNT(*) FROM schedule_runs WHERE model_load = 1`).Scan(&loads); err != nil {
		t.Fatalf("count loads: %v", err)
	}
	if loads != 1 {
		t.Fatalf("model loads = %d, want 1 across both batches", loads)
	}
}

func TestHoldKeepsJobWaitingWithoutUsingAttempts(t *testing.T) {
	admission := &fakeAdmission{}
	admission.push(hold("noRoom", "vram: 2 GiB free, 9 GiB asked"))
	h := newHarness(t, harnessOptions{Policy: Policy{Mode: ModeOn}, Admission: admission, Executor: &fakeExecutor{}})
	h.submit(t, jobSpec("job", "embed", "owner"))

	result := h.mustTick(t)
	if result.Ran != 0 || result.Held != 1 || result.Deferred != 0 {
		t.Fatalf("tick = %+v, want one held job", result)
	}
	job := h.job(t, "job")
	if job.State != StateQueued || job.Attempts != 0 || job.Deferrals != 0 {
		t.Fatalf("job = %s attempts=%d deferrals=%d, want queued with nothing used", job.State, job.Attempts, job.Deferrals)
	}
	if job.Hold != "noRoom" || job.LastReason != "vram: 2 GiB free, 9 GiB asked" {
		t.Fatalf("hold = %q %q, want the start rule's hold and reason", job.Hold, job.LastReason)
	}
	if !job.NotBefore.Equal(testEpoch) {
		t.Fatalf("not before = %s, want it untouched by a hold", job.NotBefore)
	}
	// A hold is asked again on the next tick, with no backoff.
	result = h.mustTick(t)
	if result.Ran != 1 {
		t.Fatalf("next tick = %+v, want the job to start once the answer changes", result)
	}
	if job := h.job(t, "job"); job.Hold != "" || job.Attempts != 1 {
		t.Fatalf("job hold=%q attempts=%d, want the hold cleared and one attempt", job.Hold, job.Attempts)
	}
}

func TestDowntimeHoldEndsTheTick(t *testing.T) {
	admission := &fakeAdmission{}
	admission.push(hold("downtime", "maintenance until 04:00"))
	h := newHarness(t, harnessOptions{Policy: Policy{Mode: ModeOn}, Admission: admission, Executor: &fakeExecutor{}})
	h.submit(t,
		jobSpec("a", "embed", "owner"),
		jobSpec("b", "annotate", "owner", func(j *Job) { j.ModelAffinity = "winnow:e4b" }),
	)
	result := h.mustTick(t)
	if result.Ran != 0 || !strings.HasPrefix(result.Gate, "hold: downtime") {
		t.Fatalf("tick = %+v, want planned downtime to stop the tick", result)
	}
	if requests, _, _ := admission.snapshot(); len(requests) != 1 {
		t.Fatalf("start questions = %d, want none after downtime", len(requests))
	}
}

func TestStartErrorIsRecordedAsAHold(t *testing.T) {
	admission := &fakeAdmission{err: errors.New("ledger locked")}
	h := newHarness(t, harnessOptions{Policy: Policy{Mode: ModeOn}, Admission: admission, Executor: &fakeExecutor{}})
	h.submit(t, jobSpec("job", "embed", "owner"))
	result := h.mustTick(t)
	if result.Ran != 0 || result.Held != 1 {
		t.Fatalf("tick = %+v, want the job held", result)
	}
	if job := h.job(t, "job"); job.Hold != holdError || !strings.Contains(job.LastReason, "ledger locked") || job.Attempts != 0 {
		t.Fatalf("job = %+v, want an error hold that uses no attempt", job)
	}
}

func TestMeasuredRunTimeReplacesTheEstimate(t *testing.T) {
	executor := &fakeExecutor{}
	executor.set(func(context.Context, Job) (Result, error) { return Result{ActualSeconds: 600}, nil })
	h := newHarness(t, harnessOptions{Policy: Policy{Mode: ModeOn}, Admission: &fakeAdmission{}, Executor: executor})
	inSeries := func(series string) func(*Job) {
		return func(j *Job) { j.Series = series; j.Estimate.Seconds = 60 }
	}
	h.submit(t, jobSpec("first", "embed", "owner", inSeries("backfill")))
	h.mustTick(t)
	h.submit(t, jobSpec("second", "embed", "owner", inSeries("backfill")))
	h.mustTick(t)

	requests, _, _ := h.admission.snapshot()
	if len(requests) != 2 {
		t.Fatalf("start questions = %d, want 2", len(requests))
	}
	if requests[0].Run != time.Minute {
		t.Fatalf("first run = %s, want the submitted estimate with no history", requests[0].Run)
	}
	if requests[1].Run != 10*time.Minute {
		t.Fatalf("second run = %s, want the series' measured 600s", requests[1].Run)
	}
	runs, err := h.store.RecentRuns(context.Background(), 1)
	if err != nil || len(runs) != 1 || runs[0].JobID != "second" || runs[0].EstimatedSeconds != 600 {
		t.Fatalf("runs = %+v err = %v, want the measured estimate recorded beside the actual", runs, err)
	}
	// Nothing measures a job outside a named series, even of the same owner,
	// nor a job of another owner with the same series name.
	for _, id := range []string{"unnamed-1", "unnamed-2"} {
		h.submit(t, jobSpec(id, "embed", "owner", inSeries("")))
		h.mustTick(t)
	}
	h.submit(t, jobSpec("third", "embed", "other-owner", inSeries("backfill")))
	h.mustTick(t)
	requests, _, _ = h.admission.snapshot()
	for i, label := range []string{"unnamed", "unnamed after an unnamed run", "other owner"} {
		if run := requests[2+i].Run; run != time.Minute {
			t.Fatalf("%s run = %s, want its own estimate", label, run)
		}
	}
}

// Two series of one owner are measured apart: a short job's runs never
// shorten a long job's window.
func TestSeriesOfOneOwnerAreMeasuredApart(t *testing.T) {
	executor := &fakeExecutor{}
	executor.set(func(_ context.Context, job Job) (Result, error) {
		if job.Series == "lora" {
			return Result{ActualSeconds: 180}, nil
		}
		return Result{ActualSeconds: 1200}, nil
	})
	h := newHarness(t, harnessOptions{Policy: Policy{Mode: ModeOn}, Admission: &fakeAdmission{}, Executor: executor})
	submit := func(id, series string, seconds float64) {
		h.submit(t, jobSpec(id, "command", "model-forge", func(j *Job) { j.Series = series; j.Estimate.Seconds = seconds }))
		h.mustTick(t)
	}
	submit("lora-1", "lora", 300)
	submit("qlora-1", "qlora", 3600)
	submit("lora-2", "lora", 300)
	submit("qlora-2", "qlora", 3600)

	requests, _, _ := h.admission.snapshot()
	want := []time.Duration{5 * time.Minute, time.Hour, 3 * time.Minute, 20 * time.Minute}
	for i, run := range want {
		if requests[i].Run != run {
			t.Fatalf("start %d (%v) run = %s, want %s", i, requests[i].JobIDs, requests[i].Run, run)
		}
	}
}

func TestSelfAdmittingJobHoldsNoLease(t *testing.T) {
	admission := &fakeAdmission{}
	h := newHarness(t, harnessOptions{Policy: Policy{Mode: ModeOn}, Admission: admission, Executor: &fakeExecutor{}})
	h.submit(t, jobSpec("job", "embed", "owner", func(j *Job) { j.SelfAdmits = true; j.Demand = capacity.Demand{VRAMBytes: 9 << 30} }))
	if result := h.mustTick(t); result.Ran != 1 {
		t.Fatalf("tick = %+v, want the job to run", result)
	}
	requests, active, granted := admission.snapshot()
	if len(requests) != 1 || !requests[0].SelfAdmits {
		t.Fatalf("requests = %+v, want one start question marked self-admitting", requests)
	}
	if granted != 1 || active != 0 {
		t.Fatalf("granted=%d active=%d, want a start with no lease held", granted, active)
	}
}

func TestSchedulerRunsOnlyItsKinds(t *testing.T) {
	h := newHarness(t, harnessOptions{Policy: Policy{Mode: ModeOn}, Admission: &fakeAdmission{}, Executor: &fakeExecutor{}, Kinds: []string{"embed"}})
	h.submit(t, jobSpec("mine", "embed", "owner"), jobSpec("theirs", "annotate", "owner", func(j *Job) { j.ModelAffinity = "x" }))
	result := h.mustTick(t)
	if result.Ran != 1 || result.Executed[0] != "mine" {
		t.Fatalf("executed = %v, want only this scheduler's kind", result.Executed)
	}
	if job := h.job(t, "theirs"); job.State != StateQueued {
		t.Fatalf("other kind = %s, want left queued", job.State)
	}
}

func TestPriorityOrdering(t *testing.T) {
	h := newGrantHarness(t, Policy{Mode: ModeOn})
	h.submit(t,
		jobSpec("batch", "embed", "owner"),
		jobSpec("interactive", "annotate", "owner", func(j *Job) {
			j.Tier = TierInteractive
			j.ModelAffinity = "winnow:e4b"
		}),
	)
	result := h.mustTick(t)
	if len(result.Executed) != 2 {
		t.Fatalf("executed = %v, want both jobs", result.Executed)
	}
	if result.Executed[0] != "interactive" {
		t.Fatalf("executed order = %v, want interactive first", result.Executed)
	}
}

func TestExecutorFailureDefersThenFails(t *testing.T) {
	executor := &fakeExecutor{}
	executor.set(func(context.Context, Job) (Result, error) {
		return Result{ActualSeconds: 2}, errTransient
	})
	h := newHarness(t, harnessOptions{
		Policy:    Policy{Mode: ModeOn, MaxModelLoadsPerHour: 100},
		Admission: &fakeAdmission{},
		Executor:  executor,
	})
	h.submit(t, jobSpec("job", "embed", "owner", func(j *Job) { j.MaxAttempts = 2 }))

	result := h.mustTick(t)
	if result.Failed != 1 || result.Deferred != 1 {
		t.Fatalf("tick = %+v, want one failed attempt and one deferral", result)
	}
	job := h.job(t, "job")
	if job.State != StateDeferred || job.Attempts != 1 {
		t.Fatalf("job = %q attempts=%d, want deferred/1", job.State, job.Attempts)
	}
	if !strings.Contains(job.LastReason, "transient executor failure") {
		t.Fatalf("reason = %q", job.LastReason)
	}

	h.clock.Advance(DefaultDeferBase)
	result = h.mustTick(t)
	if result.Failed != 1 || result.Ran != 0 {
		t.Fatalf("second tick = %+v, want the final attempt to fail", result)
	}
	job = h.job(t, "job")
	if job.State != StateFailed || job.Attempts != 2 {
		t.Fatalf("job = %q attempts=%d, want failed/2", job.State, job.Attempts)
	}
}

func TestAdmissionLeasesAreReleased(t *testing.T) {
	h := newGrantHarness(t, Policy{Mode: ModeOn})
	h.submit(t, jobSpec("job", "embed", "owner"))
	if result := h.mustTick(t); result.Ran != 1 {
		t.Fatalf("tick = %+v, want the job to run", result)
	}
	_, active, granted := h.admission.snapshot()
	if granted != 1 {
		t.Fatalf("granted = %d, want 1", granted)
	}
	if active != 0 {
		t.Fatalf("active leases = %d, want every admission lease released", active)
	}
}

func TestExecutorPanicIsContained(t *testing.T) {
	executor := &fakeExecutor{}
	executor.set(func(context.Context, Job) (Result, error) {
		panic("executor exploded")
	})
	h := newHarness(t, harnessOptions{
		Policy:    Policy{Mode: ModeOn},
		Admission: &fakeAdmission{},
		Executor:  executor,
	})
	h.submit(t, jobSpec("job", "embed", "owner"))
	result := h.mustTick(t)
	if result.Failed != 1 || result.Deferred != 1 {
		t.Fatalf("tick = %+v, want the panic treated as a failed attempt", result)
	}
	job := h.job(t, "job")
	if !strings.Contains(job.LastReason, "panicked") {
		t.Fatalf("reason = %q, want the panic recorded", job.LastReason)
	}
}

func TestRunTicksUntilCanceled(t *testing.T) {
	executed := make(chan struct{}, 1)
	var once sync.Once
	executor := &fakeExecutor{}
	executor.set(func(context.Context, Job) (Result, error) {
		once.Do(func() { executed <- struct{}{} })
		return Result{ActualSeconds: 1}, nil
	})
	h := newHarness(t, harnessOptions{
		Policy:    Policy{Mode: ModeOn, Interval: time.Millisecond},
		Admission: &fakeAdmission{},
		Executor:  executor,
	})
	h.submit(t, jobSpec("job", "embed", "owner"))

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- h.scheduler.Run(ctx) }()
	select {
	case <-executed:
	case <-time.After(5 * time.Second):
		t.Fatal("runner did not execute the job")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("run error = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runner did not stop after cancel")
	}
	if job := h.job(t, "job"); job.State != StateCompleted {
		t.Fatalf("job state = %q, want completed", job.State)
	}
}

func TestLeaseContentionIsBenign(t *testing.T) {
	var store *Store
	var owner string
	steal := AdmissionFunc(func(ctx context.Context, req StartRequest) (Lease, capacity.Start, error) {
		if _, err := store.Lease(ctx, LeaseOptions{
			JobIDs: []string{owner},
			Owner:  "competing-runner",
			TTL:    time.Minute,
		}); err != nil {
			return nil, capacity.Start{}, err
		}
		return nil, capacity.Start{Run: true}, nil
	})
	h := newHarness(t, harnessOptions{
		Policy:    Policy{Mode: ModeOn},
		Admission: steal,
		Executor:  &fakeExecutor{},
	})
	store = h.store
	owner = "job"
	h.submit(t, jobSpec("job", "embed", "owner"))

	result := h.mustTick(t)
	if result.Ran != 0 {
		t.Fatalf("tick = %+v, want no work after losing the lease race", result)
	}
	if !containsSubstring(result.Warnings, "lease: contended") {
		t.Fatalf("warnings = %v, want lease: contended", result.Warnings)
	}
	if job := h.job(t, "job"); job.State != StateRunning {
		t.Fatalf("job state = %q, want the competing runner to hold it", job.State)
	}
}

func TestSchedulerAccessors(t *testing.T) {
	h := newHarness(t, harnessOptions{
		Policy:    Policy{Mode: ModePassive},
		Admission: &fakeAdmission{},
		Executor:  &fakeExecutor{},
	})
	if h.scheduler.Policy().Mode != ModePassive {
		t.Fatalf("policy mode = %q, want passive", h.scheduler.Policy().Mode)
	}
	if _, err := New(SchedulerConfig{Store: h.store, Admission: &fakeAdmission{}, Executor: &fakeExecutor{}}); err == nil {
		t.Fatal("a scheduler without kinds was accepted")
	}
	if h.scheduler.LeaseOwner() != "test-runner" {
		t.Fatalf("lease owner = %q", h.scheduler.LeaseOwner())
	}
}

func TestFairShareAcrossOwnersAtRunnerLevel(t *testing.T) {
	h := newGrantHarness(t, Policy{
		Mode:             ModeOn,
		MaxSharePerOwner: 0.5,
	})
	single := func(id, owner, batch string) Job {
		return jobSpec(id, "embed", owner, func(j *Job) { j.MaxBatch = 1; j.BatchKey = batch })
	}
	h.submit(t, single("a1", "alpha", "early"), single("a2", "alpha", "late"), single("b1", "beta", "early"))

	// Alpha arrives first, but once it is at its share the tick yields to beta
	// instead of running alpha's second job.
	first := h.mustTick(t)
	if len(first.Executed) != 2 || first.Executed[0] != "a1" || first.Executed[1] != "b1" {
		t.Fatalf("first tick executed %v, want a1 then b1 (fair share)", first.Executed)
	}
	if !containsSubstring(first.Warnings, "fair-share") {
		t.Fatalf("warnings = %v, want the yield recorded", first.Warnings)
	}
	second := h.mustTick(t)
	if second.Ran != 1 || second.Executed[0] != "a2" {
		t.Fatalf("second tick = %+v, want alpha's remaining job", second)
	}
}
