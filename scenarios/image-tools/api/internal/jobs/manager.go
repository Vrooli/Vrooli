package jobs

import (
	"context"
	"database/sql"

	"errors"
	"fmt"
	"slices"
	"sort"

	"sync"
	"sync/atomic"
	"time"

	"image-tools/internal/access"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
)

// Runner executes a job's actual work. It runs under a server-lifetime context
// (jobCtx) that is canceled only by Cancel or server shutdown — never by a
// client disconnect. emit reports progress (0..100) + a message; the manager
// persists and streams it.
type Runner func(jobCtx context.Context, job Job, emit func(progress int, message string)) (Result, error)

// Result is what a Runner produces.
//
// It is a struct rather than a bare ref string because a backend learns facts
// while running that nothing downstream can reconstruct afterwards: which model
// actually served the request, which tier it ran on, and what the route cost.
// Those were assembled by the AI backends and then dropped one stack frame
// later, so a caller could be billed for a cloud generation with no record of
// the charge anywhere in the system.
type Result struct {
	// Ref is the output reference (blob key / path).
	Ref string
	// Meta carries the backend's own record of the run, keyed by the backend's
	// vocabulary. It is persisted with the job and served on the wire, so a
	// caller reads what happened rather than what it asked for.
	Meta map[string]string
}

// Manager errors.
var (
	// ErrNotFound is returned for an unknown job id.
	ErrNotFound = errors.New("jobs: not found")
	// ErrWaitInterrupted means a saved job has no current worker in this
	// process. Clients can reconnect using the same durable job id.
	ErrWaitInterrupted = errors.New("jobs: waiting interrupted before completion")
	// ErrOutcomeUnavailable is returned if a job stopped but its final write
	// failed. Its last stored state is no longer an actionable status.
	ErrOutcomeUnavailable = errors.New("jobs: final status unavailable")
	// ErrQueueFull is returned when the scheduler queue is saturated.
	ErrQueueFull = errors.New("jobs: queue full")
	// ErrNotStarted is returned when Submit is called before Start.
	ErrNotStarted          = errors.New("jobs: manager not started")
	ErrIdempotencyConflict = errors.New("jobs: client operation id was reused with different input")
)

const queueCapacity = 1024

// Config configures a Manager.
type Config struct {
	// Runner executes work. Required.
	Runner Runner
	// Admit obtains all leases before a job runs. A capacity refusal requeues
	// without executing; Release runs before any terminal event is published.
	Admit Admitter
	// Reroute, when set, is offered every job on a local lane that has not
	// started running, queued or inside admission. It may move the job to
	// another route (see Rerouter); it is never offered a running job.
	Reroute Rerouter
	// Clock supplies timestamps. Defaults to schedule.System().
	Clock schedule.Clock
	// CPUWorkers bounds all local work, including CPU-backed model inference.
	// Platform capacity determines the safe concurrency below this ceiling.
	CPUWorkers int
	// NetworkWorkers is the concurrent network lane size for remote tiers.
	// Defaults to 4 when <= 0.
	NetworkWorkers int
	// Resumable reports whether a job of this operation can be started again
	// from its persisted payload by a later process. Only such jobs are put back
	// on the queue (instead of failed or canceled) when the process drains for a
	// restart, and only while they have not started computing. Inline task jobs
	// (SubmitTask) carry a closure and are never resumable.
	Resumable func(operation string) bool
	// Restartable reports whether a job of this operation may be stopped while
	// it is running and started again later with no loss: its work is idempotent
	// and resumes from what it already wrote (a model download resumes from its
	// staging directory). Such jobs are returned to the queue by a restart drain
	// instead of holding it. It is meaningful only for Resumable operations.
	Restartable func(operation string) bool
	// OnComplete, when set, is called once per job as it reaches a terminal state
	// (succeeded/failed/canceled). The measures recorder uses it to capture op
	// latency + queue-wait without coupling the Manager to the measures package.
	// It must not block; it runs on the finalizing goroutine after subscribers
	// are notified.
	OnComplete func(job Job)
	// OnChange, when set, is called with a snapshot after every durable change
	// to a job (submission, state, progress, restart recovery), so owners can
	// mirror job activity elsewhere. It must not block; it may see the same
	// snapshot more than once.
	OnChange func(job Job)
}

