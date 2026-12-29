package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ErrCapacityBusy means no work started and the scheduler may retry admission.
// It must never be returned for a transport error or failed claim rollback.
var ErrCapacityBusy = errors.New("jobs: capacity is busy")

// CapacityWait is a measured shortfall suitable for display. Outer layers
// can wrap the error with operation context without exposing internal names
// in the job stream. Only the scheduler can promise a retry.
type CapacityWait struct {
	Reason        string
	ReclaimFailed bool
	Shortfall     *Shortfall
}

func (w CapacityWait) Error() string { return w.Reason }
func (w CapacityWait) Unwrap() error { return ErrCapacityBusy }

// ErrPreparedAdmissionBusy means staging completed but inference could not
// obtain its lease. It permits admission backoff from an already-running job.
var ErrPreparedAdmissionBusy = errors.New("jobs: prepared inference is waiting for capacity")

// ErrReleaseFailed means owned effects could not be reconciled. A canceled job
// with this error is failed, never presented as cleaned up.
var ErrReleaseFailed = errors.New("jobs: resource cleanup failed")

// ErrReleaseLeaksWork marks a release failure that left running work or files
// behind (a worker that did not stop, temporary output that was not verified
// removed), as opposed to ledger claims whose TTL reclaims them. Such a failure
// fails the job even when its inference succeeded.
var ErrReleaseLeaksWork = errors.New("jobs: release left work or files behind")

// ErrExecutionTimeLimit means the job's own ExecutionTimeoutSeconds elapsed.
// Other deadlines (a capacity call, a lease heartbeat) keep their real cause.
var ErrExecutionTimeLimit = errors.New("jobs: execution time limit exceeded")

// Admission transfers exact resource ownership to the job scheduler. Context
// may include a bound device or prepared worker. Release must stop work before
// relinquishing its claims and must be safe with an already-canceled context.
type Admission struct {
	Context context.Context
	Release func(context.Context) error
	// ReleaseRetryable declares Release idempotent and its claims TTL-recovered:
	// parts that released are not repeated and failed parts may be retried. The
	// manager then retries a failed release with backoff (host capacity locks
	// are shared fleet-wide and briefly contended). If the budget is exhausted
	// after the work succeeded, the job keeps its result and records the
	// unconfirmed release in its meta, unless the failure wraps
	// ErrReleaseLeaksWork. Without this flag, one failed attempt fails the job.
	ReleaseRetryable bool
	// Meta carries admission facts, including cleanup results. The scheduler
	// merges it only after Release has returned.
	Meta map[string]string
}

type Admitter func(context.Context, Job) (Admission, error)

type admissionProgressKey struct{}

// WithAdmissionProgress attaches the reporter an Admitter uses for long
// preparation that happens before any lease is held (for example acquiring a
// model's weights). The scheduler installs it for every admission attempt.
func WithAdmissionProgress(ctx context.Context, report func(progress int, message string)) context.Context {
	if report == nil {
		return ctx
	}
	return context.WithValue(ctx, admissionProgressKey{}, report)
}

// AdmissionProgress returns the admission-phase progress reporter, or a no-op
// when the caller is not the job scheduler.
func AdmissionProgress(ctx context.Context) func(progress int, message string) {
	if report, ok := ctx.Value(admissionProgressKey{}).(func(int, string)); ok && report != nil {
		return report
	}
	return func(int, string) {}
}

const (
	admissionRetry    = 500 * time.Millisecond
	maxAdmissionRetry = 16 * time.Second
	priorityAge       = 30 * time.Second
)

func (m *Manager) acquire(ctx context.Context, job Job) (admission Admission, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("job admission panicked: %v", recovered)
		}
	}()
	if m.admit == nil {
		return Admission{Context: ctx}, nil
	}
	return m.admit(ctx, job)
}

func (m *Manager) signal() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// schedule is the only dispatch loop. It shares priority and aging across all
// operations and retains separate local/network ceilings, not FIFO lanes.
func (m *Manager) schedule() {
	defer m.wg.Done()
	timer := m.clock.NewTicker(admissionRetry)
	defer timer.Stop()
	for {
		select {
		case <-m.baseCtx.Done():
			m.cancelPending()
			return
		case <-m.wake:
		case <-timer.C():
		}
		m.rerouteDue()
		for {
			entry, lane := m.dequeue()
			if entry == nil {
				break
			}
			m.wg.Add(1)
			go m.execute(entry, lane)
		}
	}
}

