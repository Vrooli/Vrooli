package schedule

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	capacity "github.com/vrooli/vrooli/packages/capacity"
)

// Result is what an executor reports back: actual cost and resumable progress.
type Result struct {
	ActualSeconds float64
	Items         int
	Tokens        int
	Checkpoint    string
}

// Executor runs one job. It must honour ctx cancellation and must not assume it
// is the only job running in the process; the scheduler serializes batches, but
// nothing stops an operator from running two schedulers against one database.
type Executor interface {
	Execute(ctx context.Context, job Job) (Result, error)
}

// ExecutorFunc adapts a function to Executor.
type ExecutorFunc func(ctx context.Context, job Job) (Result, error)

// Execute implements Executor.
func (f ExecutorFunc) Execute(ctx context.Context, job Job) (Result, error) { return f(ctx, job) }

// Checkpointer persists progress for a running job. Saving is durable: a crash
// immediately after Save leaves that checkpoint on the job.
type Checkpointer interface {
	Save(ctx context.Context, checkpoint string) error
}

// CheckpointExecutor is implemented by executors that checkpoint mid-run. The
// scheduler detects it by type assertion; plain Executors still work, they just
// checkpoint only at completion.
type CheckpointExecutor interface {
	ExecuteWithCheckpoint(ctx context.Context, job Job, checkpoint Checkpointer) (Result, error)
}

// TryLaterError is an executor's answer that the work refused to run for want
// of capacity. The job returns to the queue without using an attempt.
type TryLaterError struct{ Reason string }

func (e *TryLaterError) Error() string { return "try later: " + e.Reason }

// TryLater reports that the work refused to run for want of capacity.
func TryLater(reason string) error { return &TryLaterError{Reason: reason} }

// SchedulerConfig configures a Scheduler.
type SchedulerConfig struct {
	// Store is required.
	Store *Store
	// Policy is normalized; zero values become documented defaults.
	Policy Policy
	// Admission is required. Production use is NewBrokerAdmission over
	// capacity.NewBroker.
	Admission Admission
	// Executor is required.
	Executor Executor
	// Kinds are the job kinds this scheduler runs; it leaves every other kind
	// to the scheduler that runs it. Required: one database serves several
	// runners, and a runner must never hand a job to the wrong executor.
	Kinds []string
	// LeaseOwner identifies this runner on job leases. Defaults to a random id.
	LeaseOwner string
	// LeaseTTL overrides Policy.LeaseTTL.
	LeaseTTL time.Duration
	// Interval overrides Policy.Interval for Run.
	Interval time.Duration
}

// Scheduler selects, starts, executes and records deferred work.
type Scheduler struct {
	store      *Store
	policy     Policy
	admission  Admission
	executor   Executor
	kinds      []string
	leaseOwner string
	leaseTTL   time.Duration
	interval   time.Duration

	mu sync.Mutex
}

// New builds a scheduler. The store, admission, executor and kinds are
// required; a scheduler that cannot start or cannot execute is a configuration
// bug, not a degraded mode.
func New(cfg SchedulerConfig) (*Scheduler, error) {
	if cfg.Store == nil {
		return nil, errors.New("schedule: scheduler requires a store")
	}
	if cfg.Admission == nil {
		return nil, errors.New("schedule: scheduler requires an admission")
	}
	if cfg.Executor == nil {
		return nil, errors.New("schedule: scheduler requires an executor")
	}
	var kinds []string
	for _, kind := range cfg.Kinds {
		if kind = strings.TrimSpace(kind); kind != "" {
			kinds = append(kinds, kind)
		}
	}
	if len(kinds) == 0 {
		return nil, errors.New("schedule: scheduler requires the job kinds it runs")
	}
	policy, err := cfg.Policy.Normalized()
	if err != nil {
		return nil, err
	}
	if cfg.LeaseTTL > 0 {
		policy.LeaseTTL = cfg.LeaseTTL
	}
	if cfg.Interval > 0 {
		policy.Interval = cfg.Interval
	}
	owner := strings.TrimSpace(cfg.LeaseOwner)
	if owner == "" {
		owner = NewID("scheduler")
	}
	return &Scheduler{
		store:      cfg.Store,
		policy:     policy,
		admission:  cfg.Admission,
		executor:   cfg.Executor,
		kinds:      kinds,
		leaseOwner: owner,
		leaseTTL:   policy.LeaseTTL,
		interval:   policy.Interval,
	}, nil
}