// Manager owns durable jobs, their one priority queue, and admission lifetime.
// Work survives client disconnects and is terminal only after cleanup returns.
type Manager struct {
	st          *store
	runner      Runner
	admit       Admitter
	reroute     Rerouter
	clock       schedule.Clock
	cpuN        int
	netN        int
	onComplete  func(Job)
	onChange    func(Job)
	resumable   func(string) bool
	restartable func(string) bool
	draining    atomic.Bool
	baseCtx     context.Context
	cancel      context.CancelFunc

	mu            sync.Mutex
	entries       map[string]*jobEntry
	pending       []*jobEntry
	wake          chan struct{}
	localActive   int
	networkActive int
	started       bool
	stopped       chan struct{}
	wg            sync.WaitGroup
}

type jobEntry struct {
	mu          sync.Mutex
	job         Job
	waiters     int
	routeValues context.Context
	cancel      context.CancelFunc
	done        chan struct{}
	subs        []chan ProgressEvent
	last        *ProgressEvent
	retryAt     time.Time
	// rerouteAt is the next time the Rerouter is consulted for this entry.
	rerouteAt time.Time
	// move is a re-route decided while the job was inside admission. Setting it
	// cancels the admission; the job never starts running once it is set, and
	// execute applies it after the admission's leases are released.
	move *Reroute
	// pause is set when the process is draining for a restart while the job is
	// inside admission. It cancels the admission like a move does; execute then
	// puts the job back on the queue, persisted, instead of running it.
	pause bool
	// capacityRefusals counts consecutive capacity-busy admissions and sets
	// the next retry delay.
	capacityRefusals int
	persistErr       error
	runner           Runner
}

type testPoolPinner interface {
	ActiveLeaseID() string
	PinTestPool(context.Context, string) (context.Context, error)
}

type valueOverlayContext struct {
	context.Context
	values context.Context
}

func (c valueOverlayContext) Value(key any) any {
	if value := c.values.Value(key); value != nil {
		return value
	}
	return c.Context.Value(key)
}

// New builds a Manager backed by db. Call Start before Submit.
func New(db SQLExecutor, cfg Config) *Manager {
	clk := cfg.Clock
	if clk == nil {
		clk = schedule.System()
	}
	n := cfg.CPUWorkers
	if n <= 0 {
		n = 4
	}
	netN := cfg.NetworkWorkers
	if netN <= 0 {
		netN = 4
	}
	return &Manager{
		st:          newStore(db),
		runner:      cfg.Runner,
		admit:       cfg.Admit,
		reroute:     cfg.Reroute,
		clock:       clk,
		cpuN:        n,
		netN:        netN,
		onComplete:  cfg.OnComplete,
		onChange:    cfg.OnChange,
		resumable:   cfg.Resumable,
		restartable: cfg.Restartable,
		entries:     make(map[string]*jobEntry),
		wake:        make(chan struct{}, 1),
	}
}

// Start performs restart recovery before admitting work. Failed startup never
// exposes a manager that accepts jobs without a running scheduler.
func (m *Manager) Start(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.started {
		return nil
	}
	if m.stopped != nil {
		return errors.New("jobs: a closed manager cannot be started again")
	}
	if m.runner == nil {
		return fmt.Errorf("jobs: runner is required")
	}
	m.baseCtx, m.cancel = context.WithCancel(ctx)
	if err := m.st.migrate(m.baseCtx); err != nil {
		m.cancel()
		return err
	}
	if err := m.recover(); err != nil {
		m.cancel()
		m.entries = make(map[string]*jobEntry)
		m.pending = nil
		return err
	}
	m.started = true
	m.wg.Add(1)
	go m.schedule()
	return nil
}

// Close ends this manager's lifetime. Writers that already entered can finish
// their catalog updates before the owner closes the database. A replacement
// starts with a new manager and recovers only from committed state.
func (m *Manager) Close() {
	m.mu.Lock()
	if done := m.stopped; done != nil {
		m.mu.Unlock()
		<-done
		return
	}
	if !m.started {
		m.mu.Unlock()
		return
	}
	m.started = false
	m.stopped = make(chan struct{})
	cancel := m.cancel
	m.mu.Unlock()
	// A job still inside admission has computed nothing: put it back on the
	// queue for the next process instead of canceling it.
	m.Quiesce(context.Background())
	if cancel != nil {
		cancel()
	}
	m.wg.Wait()
	m.releaseResumable()
	close(m.stopped)
}