const (
	// rerouteRecheck paces how often a waiting job is offered to the Rerouter.
	rerouteRecheck = time.Second
	// rerouteRetry paces the next offer after the Rerouter wanted to move a job
	// but could not (for example a spend cap), so a refusal is not re-evaluated
	// against the ledger every dispatch tick.
	rerouteRetry = 30 * time.Second
)

// errAdmissionRerouted ends an admission that was cancelled to move its job.
var errAdmissionRerouted = errors.New("admission cancelled to re-route the job")

// rerouteDue offers every local job that has not started running to the
// Rerouter: queued jobs, and jobs inside admission (waiting on capacity or
// preparing a model, which is where long local waits actually happen). It runs
// on the dispatch goroutine, the only place jobs leave the pending queue, so a
// queued job offered here cannot start admission while its move is applied.
func (m *Manager) rerouteDue() {
	if m.reroute == nil {
		return
	}
	now := m.clock.Now()
	m.mu.Lock()
	var due []*jobEntry
	for _, entry := range m.entries {
		entry.mu.Lock()
		if entry.offerable(now) {
			due = append(due, entry)
		}
		entry.mu.Unlock()
	}
	m.mu.Unlock()
	for _, entry := range due {
		m.rerouteEntry(entry, now)
	}
}

// Called under entry.mu, including after an external decision returns.
func (e *jobEntry) offerable(now time.Time) bool {
	waiting := e.job.State == StateQueued || e.job.State == StateAdmitting && e.cancel != nil
	return waiting && e.move == nil && !e.pause && !scheduledLater(e.job, now) && e.job.Lane != LaneNetwork && !e.rerouteAt.After(now)
}

func (m *Manager) rerouteEntry(entry *jobEntry, now time.Time) {
	entry.mu.Lock()
	job, values := entry.job, entry.routeValues
	entry.mu.Unlock()
	move, err := m.runReroute(valueOverlayContext{Context: m.baseCtx, values: values}, job)
	next := now.Add(rerouteRecheck)
	if err != nil {
		slog.Warn("jobs: reroute declined", "job", job.ID, "error", err)
		next = now.Add(rerouteRetry)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if !entry.offerable(now) {
		return
	}
	entry.rerouteAt = next
	if move == nil {
		return
	}
	if entry.job.State == StateAdmitting {
		// startRunning checks this claim under the same lock. The old
		// admission releases its leases before the new lane can be entered.
		entry.move = move
		slog.Info("rerouting job before admission", "job", job.ID, "reason", move.Message)
		entry.cancel()
		return
	}
	if slices.Contains(m.pending, entry) {
		if err := m.replaceLocked(entry, move.apply(entry.job)); err != nil {
			slog.Warn("jobs: reroute not recorded", "job", job.ID, "error", err)
		}
	}
}

// A move carries the same receipt whether it was offered in the queue or
// claimed during admission. A failed write restores the entire prior job.
func (move Reroute) apply(j Job) Job {
	j.Payload, j.Lane, j.EstimatedSeconds, j.Message = move.Payload, normalizeLane(move.Lane), move.EstimatedSeconds, move.Message
	j.Meta = mergeMeta(j.Meta, move.Meta)
	j.clearCapacityWait()
	return j
}

func (m *Manager) replaceLocked(entry *jobEntry, next Job) error {
	prior := entry.job
	entry.job = next
	if err := m.persistLocked(entry); err != nil {
		entry.job = prior
		return err
	}
	return nil
}

func (m *Manager) runReroute(ctx context.Context, job Job) (move *Reroute, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			move, err = nil, fmt.Errorf("job reroute panicked: %v", recovered)
		}
	}()
	return m.reroute(ctx, job)
}

// The caller holds m.mu. Shutdown refuses a fresh dispatch or retry,
// while paused work may still be parked for a later process.
func (m *Manager) dispatching() bool { return m.started && m.baseCtx.Err() == nil }

