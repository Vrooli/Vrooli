package runs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/schedule"
)

// DefaultWaitTimeout bounds a WaitRun call that passes timeout_seconds <= 0, so
// a block-once wait can never hang forever even if the node vanishes without a
// terminal event. The CLI surfaces a timed-out wait as exit 124 (like
// test-genie), and the operator re-issues the wait.
const DefaultWaitTimeout = 30 * time.Minute

// subscriberBuffer bounds a live event subscriber's channel. A slow streaming
// client that fills its buffer drops the overflow rather than blocking the
// ingest path; it can always GetRun to read the full persisted history.
const subscriberBuffer = 256

// Service is the application-layer surface the runs handlers depend on. It owns
// the durable lifecycle (create/get/list/abort), the node-event ingest that
// drives status transitions, and the in-memory coordination durability needs:
// block-once Wait and live Subscribe fan-out.
type Service interface {
	// Create persists a new QUEUED run for an already-validated job.
	Create(ctx context.Context, in CreateInput) (Run, error)

	// Lookup returns just the authoritative row. Access checks must not
	// fetch unbounded log history for a run the caller may not own.
	Lookup(ctx context.Context, id string) (Run, error)

	// Get returns a run and its full persisted event history.
	Get(ctx context.Context, id string) (Run, []RunEvent, error)

	// List returns runs newest-first, narrowed by filter.
	List(ctx context.Context, filter ListFilter) ([]Run, error)

	// AppendEvent ingests one RunEvent streamed from the node-agent. It persists
	// the event, drives the run's status transition (running on the first STATUS,
	// terminal on EXIT), wakes block-once waiters on a terminal transition, and
	// fans the event out to live subscribers. Unknown and terminal runs
	// decline events, except an exact repeat of a recorded reviewed exit.
	AppendEvent(ctx context.Context, ev RunEvent) (accepted bool, err error)

	// Wait blocks until the run reaches a terminal status or the timeout
	// elapses, returning exactly once. timedOut is true when the deadline
	// elapsed first (the returned Run is the latest non-terminal snapshot).
	Wait(ctx context.Context, id string, timeout time.Duration) (run Run, timedOut bool, err error)

	// Abort records a cancellation request and returns the run. It remains
	// CANCEL_REQUESTED until the node reports termination, or becomes UNCERTAIN
	// when the cancel delivery cannot be established. Idempotent on an already-
	// terminal run (returns it unchanged).
	Abort(ctx context.Context, id, reason string) (Run, error)

	// Subscribe registers a live event subscriber for the run, returning a
	// channel that receives subsequent AppendEvent events and an unsubscribe
	// func the caller MUST invoke. Use with Get to replay history then tail.
	Subscribe(id string) (<-chan RunEvent, func())

	// RecordDeliveryAck durably records an idempotent transport receipt.
	RecordDeliveryAck(ctx context.Context, ack DeliveryAck) error

	// MarkDeliveryState updates the server-owned delivery projection used by the
	// queue scheduler and boot reconciliation.
	MarkDeliveryState(ctx context.Context, runID string, status RunStatus, detail string, at time.Time, leaseExpiresAt ...time.Time) error
}

type service struct {
	repo         Repository
	clock        schedule.Clock
	coord        *coordinator
	terminalHook TerminalHook
	canceller    Canceller
}

// TerminalHook is invoked (best-effort) whenever a run reaches a terminal status
// — a node-reported EXIT or a cancellation of queued work. The per-node job
// scheduler (queue domain) wires it to free the run's slot and promote the next
// queued job. It must not block (it runs on the ingest/abort path).
type TerminalHook func(ctx context.Context, run Run)

// Canceller is the channel-push seam used to tell a node to STOP an in-flight
// run when cancellation is requested (the AbortJob frame). Its delivery count
// is part of the evidence: without a confirmed push the run remains uncertain.
type Canceller interface {
	CancelJob(ctx context.Context, nodeID, runID, reason string) (delivered int, err error)
}