// recover settles jobs left non-terminal by a previous process. A job that was
// queued or still inside admission computed nothing, so when its operation is
// resumable it runs from the saved payload. Only operations explicitly marked
// restartable can repeat a running job.
// Other active work may already have billed or written an output. Report its
// interruption. Test-mode jobs and inline tasks are never resumed.
func (m *Manager) recover() error {
	orphans, err := m.st.listNonTerminal(m.baseCtx)
	if err != nil {
		return err
	}
	now := m.clock.Now()
	for _, j := range orphans {
		resume := m.recoverable(j)
		if err := j.recover(now, resume); err != nil {
			return err
		}
		if err := m.st.update(m.baseCtx, j); err != nil {
			return err
		}
		m.changed(j)
		if resume {
			values := access.WithCaller(access.WithOwner(context.Background(), j.Owner), j.Caller)
			entry := &jobEntry{job: j, routeValues: values, done: make(chan struct{})}
			m.entries[j.ID] = entry
			m.pending = append(m.pending, entry)
		}
	}
	return nil
}

func (m *Manager) recoverable(j Job) bool {
	if j.TestMode || !m.canResume(j.Operation) {
		return false
	}
	switch j.State {
	case StateQueued, StateAdmitting:
		return true
	case StateRunning:
		return m.restartable != nil && m.restartable(j.Operation)
	default:
		return false
	}
}

func (j *Job) recover(now time.Time, resume bool) error {
	if !resume {
		j.Error = "interrupted by server restart"
		j.Meta = mergeMeta(j.Meta, map[string]string{MetaFailureKind: string(FailureInterrupted)})
		return j.transition(StateFailed, now, j.Error)
	}
	message := queueMessage(*j, now, "resumed after a restart")
	if j.State == StateQueued {
		j.Message = message
		return nil
	}
	j.StartedAt, j.Progress = nil, 0
	return j.transition(StateQueued, now, message)
}

func (m *Manager) canResume(operation string) bool {
	return m.resumable != nil && m.resumable(operation)
}

// GetByClientOperation returns a durable job by its caller-owned idempotency key.
func (m *Manager) GetByClientOperation(ctx context.Context, operationID string) (Job, error) {
	if operationID == "" {
		return Job{}, ErrNotFound
	}
	job, err := m.st.getByClientOperation(ctx, operationID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Job{}, fmt.Errorf("%w: %s", ErrNotFound, operationID)
		}
		return Job{}, err
	}
	return m.Get(ctx, job.ID)
}

// transition serializes the state change and its durable write against progress
// and cancellation. Active work never runs after a failed transition write.
func (m *Manager) transition(entry *jobEntry, next State, message string) error {
	entry.mu.Lock()
	defer entry.mu.Unlock()
	return m.transitionLocked(entry, next, message)
}

func (m *Manager) transitionLocked(entry *jobEntry, next State, message string) error {
	if err := entry.job.transition(next, m.clock.Now(), message); err != nil {
		entry.persistErr = errors.Join(entry.persistErr, err)
		return err
	}
	return m.persistLocked(entry)
}

func (m *Manager) persistLocked(entry *jobEntry) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(m.baseCtx), 5*time.Second)
	defer cancel()
	err := m.st.update(valueOverlayContext{Context: ctx, values: entry.routeValues}, entry.job)
	if err != nil && entry.job.State.Terminal() {
		err = errors.Join(ErrOutcomeUnavailable, err)
	}
	entry.persistErr = err
	if err != nil {
		return err
	}
	m.changed(entry.job)
	// Finalize sends and closes together. Publishing here too can duplicate
	// completion or fill the subscriber buffer before the final event.
	if entry.job.State.Terminal() {
		return err
	}
	ev := m.event(entry.job)
	entry.last = &ev
	for _, sub := range entry.subs {
		trySend(sub, ev)
	}
	return err
}

// changed reports a durable job change to the owner's observer.
func (m *Manager) changed(job Job) {
	if m.onChange != nil {
		m.onChange(job)
	}
}

// Duplicate updates can arrive on every downloaded chunk. Retain a sparse
// heartbeat for active streams without repeatedly writing the same state.
const duplicateProgressInterval = 30 * time.Second