func (m *Manager) dequeue() (*jobEntry, Lane) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.dispatching() || m.draining.Load() {
		return nil, ""
	}
	now := m.clock.Now()
	best, bestRank := -1, -1
	var lane Lane
	// Compact terminal entries during the same scan used for scheduling.
	pending := m.pending[:0]
	for _, entry := range m.pending {
		entry.mu.Lock()
		j, when := entry.job, entry.retryAt
		entry.mu.Unlock()
		if j.State.Terminal() {
			continue
		}
		rank := priorityRank(j.Priority) + int(now.Sub(j.CreatedAt)/priorityAge)
		if rank > bestRank && m.available(j, when, now) {
			best, bestRank, lane = len(pending), rank, j.Lane
		}
		pending = append(pending, entry)
	}
	clear(m.pending[len(pending):])
	m.pending = pending
	if best < 0 {
		return nil, ""
	}
	entry := pending[best]
	m.pending = slices.Delete(pending, best, best+1)
	if lane == LaneNetwork {
		m.networkActive++
	} else {
		m.localActive++
	}
	return entry, lane
}

func (m *Manager) available(job Job, retryAt, now time.Time) bool {
	if scheduledLater(job, now) || retryAt.After(now) {
		return false
	}
	if job.Lane == LaneNetwork {
		return m.networkActive < m.netN
	}
	return m.localActive < m.cpuN
}

// finishedSlot returns a dispatch slot. A local job that reached a terminal
// state has released its capacity leases, so queued local work is retried now
// instead of after its capacity backoff. A requeued job freed nothing.
func (m *Manager) finishedSlot(entry *jobEntry, lane Lane) {
	m.mu.Lock()
	entry.mu.Lock()
	// The slot is the ceiling this execution took, not the job's current lane:
	// a re-route out of admission changes the lane while the slot is held. A
	// moved job freed local capacity just as a finished one did.
	network := lane == LaneNetwork
	released := entry.job.State.Terminal() || (entry.job.State == StateQueued && entry.job.Lane == LaneNetwork && !network)
	entry.mu.Unlock()
	if network {
		m.networkActive--
	} else {
		m.localActive--
		if released {
			for _, waiting := range m.pending {
				waiting.mu.Lock()
				if waiting.job.Lane != LaneNetwork {
					waiting.retryAt = time.Time{}
				}
				waiting.mu.Unlock()
			}
		}
	}
	m.mu.Unlock()
	m.signal()
}

// capacityBackoff doubles the admission retry delay after each consecutive
// capacity refusal, up to maxAdmissionRetry. Each attempt consults the shared
// host broker, so a saturated host must not be polled at a fixed short rate.
func capacityBackoff(refusals int) time.Duration {
	delay := admissionRetry
	for i := 0; i < refusals && delay < maxAdmissionRetry; i++ {
		delay *= 2
	}
	return min(delay, maxAdmissionRetry)
}

// Decide once, after cleanup. A pause can arrive during a slow release.
// Both locks stay held until the receipt and pending queue agree.
func (m *Manager) requeue(entry *jobEntry, ref string, runErr error, canceled bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry.mu.Lock()
	defer entry.mu.Unlock()
	j := entry.job
	if !j.State.CanTransition(StateQueued) {
		return false
	}
	if entry.pause && entry.move == nil {
		entry.pause = false
		j.Message = queueMessage(j, m.clock.Now(), "paused for a restart; it resumes automatically afterwards")
		return m.queueLocked(entry, j, 0, 0)
	}
	// A route refusal only permits replay before any output exists.
	if ref != "" || !m.dispatching() {
		return false
	}
	if entry.move != nil {
		move := entry.move
		entry.move = nil
		return m.moveLocked(entry, *move)
	}
	if canceled || runErr == nil {
		return false
	}
	var back *RouteBackError
	if errors.As(runErr, &back) {
		return m.moveLocked(entry, back.Move)
	}
	return m.retryLocked(entry, runErr)
}

func (m *Manager) moveLocked(entry *jobEntry, move Reroute) bool {
	if m.queueLocked(entry, move.apply(entry.job), 0, 0) {
		entry.rerouteAt = m.clock.Now().Add(rerouteRecheck)
		return true
	}
	// On a failed admission move, wait on the original, durable route.
	if entry.job.State != StateAdmitting {
		return false
	}
	return m.waitForCapacityLocked(entry, entry.job, "re-route could not be recorded; waiting locally", nil)
}