// Policy returns the normalized policy in use.
func (s *Scheduler) Policy() Policy { return s.policy }

// LeaseOwner returns the identity written on this runner's leases.
func (s *Scheduler) LeaseOwner() string { return s.leaseOwner }

// TickResult explains what one tick did. Gate is set whenever the tick stopped
// early or had nothing to do; it is the answer to "why is my queue not moving".
type TickResult struct {
	At time.Time
	// Gate explains why the tick stopped or had nothing to do.
	Gate string
	// Warnings records non-terminal notes: a group skipped for the model-load
	// budget, a lease race lost to another runner.
	Warnings  []string
	Recovered int
	Expired   int
	Ran       int
	// Held counts jobs the start rule kept waiting.
	Held int
	// Deferred counts jobs returned to the queue after an attempt.
	Deferred int
	// Failed counts failed execution attempts. A retry increments both Failed
	// and Deferred.
	Failed   int
	Executed []string
}

// Tick runs one selection pass. It is safe to call concurrently with itself
// (calls serialize) and with Status.
func (s *Scheduler) Tick(ctx context.Context) (TickResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tick(ctx)
}

func (s *Scheduler) tick(ctx context.Context) (TickResult, error) {
	result := TickResult{At: s.store.now()}
	if s.policy.Mode == ModeOff {
		result.Gate = "mode: off"
		return result, nil
	}

	recovered, err := s.store.ReapExpiredLeases(ctx)
	if err != nil {
		return result, err
	}
	result.Recovered = len(recovered)
	expired, err := s.store.ExpireOverdue(ctx)
	if err != nil {
		return result, err
	}
	result.Expired = expired

	now := s.store.now()
	ready, err := s.store.Ready(ctx, s.kinds, 0)
	if err != nil {
		return result, err
	}
	budget, err := s.store.budgetSnapshot(ctx, now)
	if err != nil {
		return result, err
	}
	if s.policy.Mode != ModePassive {
		// Explicit operator work bypasses budgets: the operator asked for it now.
		if reason := s.budgetGate(budget); reason != "" {
			result.Gate = reason
			return result, nil
		}
	}
	ready = applyShareGate(ready, s.policy, budget)
	ready = readyForMode(ready, s.policy.Mode)
	if len(ready) == 0 {
		result.Gate = "queue: no ready jobs"
		return result, nil
	}
	seconds, err := s.measure(ctx, ready)
	if err != nil {
		return result, err
	}

	groups := groupCandidates(ready)
	hot, err := s.store.HotModels(ctx, s.policy.ModelDwell)
	if err != nil {
		return result, err
	}
	markHot(groups, hot)
	rankCandidates(groups, budget)

	for index, group := range groups {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		budget, err = s.store.budgetSnapshot(ctx, s.store.now())
		if err != nil {
			return result, err
		}
		if reason := s.budgetGate(budget); reason != "" && s.policy.Mode != ModePassive {
			result.Gate = reason
			break
		}
		if shareBlocksGroup(group, groups[index:], s.policy, budget) {
			result.Warnings = append(result.Warnings, "fair-share: owner "+group.Key.Owner+" is at its share; yielding the tick")
			continue
		}
		if s.policy.MaxModelLoadsPerHour > 0 && !group.Hot && budget.ModelLoads >= s.policy.MaxModelLoadsPerHour {
			result.Warnings = append(result.Warnings, "budget: model loads per hour exhausted ("+group.Key.Model+")")
			continue
		}

		limit := s.policy.maxBatchFor(group.Jobs)
		if s.policy.MaxJobsPerHour > 0 {
			remainingJobs := s.policy.MaxJobsPerHour - budget.Jobs
			if remainingJobs <= 0 {
				result.Gate = "budget: jobs per hour exhausted"
				break
			}
			if remainingJobs < limit {
				limit = remainingJobs
			}
		}
		batch := trimBatch(group.Jobs, limit, secondsRemaining(s.policy, budget))
		if len(batch) == 0 {
			result.Gate = "budget: seconds per hour exhausted"
			break
		}

		note, stop, err := s.dispatch(ctx, batch, seconds, &result)
		if err != nil {
			return result, err
		}
		if note != "" {
			result.Warnings = append(result.Warnings, note)
		}
		if stop {
			result.Gate = note
			break
		}
	}
	if result.Gate == "" && result.Ran == 0 && result.Deferred == 0 && result.Held == 0 {
		result.Gate = "queue: nothing runnable"
	}
	return result, nil
}