func (m *Manager) updateProgress(entry *jobEntry, state State, progress int, message string) {
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.job.State != state || entry.pause || entry.move != nil {
		return
	}
	progress = max(0, min(100, progress))
	if entry.persistErr == nil && entry.last != nil && entry.job.Progress == progress && entry.job.Message == message {
		elapsed := m.clock.Now().Sub(entry.last.At)
		if elapsed >= 0 && elapsed < duplicateProgressInterval {
			return
		}
	}
	entry.job.clearCapacityWait()
	entry.job.Progress = progress
	entry.job.Message = message
	_ = m.persistLocked(entry)
}

func (m *Manager) progress(entry *jobEntry, progress int, message string) {
	m.updateProgress(entry, StateRunning, progress, message)
}

// admissionProgress reports long admission preparation (for example acquiring
// model weights) while the job is still admitting. It never changes state.
func (m *Manager) admissionProgress(entry *jobEntry, progress int, message string) {
	m.updateProgress(entry, StateAdmitting, progress, message)
}

func (m *Manager) complete(entry *jobEntry, result Result, runErr error, canceled bool) {
	entry.mu.Lock()
	if entry.job.State.Terminal() {
		entry.mu.Unlock()
		return
	}
	job := &entry.job
	// A result can update route facts. The scheduler owns retry counts.
	meta := mergeMeta(routeMetaOf(job.Meta), result.Meta, capacityRetryMetaOf(job.Meta))
	state, message := outcome(runErr, canceled || job.State == StateCanceling)
	if state == StateSucceeded {
		job.ResultRef, job.Meta, job.Progress = result.Ref, meta, 100
	} else {
		job.Meta, job.ResultRef = failedExecutionEvidence(meta), ""
		if state == StateFailed {
			job.Error = message
			job.Meta = mergeMeta(job.Meta, failureMeta(runErr))
		}
	}
	_ = m.transitionLocked(entry, state, message)
	entry.mu.Unlock()
	m.finish(entry)
}

func outcome(err error, canceled bool) (State, string) {
	switch {
	case errors.Is(err, ErrReleaseFailed):
		return StateFailed, err.Error()
	case errors.Is(err, ErrExecutionTimeLimit):
		return StateFailed, "execution time limit exceeded"
	case canceled:
		return StateCanceled, "canceled"
	case err != nil:
		return StateFailed, err.Error()
	default:
		return StateSucceeded, "completed"
	}
}

func (m *Manager) finish(entry *jobEntry) {
	entry.mu.Lock()
	final := entry.job
	entry.mu.Unlock()
	m.finalizeEntry(entry, final)
}

// finalizeEntry records the terminal state, emits a final event, and closes the
// done channel + subscribers exactly once.
func (m *Manager) finalizeEntry(entry *jobEntry, final Job) {
	entry.mu.Lock()
	entry.job = final
	select {
	case <-entry.done:
		// already finalized
		entry.mu.Unlock()
		return
	default:
	}
	durable := final.State.Terminal() && entry.persistErr == nil
	ev := m.event(final)
	for _, sub := range entry.subs {
		if durable {
			trySend(sub, ev)
		}
		close(sub)
	}
	entry.waiters -= len(entry.subs)
	entry.subs = nil
	// Subscribers and existing waiters keep their own references. Only a failed
	// write still needs the memory copy to expose its persistence error.
	close(entry.done)
	entry.mu.Unlock()
	if durable {
		m.mu.Lock()
		delete(m.entries, final.ID)
		m.mu.Unlock()
	}

	if m.onComplete != nil && durable {
		m.onComplete(final)
	}
}

func (m *Manager) event(j Job) ProgressEvent {
	return ProgressEvent{JobID: j.ID, State: j.State, Progress: j.Progress, Message: j.Message, At: m.clock.Now()}
}

// Producers hold entry.mu. Leave one slot for the single terminal event,
// even when a subscriber stops reading intermediate updates.
func trySend(ch chan ProgressEvent, ev ProgressEvent) {
	if !ev.State.Terminal() && len(ch) >= cap(ch)-1 {
		return
	}
	select {
	case ch <- ev:
	default:
	}
}

// The in-memory path must enforce the same partition as the SQL lookup.
// The entry retains the original owner and test route for its entire lifetime.
func (m *Manager) ownedEntry(ctx context.Context, id string) (*jobEntry, bool) {
	m.mu.Lock()
	entry := m.entries[id]
	m.mu.Unlock()
	if entry == nil || access.Owner(entry.routeValues) != access.Owner(ctx) || database.IsTestMode(entry.routeValues) != database.IsTestMode(ctx) {
		return nil, false
	}
	return entry, true
}