func (m *Manager) retryLocked(entry *jobEntry, err error) bool {
	j := entry.job
	if j.State == StateAdmitting && errors.Is(err, ErrCapacityBusy) || j.State == StateRunning && errors.Is(err, ErrPreparedAdmissionBusy) {
		var wait CapacityWait
		if errors.As(err, &wait) {
			if wait.ReclaimFailed {
				j.Meta = mergeMeta(j.Meta, map[string]string{MetaReclaimFailed: "true"})
			}
			return m.waitForCapacityLocked(entry, j, wait.Error()+" Retrying automatically.", wait.Shortfall)
		}
		return m.waitForCapacityLocked(entry, j, err.Error(), nil)
	}
	// A run that lost promised capacity gets one retry, distinct from
	// waiting for admission before computation starts.
	count := capacityRetriesOf(j.Meta)
	if j.State != StateRunning || KindOf(err) != FailureCapacity || count >= maxRunCapacityRetries {
		return false
	}
	reason := firstLine(err.Error())
	j.Message = "retrying after the run lost capacity: " + reason
	j.Meta = mergeMeta(j.Meta, map[string]string{MetaCapacityRetries: strconv.Itoa(count + 1), MetaCapacityRetryReason: reason})
	switch {
	case errors.Is(err, ErrRetryOnCPU):
		j.Meta[MetaCapacityRetryDevice] = "cpu"
	case errors.Is(err, ErrRetryOnStreamedGPU):
		j.Meta[MetaCapacityRetryDevice] = "gpu"
		j.Message = "retrying with streamed GPU execution: " + reason
	}
	return m.queueLocked(entry, j, runCapacityBackoff, entry.capacityRefusals)
}

func (m *Manager) waitForCapacityLocked(entry *jobEntry, j Job, message string, shortfall *Shortfall) bool {
	j.Message = message
	j.recordWait(shortfall, m.clock.Now())
	return m.queueLocked(entry, j, capacityBackoff(entry.capacityRefusals), entry.capacityRefusals+1)
}

// Caller holds m.mu and entry.mu. Reset execution state only for work
// which has started or changed route. Admission backoff keeps progress.
func (m *Manager) queueLocked(entry *jobEntry, j Job, delay time.Duration, refusals int) bool {
	if j.State == StateRunning || delay == 0 {
		j.Progress, j.StartedAt = 0, nil
	}
	if err := j.transition(StateQueued, m.clock.Now(), j.Message); err != nil {
		return false
	}
	if err := m.replaceLocked(entry, j); err != nil {
		slog.Warn("jobs: requeue not recorded", "job", j.ID, "error", err)
		return false
	}
	entry.cancel = nil
	entry.retryAt = time.Time{}
	if delay != 0 {
		entry.retryAt = m.clock.Now().Add(delay)
	}
	entry.capacityRefusals = refusals
	m.pending = append(m.pending, entry)
	return true
}

// capacityRetriesOf reads how many times a job went back after its run lost capacity.
func capacityRetriesOf(meta map[string]string) int {
	n, _ := strconv.Atoi(meta[MetaCapacityRetries])
	return n
}

// capacityRetryMetaOf is the retry record in a job's meta, nil when it never went back.
func capacityRetryMetaOf(meta map[string]string) map[string]string {
	if meta[MetaCapacityRetries] == "" {
		return nil
	}
	out := map[string]string{MetaCapacityRetries: meta[MetaCapacityRetries], MetaCapacityRetryReason: meta[MetaCapacityRetryReason]}
	if meta[MetaCapacityRetryDevice] != "" {
		out[MetaCapacityRetryDevice] = meta[MetaCapacityRetryDevice]
	}
	return out
}

// firstLine is the first line of text, capped, for a status message or meta value.
func firstLine(text string) string {
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		text = text[:i]
	}
	if len(text) > 240 {
		text = text[:240]
	}
	return text
}

func (m *Manager) cancelPending() {
	m.mu.Lock()
	pending := m.pending
	m.pending = nil
	m.mu.Unlock()
	var keep []*jobEntry
	for _, entry := range pending {
		entry.mu.Lock()
		id, resumable := entry.job.ID, m.entryResumable(entry)
		entry.mu.Unlock()
		if resumable {
			// Queued work that a later process can run stays queued.
			keep = append(keep, entry)
			continue
		}
		_ = m.Cancel(entry.routeValues, id)
	}
	if len(keep) > 0 {
		m.mu.Lock()
		m.pending = append(m.pending, keep...)
		m.mu.Unlock()
	}
}