// measure replaces each job's submitted run time with the measured one where
// completed runs of the same kind, owner and named series exist. The returned map holds the
// replaced values by job id, for the run record.
func (s *Scheduler) measure(ctx context.Context, jobs []Job) (map[string]float64, error) {
	type key struct{ kind, owner, series string }
	cache := map[key]*float64{}
	replaced := map[string]float64{}
	for i := range jobs {
		k := key{jobs[i].Kind, jobs[i].Owner, jobs[i].Series}
		measured, seen := cache[k]
		if !seen {
			value, ok, err := s.store.MeasuredSeconds(ctx, k.kind, k.owner, k.series)
			if err != nil {
				return nil, err
			}
			if ok {
				measured = &value
			}
			cache[k] = measured
		}
		if measured != nil {
			jobs[i].Estimate.Seconds = *measured
			replaced[jobs[i].ID] = *measured
		}
	}
	return replaced, nil
}

// budgetGate reports the first exhausted hard budget, if any. Model loads are
// deliberately absent: a batch on an already-resident model costs no load, so the
// per-group check decides that budget instead of blocking the whole queue.
func (s *Scheduler) budgetGate(budget budgetSnapshot) string {
	if s.policy.MaxSecondsPerHour > 0 && budget.Seconds >= s.policy.MaxSecondsPerHour {
		return "budget: seconds per hour exhausted"
	}
	if s.policy.MaxJobsPerHour > 0 && budget.Jobs >= s.policy.MaxJobsPerHour {
		return "budget: jobs per hour exhausted"
	}
	return ""
}

// startRequest is the start question for one batch.
func startRequest(batch []Job) StartRequest {
	ids := make([]string, len(batch))
	var notBefore time.Time
	var deadline *time.Time
	for i, job := range batch {
		ids[i] = job.ID
		if job.NotBefore.After(notBefore) {
			notBefore = job.NotBefore
		}
		if job.Deadline != nil && (deadline == nil || job.Deadline.Before(*deadline)) {
			at := *job.Deadline
			deadline = &at
		}
	}
	demand, seconds := aggregateDemand(batch)
	return StartRequest{
		JobIDs:     ids,
		Kind:       batch[0].Kind,
		Owner:      batch[0].Owner,
		Tier:       groupTier(batch),
		Demand:     demand,
		Run:        time.Duration(seconds * float64(time.Second)),
		NotBefore:  notBefore,
		Deadline:   deadline,
		NoReclaim:  batch[0].NoReclaim,
		SelfAdmits: batch[0].SelfAdmits,
	}
}

func groupTier(batch []Job) Tier {
	tier := TierBatch
	for _, job := range batch {
		if job.Tier.rank() > tier.rank() {
			tier = job.Tier
		}
	}
	return tier
}

// holdDowntime is the start rule's planned-downtime hold. It holds every job,
// so a tick that meets it stops asking.
const holdDowntime = "downtime"