// A late cancel is idempotent and a late subscriber gets the saved outcome.
// Use the owner's normal catalog lookup, including after a process restart.
func (m *Manager) terminalRecord(ctx context.Context, id string) (Job, error) {
	job, err := m.st.get(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if err == nil && !job.State.Terminal() {
		return Job{}, ErrWaitInterrupted
	}
	return job, err
}

// Cancel marks active jobs canceling and signals their execution context.
// Wait remains attached until resource cleanup finishes. Queued jobs own no
// claims and can become canceled immediately.
func (m *Manager) Cancel(ctx context.Context, id string) error {
	entry, ok := m.ownedEntry(ctx, id)
	if !ok {
		_, err := m.terminalRecord(ctx, id)
		return err
	}
	entry.mu.Lock()
	if entry.job.State.Terminal() || entry.job.State == StateCanceling {
		err := entry.persistErr
		entry.mu.Unlock()
		return err
	}
	active := entry.cancel != nil
	state := StateCanceled
	message := "canceled"
	if active {
		state, message = StateCanceling, "canceling"
	}
	err := m.transitionLocked(entry, state, message)
	cancel := entry.cancel
	entry.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if !active {
		m.finish(entry)
		m.signal()
	}
	return err
}

// Wait blocks ONCE until the job is terminal, then returns it. If ctx is
// canceled first, Wait returns ctx.Err() WITHOUT affecting the job (the work
// continues server-side) — this is what makes a client disconnect survivable.
func (m *Manager) Wait(ctx context.Context, id string) (Job, error) {
	entry, ok := m.ownedEntry(ctx, id)
	if !ok {
		return m.terminalRecord(ctx, id)
	}
	entry.mu.Lock()
	if !entry.job.State.Terminal() {
		entry.waiters++
		defer func() {
			entry.mu.Lock()
			entry.waiters--
			entry.mu.Unlock()
		}()
	}
	entry.mu.Unlock()
	select {
	case <-entry.done:
		entry.mu.Lock()
		j, err := entry.job, entry.persistErr
		entry.mu.Unlock()
		if err == nil && !j.State.Terminal() {
			return Job{}, ErrWaitInterrupted
		}
		return j, err
	case <-ctx.Done():
		return Job{}, ctx.Err()
	}
}

// Get returns the current job record.
func (m *Manager) Get(ctx context.Context, id string) (Job, error) {
	entry, ok := m.ownedEntry(ctx, id)
	if ok {
		entry.mu.Lock()
		j, err := entry.job, entry.persistErr
		entry.mu.Unlock()
		if j.State.Terminal() && err != nil {
			return Job{}, err
		}
		return j, nil
	}
	j, err := m.st.get(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Job{}, fmt.Errorf("%w: %s", ErrNotFound, id)
		}
		return Job{}, err
	}
	return j, nil
}

// List returns recent jobs, newest first.
func (m *Manager) List(ctx context.Context, limit int) ([]Job, error) {
	return m.st.list(ctx, limit)
}

// ListPage returns one stable page of recent jobs and an opaque cursor when
// more jobs remain. The legacy List method remains for bounded internal reads.
func (m *Manager) ListPage(ctx context.Context, limit int, cursor string) ([]Job, string, error) {
	return m.st.listPage(ctx, limit, cursor)
}

// ActivityPage includes all active jobs on the first page so a paused or
// long-running job never disappears behind a batch of newer work.
func (m *Manager) ActivityPage(ctx context.Context, limit int, cursor string) ([]Job, string, error) {
	return m.st.page(ctx, limit, cursor, true)
}

// ListRetentionCandidates returns the oldest successful jobs with managed
// output blobs older than before. It is intentionally separate from List so a
// cleanup owner cannot accidentally treat arbitrary recent or caller-owned job
// references as reclaimable.
func (m *Manager) ListRetentionCandidates(ctx context.Context, before time.Time, limit int) ([]Job, error) {
	return m.st.listRetentionCandidates(ctx, before, limit)
}

// ListManagedOutputs returns every successful job with a managed out/ blob,
// oldest first, bounded by limit. It feeds the owner retention loop, which must
// see every reference to a key before deciding the key is reclaimable.
func (m *Manager) ListManagedOutputs(ctx context.Context, limit int) ([]Job, error) {
	return m.st.listManagedOutputs(ctx, limit)
}

