package schedule

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	capacity "github.com/vrooli/vrooli/packages/capacity"
)

// Result is what an executor reports back: actual cost and resumable progress.
type Result struct {
	// Peak is the most the work used. A zero pool was not measured.
	Peak          capacity.Demand
	ActualSeconds float64
	Items         int
	Tokens        int
	Checkpoint    string
}

// Executor runs one job. It must honour ctx cancellation and must not assume it
// is the only job running in the process: batches run side by side when the
// scheduler is Parallel, and an operator may run two schedulers against one
// database. When the scheduler stops an attempt, context.Cause says why.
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

// LeftoverStopper is implemented by executors whose work can outlive the
// process that ran it. The scheduler calls it for every attempt whose runner
// disappeared, before the job can start again, so no work ever runs twice at
// once or keeps running on capacity nobody holds.
type LeftoverStopper interface {
	StopLeftover(ctx context.Context, jobID string) error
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
	// Parallel runs every batch the admission starts side by side. The broker
	// is the only limit. Without it one batch runs at a time, for an executor
	// that is a single stream of work.
	Parallel bool
	// ControlInterval is how often a running attempt looks for a cancel or a
	// new time limit. Zero is DefaultControlInterval.
	ControlInterval time.Duration
}

const (
	// DefaultControlInterval keeps a cancel within a couple of seconds.
	DefaultControlInterval = time.Second
	// readyPoll is how often Run looks for work another program queued or that
	// just came due, and readyGap the least time between two passes it causes.
	readyPoll = time.Second
	readyGap  = 3 * time.Second
	// settleTime is how long a started job that takes its own claims has to
	// take them. Until then the ledger does not show it, and starting more work
	// would spend its room twice.
	settleTime = time.Minute
)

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
	parallel   bool
	control    time.Duration

	// mu serializes selection passes and guards blocked.
	mu sync.Mutex
	// blocked are the jobs that wait only for other queued work, by id.
	blocked map[string]capacity.Waiting

	settling settling
	running  sync.WaitGroup
	wake     chan struct{}
	failed   chan error
}

// settling is the last started job that takes its own claims, until it ends or
// has had time to take them.
type settling struct {
	mu    sync.Mutex
	jobID string
	until time.Time
}

func (s *settling) start(jobID string, until time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.jobID, s.until = jobID, until
}

func (s *settling) end(jobID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.jobID == jobID {
		s.jobID = ""
	}
}