// holdError marks a batch whose start question failed. It is retried like a
// hold: the failure is the host's, not the job's.
const holdError = "error"

// dispatch asks whether one batch may start and runs it if so. stop reports
// that the tick must end: the host is in planned downtime.
func (s *Scheduler) dispatch(ctx context.Context, batch []Job, seconds map[string]float64, result *TickResult) (gate string, stop bool, err error) {
	request := startRequest(batch)
	lease, start, startErr := s.admission.Start(ctx, request)
	if lease != nil {
		defer releaseLease(lease)
	}
	if startErr != nil {
		if ctx.Err() != nil {
			return "", true, ctx.Err()
		}
		if n, err := s.store.hold(ctx, request.JobIDs, batch, holdError, "the start question failed: "+startErr.Error()); err != nil {
			return "", true, err
		} else {
			result.Held += n
		}
		return "start: " + startErr.Error(), false, nil
	}
	if !start.Run {
		reason := strings.TrimSpace(start.Reason)
		if reason == "" {
			reason = start.Hold
		}
		if n, err := s.store.hold(ctx, request.JobIDs, batch, start.Hold, reason); err != nil {
			return "", true, err
		} else {
			result.Held += n
		}
		if start.Hold == holdDowntime {
			return "hold: " + holdDowntime + ": " + reason, true, nil
		}
		return "", false, nil
	}
	if lease == nil {
		// Work that admits itself holds nothing here.
		lease = releasedLease{}
	}

	leased, err := s.store.lease(ctx, LeaseOptions{
		JobIDs:     request.JobIDs,
		Owner:      s.leaseOwner,
		TTL:        s.leaseTTL,
		ModelDwell: s.policy.ModelDwell,
		Seconds:    seconds,
	}, batch)
	if err != nil {
		if errors.Is(err, ErrNotLeasable) || errors.Is(err, ErrJobNotFound) {
			// Another runner leased the batch between selection and this call.
			// Losing that race is expected, not an infrastructure failure.
			return "lease: contended", false, nil
		}
		return "", true, err
	}
	renewable, _ := lease.(capacity.RenewableLease)
	for _, item := range leased {
		if err := s.runJob(ctx, item, renewable, result); err != nil {
			return "", true, err
		}
	}
	return "", false, nil
}

func (s *Scheduler) runJob(ctx context.Context, item LeasedJob, admission capacity.RenewableLease, result *TickResult) error {
	execCtx, cancelExec := context.WithCancel(ctx)
	claim := item.Job.LeaseClaim()
	stop := s.startRenewals(execCtx, claim, admission, cancelExec)
	defer func() {
		stop()
		cancelExec()
	}()

	// Bookkeeping must outlive caller cancellation: once a job has been started
	// and executed, its outcome cannot depend on whether the process was asked
	// to stop mid-run.
	recordCtx, cancelRecord := context.WithTimeout(context.WithoutCancel(execCtx), bookkeepingTimeout)
	defer cancelRecord()

	outcome, execErr := s.execute(execCtx, item.Job)
	if ctx.Err() != nil && execErr != nil {
		// The runner is stopping. The lease is left to expire, so the next
		// runner finds the job, requeues it with its attempt counted, and
		// runs it again.
		return nil
	}
	var tryLater *TryLaterError
	switch {
	case errors.As(execErr, &tryLater):
		if _, err := s.store.Defer(recordCtx, DeferOptions{
			JobID: item.Job.ID, Lease: claim, Reason: "the work refused to run for want of capacity: " + tryLater.Reason,
			Backoff: s.policy.backoff, GiveBack: true, ActualSeconds: outcome.ActualSeconds,
		}); err != nil {
			return err
		}
		result.Deferred++
		return nil
	case execErr != nil:
		result.Failed++
		if item.Job.Attempts >= item.Job.MaxAttempts {
			_, err := s.store.Complete(recordCtx, Completion{
				JobID: item.Job.ID, Lease: claim, Outcome: StateFailed,
				ActualSeconds: outcome.ActualSeconds, Items: outcome.Items, Tokens: outcome.Tokens,
				Checkpoint: outcome.Checkpoint, Reason: "execution failed: " + execErr.Error(),
			})
			return err
		}
		if _, err := s.store.Defer(recordCtx, DeferOptions{
			JobID: item.Job.ID, Lease: claim, Reason: "execution failed: " + execErr.Error(),
			Backoff: s.policy.backoff, Failed: true,
			ActualSeconds: outcome.ActualSeconds, Items: outcome.Items, Tokens: outcome.Tokens,
		}); err != nil {
			return err
		}
		result.Deferred++
		return nil
	}
	if _, err := s.store.Complete(recordCtx, Completion{
		JobID: item.Job.ID, Lease: claim, Outcome: StateCompleted,
		ActualSeconds: outcome.ActualSeconds, Items: outcome.Items, Tokens: outcome.Tokens,
		Checkpoint: outcome.Checkpoint,
	}); err != nil {
		return err
	}
	result.Ran++
	result.Executed = append(result.Executed, item.Job.ID)
	return nil
}