// ListRouteRefusals returns the newest jobs whose meta records a refused cloud
// route, for the cloud cooldown.
func (m *Manager) ListRouteRefusals(ctx context.Context, limit int) ([]Job, error) {
	return m.st.listRouteRefusals(ctx, limit)
}

// ListActive returns queued and running jobs. Retention uses it to protect
// blobs an in-flight job consumes as input.
func (m *Manager) ListActive(ctx context.Context) ([]Job, error) {
	return m.st.listNonTerminal(ctx)
}

// HeavyJobSnapshot reports the in-memory state of heavyweight local model/image
// queue jobs and their active server-side Wait/Watch consumers. The legacy
// LaneGPU queue name does not prove physical GPU placement. It is intentionally
// owner-local: the manager knows which durable jobs it currently executes and
// whether a response is still attached. The returned snapshot is complete for
// this manager instance; it does not claim to inventory unrelated processes.
func (m *Manager) HeavyJobSnapshot(ctx context.Context) HeavyJobSnapshot {
	now := m.clock.Now().UTC()
	m.mu.Lock()
	entries := make([]*jobEntry, 0, len(m.entries))
	for _, entry := range m.entries {
		entries = append(entries, entry)
	}
	m.mu.Unlock()

	snapshot := HeavyJobSnapshot{ObservedAt: now, Complete: true, Jobs: make([]HeavyJobObservation, 0)}
	for _, entry := range entries {
		entry.mu.Lock()
		job := entry.job
		waiters := entry.waiters
		entry.mu.Unlock()
		if job.Owner != access.Owner(ctx) || job.TestMode != database.IsTestMode(ctx) || job.Lane != LaneGPU || job.StartedAt == nil {
			continue
		}
		snapshot.Jobs = append(snapshot.Jobs, HeavyJobObservation{
			OwnerID: "image-tools", JobID: job.ID, Operation: job.Operation,
			State: string(job.State), StartedAt: *job.StartedAt,
			WaiterCount: waiters, Heavy: true,
		})
	}
	sort.Slice(snapshot.Jobs, func(i, j int) bool { return snapshot.Jobs[i].JobID < snapshot.Jobs[j].JobID })
	return snapshot
}

// Subscribe returns a channel of progress events for the job and an unsubscribe
// function. The last known event (if any) is replayed immediately. The channel
// is closed when the job reaches a terminal state or unsubscribe is called.
func (m *Manager) Subscribe(ctx context.Context, id string) (<-chan ProgressEvent, func(), error) {
	entry, ok := m.ownedEntry(ctx, id)
	if !ok {
		job, err := m.terminalRecord(ctx, id)
		if err != nil {
			return nil, nil, err
		}
		return m.replayFinal(job)
	}
	entry.mu.Lock()
	if entry.job.State.Terminal() {
		job, err := entry.job, entry.persistErr
		entry.mu.Unlock()
		if err != nil {
			return nil, nil, err
		}
		return m.replayFinal(job)
	}
	select {
	case <-entry.done:
		entry.mu.Unlock()
		return nil, nil, ErrWaitInterrupted
	default:
	}
	sub := make(chan ProgressEvent, 64)
	entry.waiters++
	if entry.last != nil {
		trySend(sub, *entry.last)
	} else {
		// Submitted and recovered jobs can sit behind a pause indefinitely.
		trySend(sub, m.event(entry.job))
	}
	entry.subs = append(entry.subs, sub)
	entry.mu.Unlock()

	unsub := func() {
		entry.mu.Lock()
		defer entry.mu.Unlock()
		if i := slices.Index(entry.subs, sub); i >= 0 {
			entry.subs = slices.Delete(entry.subs, i, i+1)
			close(sub)
			entry.waiters--
		}
	}
	return sub, unsub, nil
}

func (m *Manager) replayFinal(job Job) (<-chan ProgressEvent, func(), error) {
	ch := make(chan ProgressEvent, 1)
	ch <- m.event(job)
	close(ch)
	return ch, func() {}, nil
}

// normalizeLane folds an unknown or empty lane onto the CPU lane; the three
// declared lanes pass through.
func normalizeLane(lane Lane) Lane {
	switch lane {
	case LaneGPU, LaneCPU, LaneNetwork:
		return lane
	default:
		return LaneCPU
	}
}