// Option customises the service.
type Option func(*service)

// WithTerminalHook sets the run-terminal hook (the queue scheduler's slot
// release).
func WithTerminalHook(h TerminalHook) Option {
	return func(s *service) { s.terminalHook = h }
}

// WithCanceller sets the node-cancel seam so AbortRun pushes an AbortJob to the
// node.
func WithCanceller(c Canceller) Option {
	return func(s *service) { s.canceller = c }
}

// NewService constructs the production Service with an empty coordinator. A
// single instance is shared between the runs handler (operator + node ingest)
// and the dispatch handler (Create) so the in-memory waiter/subscriber state is
// coherent across both call sites.
func NewService(repo Repository, clk schedule.Clock, opts ...Option) Service {
	s := &service{repo: repo, clock: clk, coord: newCoordinator()}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// fireTerminal best-effort notifies the terminal hook that run reached a
// terminal status (frees a queue slot).
func (s *service) fireTerminal(ctx context.Context, run Run) {
	if s.terminalHook != nil {
		s.terminalHook(ctx, run)
	}
}

// Compile-time guarantee.
var _ Service = (*service)(nil)

func (s *service) Create(ctx context.Context, in CreateInput) (Run, error) {
	nodeID := strings.TrimSpace(in.NodeID)
	if nodeID == "" {
		return Run{}, ErrInvalidRun{Field: "node_id", Reason: "required"}
	}
	verb := strings.TrimSpace(in.Verb)
	if verb == "" {
		return Run{}, ErrInvalidRun{Field: "verb", Reason: "required"}
	}
	in.OwnerID = strings.TrimSpace(in.OwnerID)
	in.RequestID = strings.TrimSpace(in.RequestID)
	in.RequestFingerprint = strings.TrimSpace(in.RequestFingerprint)
	if in.RequestID != "" && (in.OwnerID == "" || in.RequestFingerprint == "") {
		return Run{}, ErrInvalidRun{Field: "request_id", Reason: "owner and request fingerprint are required for idempotent runs"}
	}
	return s.repo.Create(ctx, Run{
		OwnerID:            in.OwnerID,
		RequestID:          in.RequestID,
		RequestFingerprint: in.RequestFingerprint,
		NodeID:             nodeID,
		Scenario:           strings.TrimSpace(in.Scenario),
		Verb:               verb,
		Args:               trimArgs(in.Args),
		Status:             StatusQueued,
		TimeoutSeconds:     in.TimeoutSeconds,
	})
}

func (s *service) Lookup(ctx context.Context, id string) (Run, error) {
	return s.repo.Get(ctx, id)
}

func (s *service) Get(ctx context.Context, id string) (Run, []RunEvent, error) {
	run, err := s.repo.Get(ctx, id)
	if err != nil {
		return Run{}, nil, err
	}
	events, err := s.repo.ListEvents(ctx, id)
	if err != nil {
		return Run{}, nil, err
	}
	return run, events, nil
}

func (s *service) List(ctx context.Context, filter ListFilter) ([]Run, error) {
	return s.repo.List(ctx, filter)
}

func (s *service) RecordDeliveryAck(ctx context.Context, ack DeliveryAck) error {
	if ack.RunID == "" {
		return s.repo.RecordDeliveryAck(ctx, ack)
	}
	run, err := s.repo.Get(ctx, ack.RunID)
	if err != nil {
		return err
	}
	if run.NodeID != ack.NodeID {
		return fmt.Errorf("delivery acknowledgement node %q does not own run %q", ack.NodeID, ack.RunID)
	}
	if err := s.repo.RecordDeliveryAck(ctx, ack); err != nil {
		return err
	}
	if run.Status.Terminal() || !run.CancelRequestedAt.IsZero() {
		return nil
	}
	// A node can report its first running status before the delivery-ack frame
	// reaches this process. Preserve execution progress and record the receipt
	// timestamp so the watchdog does not redrive already-started work.
	if run.Status != StatusRunning {
		if err := run.TransitionStatus(StatusAcked); err != nil {
			return err
		}
	}
	run.AckedAt = ack.ReceivedAt
	if run.AckedAt.IsZero() {
		run.AckedAt = s.clock.Now().UTC()
	}
	run.LastDeliveryError = ""
	run.DeliveryLeaseExpiresAt = time.Time{}
	run.StatusReason = "delivery acknowledged"
	_, err = s.repo.Update(ctx, run)
	return err
}

func (s *service) MarkDeliveryState(ctx context.Context, runID string, status RunStatus, detail string, at time.Time, leaseExpiresAt ...time.Time) error {
	run, err := s.repo.Get(ctx, runID)
	if err != nil {
		return err
	}
	if at.IsZero() {
		at = s.clock.Now().UTC()
	}
	// For a case this is a reservation BEFORE sending, so a no-op could
	// authorize a second delivery. Ordinary delivery reports arrive after
	// sending and can harmlessly race an exit.
	if status == StatusPushed && run.HasCaseFingerprint() &&
		(run.Status != StatusQueued || run.DeliveryAttempts != 0 || !run.CancelRequestedAt.IsZero()) {
		return ErrInvalidRun{Field: "status", Reason: "case delivery is no longer permitted"}
	}
	if run.Status.Terminal() || (!run.CancelRequestedAt.IsZero() && status != StatusUncertain && status != StatusCancelRequested) {
		return nil
	}
	if err := run.TransitionStatus(status); err != nil {
		return err
	}
	switch status {
	case StatusQueued:
		run.QueuedSince = at
		run.DeliveryLeaseExpiresAt = time.Time{}
	case StatusPushed:
		run.PushedAt = at
		run.DeliveryAttempts++
		if len(leaseExpiresAt) > 0 {
			run.DeliveryLeaseExpiresAt = leaseExpiresAt[0]
		}
	case StatusAcked:
		run.AckedAt = at
		run.DeliveryLeaseExpiresAt = time.Time{}
	case StatusFailedDelivery:
		run.FinishedAt = at
	case StatusCancelRequested:
		run.CancelRequestedAt = at
		run.CancellationConfirmed = false
	case StatusUncertain:
		// Uncertain is deliberately non-terminal: the scheduler retains the
		// slot until a later node event proves whether the process stopped.
	}
	run.LastDeliveryError = detail
	if detail != "" {
		run.StatusReason = detail
	}
	_, err = s.repo.Update(ctx, run)
	if err == nil && status.Terminal() {
		s.coord.signalTerminal(runID)
		s.fireTerminal(ctx, run)
	}
	return err
}

func (s *service) AppendEvent(ctx context.Context, ev RunEvent) (bool, error) {
	accepted, err := s.appendEvent(ctx, ev)
	if errors.Is(err, ErrEventStateChanged) {
		// A concurrent stop may have changed how an exit must be recorded.
		return s.appendEvent(ctx, ev)
	}
	return accepted, err
}

func (s *service) appendEvent(ctx context.Context, ev RunEvent) (bool, error) {
	ev.RunID = strings.TrimSpace(ev.RunID)
	if ev.RunID == "" {
		return false, ErrInvalidRun{Field: "run_id", Reason: "required"}
	}

	run, err := s.repo.Get(ctx, ev.RunID)
	if err != nil {
		var notFound ErrRunNotFound
		if errors.As(err, &notFound) {
			// Unknown run: acknowledge without error so a confused node stops.
			return false, nil
		}
		return false, err
	}
	if run.HasCaseFingerprint() {
		// A successful running response is the reviewed worker's final
		// permission to launch. Never confirm it twice or after a stop.
		if run.Status.Terminal() {
			if ev.Kind == EventExit && !ev.EmittedAt.IsZero() {
				return s.repo.Recorded(ctx, ev)
			}
			return false, nil
		}
		if ev.Sequence == 0 || ev.Sequence >= abortSeqBase {
			return false, ErrInvalidRun{Field: "sequence", Reason: "must be a worker event number"}
		}
		starting := ev.Kind == EventStatus && strings.EqualFold(strings.TrimSpace(ev.Status), "running")
		if starting && (run.Status != StatusAcked || !run.StartedAt.IsZero() || !run.CancelRequestedAt.IsZero()) {
			return false, nil
		}
		if (ev.Kind == EventLog || ev.Kind == EventArtifactRef || ev.Kind == EventExit && ev.ExitCode == 0) && run.StartedAt.IsZero() {
			return false, nil
		}
	}
	if run.Status.Terminal() {
		// Stale completion: the run already reached a terminal status (e.g. an
		// operator abort or a prior EXIT). Ignore the late event but persist it
		// for the audit/log trail, then acknowledge no further effect.
		_ = s.repo.AppendEvent(ctx, ev)
		return false, nil
	}

	if ev.EmittedAt.IsZero() {
		ev.EmittedAt = s.clock.Now().UTC()
	}
	expected := run.Status

	// Drive the lifecycle. The control plane stamps started/finished with its
	// own clock rather than trusting the node's, so ordering is authoritative.
	now := s.clock.Now().UTC()
	changed := false
	switch ev.Kind {
	case EventStatus:
		// A delivery acknowledgement moves the durable run to ACKED before the
		// agent starts the process. The first running status must still advance
		// that run to RUNNING; otherwise the watchdog interprets a legitimate
		// long-running command as a delivery failure after StartDeadline.
		if (run.Status == StatusQueued || run.Status == StatusPushed || run.Status == StatusAcked) && strings.EqualFold(strings.TrimSpace(ev.Status), "running") {
			if err := run.TransitionStatus(StatusRunning); err != nil {
				return false, err
			}
			run.StartedAt = now
			changed = true
		} else if (run.Status == StatusCancelRequested || run.Status == StatusUncertain) && strings.EqualFold(strings.TrimSpace(ev.Status), "running") && run.StartedAt.IsZero() {
			// The node may have started before the cancel reached it. Preserve the
			// cancellation state until an EXIT confirms termination; do not let a
			// late running event make an uncertain operation look healthy.
			run.StartedAt = now
			changed = true
		}
	case EventExit:
		if run.StartedAt.IsZero() {
			run.StartedAt = now
		}
		run.FinishedAt = now
		run.ExitCode = ev.ExitCode
		if !run.CancelRequestedAt.IsZero() || run.Status == StatusCancelRequested || run.Status == StatusUncertain {
			if err := run.TransitionStatus(StatusAborted); err != nil {
				return false, err
			}
			run.CancellationConfirmed = true
			run.StatusReason = "remote termination confirmed"
		} else if ev.ExitCode == 0 {
			if err := run.TransitionStatus(StatusPassed); err != nil {
				return false, err
			}
		} else {
			if err := run.TransitionStatus(StatusFailed); err != nil {
				return false, err
			}
		}
		changed = true
	case EventArtifactRef:
		if ref := strings.TrimSpace(ev.ArtifactRef); ref != "" {
			run.ArtifactRefs = append(run.ArtifactRefs, ref)
			changed = true
		}
	case EventLog, EventUnspecified:
		// No lifecycle effect.
	}

	var next *Run
	if changed {
		next = &run
	}
	accepted, err := s.repo.ApplyEvent(ctx, ev, expected, next)
	if err == nil && !accepted && run.HasCaseFingerprint() && ev.Kind == EventExit {
		// A concurrent copy may have committed while this one was in flight.
		return s.repo.Recorded(ctx, ev)
	}
	if err != nil || !accepted {
		return false, err
	}

	// Fan out to live subscribers first so a follower sees the event, then wake
	// block-once waiters if the run is now terminal.
	s.coord.publish(ev)
	if run.Status.Terminal() {
		s.coord.signalTerminal(run.ID)
		// The run finished on its own; free its queue slot so the next queued
		// job for the node is promoted. No node-cancel push — it already exited.
		s.fireTerminal(ctx, run)
	}
	return true, nil
}

func (s *service) Wait(ctx context.Context, id string, timeout time.Duration) (Run, bool, error) {
	if timeout <= 0 {
		timeout = DefaultWaitTimeout
	}

	// Register the waiter BEFORE the terminal recheck so a terminal transition
	// racing this call cannot be missed (the signal would find a registered
	// waiter; the recheck catches an already-terminal run).
	wait, cancel := s.coord.registerWaiter(id)
	defer cancel()

	run, err := s.repo.Get(ctx, id)
	if err != nil {
		return Run{}, false, err
	}
	if run.Status.Terminal() {
		return run, false, nil
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return Run{}, false, ctx.Err()
	case <-timer.C:
		run, err = s.repo.Get(ctx, id)
		if err != nil {
			return Run{}, false, err
		}
		return run, !run.Status.Terminal(), nil
	case <-wait:
		run, err = s.repo.Get(ctx, id)
		if err != nil {
			return Run{}, false, err
		}
		return run, false, nil
	}
}

func (s *service) Abort(ctx context.Context, id, reason string) (Run, error) {
	run, err := s.repo.Get(ctx, id)
	if err != nil {
		return Run{}, err
	}
	if run.Status.Terminal() {
		return run, nil
	}
	if run.Status == StatusCancelRequested {
		return run, nil
	}
	now := s.clock.Now().UTC()
	label := "cancellation requested"
	if r := strings.TrimSpace(reason); r != "" {
		label = "cancellation requested: " + r
	}
	// A queued run has not crossed the node boundary, so cancellation is
	// immediately confirmed and its scheduler slot may be released. Once a
	// delivery has been pushed, the server must wait for node termination
	// evidence instead of claiming ABORTED optimistically.
	if run.Status == StatusQueued {
		if err := run.TransitionStatus(StatusAborted); err != nil {
			return Run{}, err
		}
		run.FinishedAt = now
		run.CancelRequestedAt = now
		run.CancellationConfirmed = true
		run.StatusReason = label
		run, err = s.repo.Update(ctx, run)
		if err != nil {
			return Run{}, err
		}
		status := "aborted"
		if r := strings.TrimSpace(reason); r != "" {
			status += ": " + r
		}
		ev := RunEvent{RunID: id, Kind: EventStatus, Sequence: s.coord.nextAbortSeq(id), Status: status, EmittedAt: now}
		_ = s.repo.AppendEvent(ctx, ev)
		s.coord.publish(ev)
		s.coord.signalTerminal(id)
		s.fireTerminal(ctx, run)
		return run, nil
	}

	if err := run.TransitionStatus(StatusCancelRequested); err != nil {
		return Run{}, err
	}
	run.CancelRequestedAt = now
	run.CancellationConfirmed = false
	run.StatusReason = label
	run, err = s.repo.Update(ctx, run)
	if err != nil {
		return Run{}, err
	}
	ev := RunEvent{RunID: id, Kind: EventStatus, Sequence: s.coord.nextAbortSeq(id), Status: label, EmittedAt: now}
	_ = s.repo.AppendEvent(ctx, ev)
	s.coord.publish(ev)

	// Tell the node to STOP the run (the AbortJob frame). A zero delivery count
	// or transport error is explicit uncertainty: the remote process may still
	// be running, so the scheduler slot remains occupied.
	delivered := 0
	var cancelErr error
	if s.canceller == nil {
		cancelErr = errors.New("cancellation transport is unavailable")
	} else {
		delivered, cancelErr = s.canceller.CancelJob(ctx, run.NodeID, id, reason)
	}
	if cancelErr != nil || delivered == 0 {
		if err := run.TransitionStatus(StatusUncertain); err != nil {
			return Run{}, err
		}
		run.StatusReason = "cancellation delivery unconfirmed"
		if cancelErr != nil {
			run.StatusReason += ": " + cancelErr.Error()
		}
		run, err = s.repo.Update(ctx, run)
		if err != nil {
			return Run{}, err
		}
		uncertainEvent := RunEvent{RunID: id, Kind: EventStatus, Sequence: s.coord.nextAbortSeq(id), Status: "uncertain: " + run.StatusReason, EmittedAt: now}
		_ = s.repo.AppendEvent(ctx, uncertainEvent)
		s.coord.publish(uncertainEvent)
	}
	return run, nil
}

func (s *service) Subscribe(id string) (<-chan RunEvent, func()) {
	return s.coord.subscribe(id)
}

// trimArgs trims each arg and drops empties.
func trimArgs(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, v := range in {
		if t := strings.TrimSpace(v); t != "" {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ----------------------------------------------------------------------------
// coordinator — the in-memory block-once waiter registry + live event fan-out.
// ----------------------------------------------------------------------------

type coordinator struct {
	mu       sync.Mutex
	waiters  map[string]map[chan struct{}]struct{}
	subs     map[string]map[chan RunEvent]struct{}
	abortSeq map[string]uint64
}

func newCoordinator() *coordinator {
	return &coordinator{
		waiters:  make(map[string]map[chan struct{}]struct{}),
		subs:     make(map[string]map[chan RunEvent]struct{}),
		abortSeq: make(map[string]uint64),
	}
}

// registerWaiter adds a waiter for id and returns its signal channel plus an
// unregister func. The channel is closed (broadcast) when the run goes terminal.
func (c *coordinator) registerWaiter(id string) (<-chan struct{}, func()) {
	ch := make(chan struct{})
	c.mu.Lock()
	set := c.waiters[id]
	if set == nil {
		set = make(map[chan struct{}]struct{})
		c.waiters[id] = set
	}
	set[ch] = struct{}{}
	c.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			c.mu.Lock()
			if s := c.waiters[id]; s != nil {
				delete(s, ch)
				if len(s) == 0 {
					delete(c.waiters, id)
				}
			}
			c.mu.Unlock()
		})
	}
	return ch, cancel
}

// signalTerminal closes every registered waiter channel for id (a broadcast)
// and clears them. A waiter that already cancelled is simply absent.
func (c *coordinator) signalTerminal(id string) {
	c.mu.Lock()
	set := c.waiters[id]
	delete(c.waiters, id)
	c.mu.Unlock()
	for ch := range set {
		close(ch)
	}
}

// subscribe registers a live subscriber for id and returns its channel plus an
// unsubscribe func the caller MUST invoke.
func (c *coordinator) subscribe(id string) (<-chan RunEvent, func()) {
	ch := make(chan RunEvent, subscriberBuffer)
	c.mu.Lock()
	set := c.subs[id]
	if set == nil {
		set = make(map[chan RunEvent]struct{})
		c.subs[id] = set
	}
	set[ch] = struct{}{}
	c.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			c.mu.Lock()
			if s := c.subs[id]; s != nil {
				delete(s, ch)
				if len(s) == 0 {
					delete(c.subs, id)
				}
			}
			c.mu.Unlock()
		})
	}
	return ch, cancel
}

// publish delivers ev to every live subscriber for its run, non-blocking: a
// full subscriber buffer drops the event rather than stalling ingest.
func (c *coordinator) publish(ev RunEvent) {
	c.mu.Lock()
	set := c.subs[ev.RunID]
	chans := make([]chan RunEvent, 0, len(set))
	for ch := range set {
		chans = append(chans, ch)
	}
	c.mu.Unlock()
	for _, ch := range chans {
		select {
		case ch <- ev:
		default:
		}
	}
}

const abortSeqBase = 1 << 62

// nextAbortSeq returns a per-run sequence for a control-plane-synthesised event
// (abort), kept well above any node sequence space by offsetting high. It only
// needs to be unique per run for the (run_id, sequence) primary key.
func (c *coordinator) nextAbortSeq(id string) uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.abortSeq[id] == 0 {
		c.abortSeq[id] = abortSeqBase
	}
	c.abortSeq[id]++
	return c.abortSeq[id]
}