func (s *settling) at(now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.jobID == "" || !now.Before(s.until) {
		return ""
	}
	return s.jobID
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
	control := cfg.ControlInterval
	if control <= 0 {
		control = DefaultControlInterval
	}
	return &Scheduler{
		parallel:   cfg.Parallel,
		control:    control,
		blocked:    map[string]capacity.Waiting{},
		wake:       make(chan struct{}, 1),
		failed:     make(chan error, 1),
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
	// Started counts the jobs this tick started; Ran, Failed and Deferred count
	// how those that ended did.
	Started int
	Ran     int
	// Held counts jobs the start rule kept waiting.
	Held int
	// Deferred counts jobs returned to the queue after an attempt.
	Deferred int
	// Failed counts failed execution attempts. A retry increments both Failed
	// and Deferred.
	Failed   int
	Executed []string
}

// pass is one tick: what it found, and the batches it started.
type pass struct {
	mu      sync.Mutex
	result  TickResult
	err     error
	started sync.WaitGroup
}

func (p *pass) record(update func(*TickResult)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	update(&p.result)
}

func (p *pass) fail(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err == nil {
		p.err = err
	}
}

// Tick runs one selection pass and waits for what it started. It is safe to
// call concurrently with itself (selection serializes) and with Status.
func (s *Scheduler) Tick(ctx context.Context) (TickResult, error) {
	p := s.pass(ctx)
	p.started.Wait()
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.result, p.err
}

// pass selects and starts work. In a parallel scheduler it returns while that
// work runs.
func (s *Scheduler) pass(ctx context.Context) *pass {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := &pass{}
	if err := s.tick(ctx, p); err != nil {
		p.fail(err)
	}
	return p
}

func (s *Scheduler) tick(ctx context.Context, p *pass) error {
	p.record(func(r *TickResult) { r.At = s.store.now() })
	if s.policy.Mode == ModeOff {
		p.record(func(r *TickResult) { r.Gate = "mode: off" })
		return nil
	}

	recovered, err := s.store.ReapExpiredLeases(ctx)
	if err != nil {
		return err
	}
	if stopper, ok := s.executor.(LeftoverStopper); ok {
		for _, job := range recovered {
			if !slices.Contains(s.kinds, job.Kind) {
				continue
			}
			if err := stopper.StopLeftover(ctx, job.ID); err != nil {
				return fmt.Errorf("stop what a lost attempt of job %s left running: %w", job.ID, err)
			}
		}
	}
	expired, err := s.store.ExpireOverdue(ctx)
	if err != nil {
		return err
	}
	p.record(func(r *TickResult) { r.Recovered, r.Expired = len(recovered), expired })
	gate := func(why string) { p.record(func(r *TickResult) { r.Gate = why }) }
	warn := func(note string) { p.record(func(r *TickResult) { r.Warnings = append(r.Warnings, note) }) }

	now := s.store.now()
	ready, err := s.store.Ready(ctx, s.kinds, 0)
	if err != nil {
		return err
	}
	s.keepBlocked(ready)
	budget, err := s.store.budgetSnapshot(ctx, now)
	if err != nil {
		return err
	}
	if s.policy.Mode != ModePassive {
		// Explicit operator work bypasses budgets: the operator asked for it now.
		if reason := s.budgetGate(budget); reason != "" {
			gate(reason)
			return nil
		}
	}
	ready = applyShareGate(ready, s.policy, budget)
	ready = readyForMode(ready, s.policy.Mode)
	if len(ready) == 0 {
		gate("queue: no ready jobs")
		return nil
	}
	seconds, err := s.measure(ctx, ready)
	if err != nil {
		return err
	}

	groups := groupCandidates(ready)
	hot, err := s.store.HotModels(ctx, s.policy.ModelDwell)
	if err != nil {
		return err
	}
	markHot(groups, hot)
	rankCandidates(groups, budget)
	s.askBlockedFirst(groups)

	stopped := false
	for index, group := range groups {
		if err := ctx.Err(); err != nil {
			return err
		}
		if id := s.settling.at(s.store.now()); id != "" && s.parallel {
			gate("settling: " + id + " is taking its own claims")
			stopped = true
			break
		}
		budget, err = s.store.budgetSnapshot(ctx, s.store.now())
		if err != nil {
			return err
		}
		if reason := s.budgetGate(budget); reason != "" && s.policy.Mode != ModePassive {
			gate(reason)
			stopped = true
			break
		}
		if shareBlocksGroup(group, groups[index:], s.policy, budget) {
			warn("fair-share: owner " + group.Key.Owner + " is at its share; yielding the tick")
			continue
		}
		if s.policy.MaxModelLoadsPerHour > 0 && !group.Hot && budget.ModelLoads >= s.policy.MaxModelLoadsPerHour {
			warn("budget: model loads per hour exhausted (" + group.Key.Model + ")")
			continue
		}

		limit := s.policy.maxBatchFor(group.Jobs)
		if s.policy.MaxJobsPerHour > 0 {
			remainingJobs := s.policy.MaxJobsPerHour - budget.Jobs
			if remainingJobs <= 0 {
				gate("budget: jobs per hour exhausted")
				stopped = true
				break
			}
			if remainingJobs < limit {
				limit = remainingJobs
			}
		}
		batch := trimBatch(group.Jobs, limit, secondsRemaining(s.policy, budget))
		if len(batch) == 0 {
			gate("budget: seconds per hour exhausted")
			stopped = true
			break
		}

		note, stop, err := s.dispatch(ctx, batch, seconds, p)
		if err != nil {
			return err
		}
		if note != "" {
			warn(note)
		}
		if stop {
			gate(note)
			stopped = true
			break
		}
	}
	p.record(func(r *TickResult) {
		if !stopped && r.Started == 0 && r.Held == 0 {
			r.Gate = "queue: nothing runnable"
		}
	})
	return nil
}

// keepBlocked forgets waiting records of jobs that are no longer ready.
func (s *Scheduler) keepBlocked(ready []Job) {
	ids := make(map[string]bool, len(ready))
	for _, job := range ready {
		ids[job.ID] = true
	}
	maps.DeleteFunc(s.blocked, func(id string, _ capacity.Waiting) bool { return !ids[id] })
}

// blockedSince is when a batch began to wait only for other queued work.
func (s *Scheduler) blockedSince(batch []Job) (time.Time, bool) {
	var since time.Time
	for _, job := range batch {
		if waiting, ok := s.blocked[job.ID]; ok && (since.IsZero() || waiting.Since.Before(since)) {
			since = waiting.Since
		}
	}
	return since, !since.IsZero()
}

// askBlockedFirst puts the jobs that wait for queued work in front of their
// tier, longest first: room that came free is offered to them before anyone
// could pass them.
func (s *Scheduler) askBlockedFirst(groups []*candidate) {
	slices.SortStableFunc(groups, func(a, b *candidate) int {
		if order := b.Tier.rank() - a.Tier.rank(); order != 0 {
			return order
		}
		aSince, aBlocked := s.blockedSince(a.Jobs)
		bSince, bBlocked := s.blockedSince(b.Jobs)
		switch {
		case aBlocked && bBlocked:
			return aSince.Compare(bSince)
		case aBlocked:
			return -1
		case bBlocked:
			return 1
		}
		return 0
	})
}

// waitingBefore lists the jobs a batch would start in front of. Of two that
// both wait, only the one that has waited longer is protected, so they can
// never hold each other back.
func (s *Scheduler) waitingBefore(batch []Job) []capacity.Waiting {
	own := map[string]bool{}
	first := batch[0].ID
	for _, job := range batch {
		own[job.ID] = true
		first = min(first, job.ID)
	}
	since, blocked := s.blockedSince(batch)
	var out []capacity.Waiting
	for _, id := range slices.Sorted(maps.Keys(s.blocked)) {
		waiting := s.blocked[id]
		if own[id] || blocked && (waiting.Since.After(since) || waiting.Since.Equal(since) && id > first) {
			continue
		}
		out = append(out, waiting)
	}
	return out
}

// noteWaiting records whether a held batch waits only for other queued work.
func (s *Scheduler) noteWaiting(batch []Job, tier Tier, pools []string) {
	now := s.store.now()
	for _, job := range batch {
		if len(pools) == 0 {
			delete(s.blocked, job.ID)
			continue
		}
		waiting, known := s.blocked[job.ID]
		if !known {
			waiting.Since = now
		}
		waiting.Tier, waiting.Pools = string(tier), pools
		s.blocked[job.ID] = waiting
	}
}

// measure replaces each job's submitted run time with the measured one where
// completed runs of its series exist, and raises its demand to what those runs
// reached: a series that has used more than it asks for is admitted for what
// it uses. The returned map holds the replaced times by job id, for the run
// record.
func (s *Scheduler) measure(ctx context.Context, jobs []Job) (map[string]float64, error) {
	type key struct{ kind, owner, series string }
	cache := map[key]Measurement{}
	replaced := map[string]float64{}
	for i := range jobs {
		k := key{jobs[i].Kind, jobs[i].Owner, jobs[i].Series}
		measured, seen := cache[k]
		if !seen {
			var err error
			if measured, err = s.store.Measured(ctx, k.kind, k.owner, k.series); err != nil {
				return nil, err
			}
			cache[k] = measured
		}
		if measured.Runs == 0 {
			continue
		}
		jobs[i].Estimate.Seconds = measured.Seconds
		replaced[jobs[i].ID] = measured.Seconds
		gpu := jobs[i].Demand.GPUUUID
		jobs[i].Demand = peakOf(jobs[i].Demand, measured.Peak)
		jobs[i].Demand.GPUUUID = gpu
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
		Prompt:     batch[0].Start.Prompt(),
		ByAgent:    batch[0].AskedByKind == AskedByAgent,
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
func (s *Scheduler) dispatch(ctx context.Context, batch []Job, seconds map[string]float64, p *pass) (gate string, stop bool, err error) {
	request := startRequest(batch)
	request.Behind = s.waitingBefore(batch)
	lease, start, startErr := s.admission.Start(ctx, request)
	started := false
	defer func() {
		if lease != nil && !started {
			releaseLease(lease)
		}
	}()
	hold := func(kind, reason string) error {
		n, err := s.store.hold(ctx, request.JobIDs, batch, kind, reason)
		p.record(func(r *TickResult) { r.Held += n })
		return err
	}
	if startErr != nil {
		if ctx.Err() != nil {
			return "", true, ctx.Err()
		}
		if err := hold(holdError, "the start question failed: "+startErr.Error()); err != nil {
			return "", true, err
		}
		return "start: " + startErr.Error(), false, nil
	}
	if !start.Run {
		s.noteWaiting(batch, request.Tier, start.WaitsFor)
		reason := strings.TrimSpace(start.Reason)
		if reason == "" {
			reason = start.Hold
		}
		if err := hold(start.Hold, reason); err != nil {
			return "", true, err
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
	s.noteWaiting(batch, request.Tier, nil)
	if request.SelfAdmits {
		s.settling.start(leased[0].Job.ID, s.store.now().Add(settleTime))
	}
	p.record(func(r *TickResult) { r.Started += len(leased) })
	started = true
	if !s.parallel {
		return "", false, s.runBatch(ctx, leased, lease, p)
	}
	p.started.Add(1)
	s.running.Add(1)
	go func() {
		defer p.started.Done()
		defer s.running.Done()
		if err := s.runBatch(ctx, leased, lease, p); err != nil {
			p.fail(err)
			select {
			case s.failed <- err:
			default:
			}
		}
		// The room it held is free: ask again without waiting for the interval.
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}()
	return "", false, nil
}

// runBatch runs leased jobs one after another under one admission lease.
func (s *Scheduler) runBatch(ctx context.Context, leased []LeasedJob, lease Lease, p *pass) error {
	defer releaseLease(lease)
	renewable, _ := lease.(capacity.RenewableLease)
	for _, item := range leased {
		err := s.runJob(ctx, item, renewable, p)
		s.settling.end(item.Job.ID)
		if errors.Is(err, ErrLeaseLost) || errors.Is(err, ErrJobNotFound) {
			// It was canceled, or another runner has it: its outcome is theirs.
			p.record(func(r *TickResult) { r.Warnings = append(r.Warnings, "lease: "+err.Error()) })
			continue
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Scheduler) runJob(ctx context.Context, item LeasedJob, admission capacity.RenewableLease, p *pass) error {
	execCtx, stopExec := context.WithCancelCause(ctx)
	defer stopExec(nil)
	claim := item.Job.LeaseClaim()
	endWatch := s.watch(execCtx, item, admission, stopExec)
	defer endWatch()

	outcome, execErr := s.execute(execCtx, item.Job)

	// Bookkeeping must outlive caller cancellation: once a job has been started
	// and executed, its outcome cannot depend on whether the process was asked
	// to stop mid-run.
	recordCtx, cancelRecord := context.WithTimeout(context.WithoutCancel(ctx), bookkeepingTimeout)
	defer cancelRecord()

	attempt := Attempt{Peak: outcome.Peak}
	cause := context.Cause(execCtx)
	var tryLater *TryLaterError
	switch {
	case execErr == nil:
		if _, err := s.store.Complete(recordCtx, Completion{
			JobID: item.Job.ID, Lease: claim, Outcome: StateCompleted,
			ActualSeconds: outcome.ActualSeconds, Items: outcome.Items, Tokens: outcome.Tokens,
			Checkpoint: outcome.Checkpoint, Attempt: attempt,
		}); err != nil {
			return err
		}
		p.record(func(r *TickResult) {
			r.Ran++
			r.Executed = append(r.Executed, item.Job.ID)
		})
		return nil
	case errors.Is(cause, errWithdrawn):
		return s.store.RecordPeak(recordCtx, item.RunID, claim, outcome.Peak)
	case ctx.Err() != nil:
		// The runner is stopping, not the job.
		_, err := s.store.Interrupt(recordCtx, claim, attempt)
		return err
	case errors.As(execErr, &tryLater):
		if _, err := s.store.Defer(recordCtx, DeferOptions{
			JobID: item.Job.ID, Lease: claim, Reason: "the work refused to run for want of capacity: " + tryLater.Reason,
			Backoff: s.policy.backoff, GiveBack: true, ActualSeconds: outcome.ActualSeconds, Attempt: attempt,
		}); err != nil {
			return err
		}
		p.record(func(r *TickResult) { r.Deferred++ })
		return nil
	}

	reason := "execution failed: " + execErr.Error()
	attempt.Failure, attempt.ExitCode = failureOf(execErr)
	switch {
	case errors.Is(cause, ErrTimeLimit):
		attempt.Failure, attempt.ExitCode = FailureTimeLimit, nil
		reason = "stopped at its time limit"
	case errors.Is(cause, errRoomLost):
		attempt.Failure, attempt.ExitCode = FailureLeaseLost, nil
		reason = "stopped: " + errRoomLost.Error()
	}
	p.record(func(r *TickResult) { r.Failed++ })
	// Another attempt would only reach the same limit again.
	if attempt.Failure == FailureTimeLimit || item.Job.Attempts >= item.Job.MaxAttempts {
		_, err := s.store.Complete(recordCtx, Completion{
			JobID: item.Job.ID, Lease: claim, Outcome: StateFailed,
			ActualSeconds: outcome.ActualSeconds, Items: outcome.Items, Tokens: outcome.Tokens,
			Checkpoint: outcome.Checkpoint, Reason: reason, Attempt: attempt,
		})
		return err
	}
	if _, err := s.store.Defer(recordCtx, DeferOptions{
		JobID: item.Job.ID, Lease: claim, Reason: reason,
		Backoff: s.policy.backoff, Failed: true,
		ActualSeconds: outcome.ActualSeconds, Items: outcome.Items, Tokens: outcome.Tokens, Attempt: attempt,
	}); err != nil {
		return err
	}
	p.record(func(r *TickResult) { r.Deferred++ })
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

// watch looks after a running attempt until the returned function is called.
// It renews the job lease, and the capacity claims through capacity.Maintain at
// the broker's own cadence; it stops the attempt when either is lost, because
// continuing would use capacity the broker no longer holds for this job or a
// lease another runner may take. It reads the job every control interval, so a
// cancel stops the work and an extension moves its time limit within seconds.
func (s *Scheduler) watch(ctx context.Context, item LeasedJob, admission capacity.RenewableLease, stop context.CancelCauseFunc) func() {
	claim := item.Job.LeaseClaim()
	started := s.store.now()
	if item.Job.AttemptStartedAt != nil {
		started = *item.Job.AttemptStartedAt
	}
	var scope *capacity.Scope
	if admission != nil {
		scope = capacity.Maintain(ctx, admission)
		go func() {
			<-scope.Context().Done()
			if scope.Lost() != nil {
				stop(errRoomLost)
			}
		}()
	}
	// The store must stay readable while the work winds down after ctx ends.
	storeCtx := context.WithoutCancel(ctx)
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		control := time.NewTicker(s.control)
		defer control.Stop()
		beat := time.NewTicker(max(s.leaseTTL/3, time.Millisecond))
		defer beat.Stop()
		renewed := time.Now()
		for {
			select {
			case <-done:
				return
			case <-beat.C:
				_, err := s.store.HeartbeatLease(storeCtx, claim, s.leaseTTL)
				switch {
				case err == nil:
					renewed = time.Now()
				case errors.Is(err, ErrLeaseLost), time.Since(renewed) >= s.leaseTTL:
					stop(errWithdrawn)
				}
			case <-control.C:
				job, err := s.store.Get(storeCtx, claim.JobID)
				if err != nil {
					// The next heartbeat decides whether the lease still holds.
					continue
				}
				if job.State != StateRunning || job.LeaseClaim() != claim {
					stop(errWithdrawn)
				} else if limit := job.LimitSeconds; limit > 0 && s.store.now().Sub(started).Seconds() >= limit {
					stop(ErrTimeLimit)
				}
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(done)
			if scope != nil {
				// The claims are released by runBatch once the batch ends.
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

// Run selects work until ctx is canceled: every interval, and within seconds of
// a job being submitted, coming due or ending. It returns ctx.Err() on
// shutdown, after the work it started has stopped. One failed pass is retried
// at the next interval, because returning would stop running work over it; Run
// returns the error once passes keep failing.
func (s *Scheduler) Run(ctx context.Context) error {
	ctx, stop := context.WithCancel(ctx)
	defer func() {
		stop()
		s.running.Wait()
	}()
	interval := s.interval
	if interval <= 0 {
		interval = DefaultInterval
	}
	poll := time.NewTicker(readyPoll)
	defer poll.Stop()
	next := time.NewTimer(0)
	defer next.Stop()
	var last time.Time
	var seen string
	var dropped time.Time
	failures := 0
	failing := func(err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if failures++; failures >= maxFailedPasses {
			return err
		}
		return nil
	}
	soon := func() { next.Reset(max(0, min(interval, readyGap)-time.Since(last))) }
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-s.failed:
			if err := failing(err); err != nil {
				return err
			}
			continue
		case <-s.wake:
			soon()
			continue
		case <-poll.C:
			if ready, err := s.store.readyFingerprint(ctx, s.kinds); err == nil && ready != seen {
				seen = ready
				soon()
			}
			continue
		case <-next.C:
		}
		if now := s.store.now(); now.Sub(dropped) >= detailsSweep {
			if _, err := s.store.DropDetails(ctx, now.Add(-DetailsKept)); err == nil {
				dropped = now
			}
		}
		p := s.pass(ctx)
		if !s.parallel {
			p.started.Wait()
		}
		p.mu.Lock()
		err := p.err
		p.mu.Unlock()
		if err == nil {
			failures = 0
		} else if err := failing(err); err != nil {
			return err
		}
		last = time.Now()
		next.Reset(interval)
	}
}

const (
	// DetailsKept is how long a finished job keeps its command, environment and
	// checkpoint. Its ID and outcome are kept for good.
	DetailsKept = 90 * 24 * time.Hour
	// detailsSweep spaces the passes that drop them.
	detailsSweep = time.Hour
	// maxFailedPasses is how many passes in a row may fail before Run gives up.
	maxFailedPasses = 5
)

// Status reports the current queue, budget and last-run view.
func (s *Scheduler) Status(ctx context.Context) (Status, error) {
	return s.store.Status(ctx, StatusOptions{Policy: s.policy})
}