// execute runs the executor with panic containment: a panicking batch job must
// not take down the scheduler loop and must still release its lease.
func (s *Scheduler) execute(ctx context.Context, job Job) (outcome Result, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("executor panicked: %v", recovered)
		}
	}()
	if checkpointer, ok := s.executor.(CheckpointExecutor); ok {
		return checkpointer.ExecuteWithCheckpoint(ctx, job, storeCheckpointer{store: s.store, claim: job.LeaseClaim()})
	}
	return s.executor.Execute(ctx, job)
}

type storeCheckpointer struct {
	store *Store
	claim LeaseClaim
}

func (c storeCheckpointer) Save(ctx context.Context, checkpoint string) error {
	return c.store.CheckpointLeased(ctx, c.claim, checkpoint)
}

// startRenewals keeps the job lease alive while execution runs, and the
// capacity claims through capacity.Maintain, which renews at the broker's own
// cadence. Losing either cancels execution: continuing would use capacity the
// broker no longer holds for this job, or a lease another runner may take.
// It returns an idempotent stop function.
func (s *Scheduler) startRenewals(ctx context.Context, claim LeaseClaim, admission capacity.RenewableLease, lost context.CancelFunc) func() {
	var scope *capacity.Scope
	if admission != nil {
		scope = capacity.Maintain(ctx, admission)
		go func() {
			<-scope.Context().Done()
			if scope.Lost() != nil {
				lost()
			}
		}()
	}
	interval := s.leaseTTL / 3
	if interval <= 0 {
		interval = time.Second
	}
	done := make(chan struct{})
	var once sync.Once
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, err := s.store.HeartbeatLease(context.WithoutCancel(ctx), claim, s.leaseTTL); err != nil {
					lost()
					return
				}
			}
		}
	}()
	return func() {
		once.Do(func() {
			close(done)
			if scope != nil {
				// The claims are released by dispatch once the batch ends.
				scope.StopRenew()
			}
		})
		wg.Wait()
	}
}

// releaseLease releases an admission lease with a bounded, cancellation-proof
// context: releasing capacity must not be skipped because the caller's context
// ended.
func releaseLease(lease Lease) {
	if lease == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = lease.Release(ctx)
}

// Run ticks until ctx is canceled. It returns ctx.Err() on shutdown and any
// infrastructure error that makes further ticks meaningless.
func (s *Scheduler) Run(ctx context.Context) error {
	interval := s.interval
	if interval <= 0 {
		interval = DefaultInterval
	}
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
		if _, err := s.Tick(ctx); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		timer.Reset(interval)
	}
}

// Status reports the current queue, budget and last-run view.
func (s *Scheduler) Status(ctx context.Context) (Status, error) {
	return s.store.Status(ctx, StatusOptions{Policy: s.policy})
}
