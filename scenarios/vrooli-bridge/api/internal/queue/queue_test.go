package queue_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"vrooli-bridge/internal/queue"

	"github.com/vrooli/api-core/scheduletest"

	"github.com/stretchr/testify/require"
)

// fakePusher records the jobs it successfully pushed, in order. Nodes in
// failNodes report non-delivery (0) so the scheduler treats them as unreachable.
type fakePusher struct {
	mu        sync.Mutex
	pushed    []queue.Job
	failNodes map[string]bool
	available map[string]bool
	err       error
}

func (f *fakePusher) IsAvailable(nodeID string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.available == nil {
		return true
	}
	return f.available[nodeID]
}

func (f *fakePusher) Push(_ context.Context, job queue.Job) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return 0, f.err
	}
	if f.failNodes[job.NodeID] {
		return 0, nil
	}
	f.pushed = append(f.pushed, job)
	return 1, nil
}

func (f *fakePusher) pushedRunIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.pushed))
	for _, j := range f.pushed {
		out = append(out, j.RunID)
	}
	return out
}

// fakeAborter records the runs it was asked to abort.
type fakeAborter struct {
	mu      sync.Mutex
	aborted []string
}

type fakeCancellationSender struct {
	delivered int
	err       error
	calls     []string
}

func (f *fakeCancellationSender) CancelJob(_ context.Context, _ string, runID, _ string) (int, error) {
	f.calls = append(f.calls, runID)
	return f.delivered, f.err
}

type fakeDurableStore struct {
	entries                           []queue.DurableEntry
	queued, pushed, failed, uncertain []string
}

func (f *fakeDurableStore) Load(context.Context) ([]queue.DurableEntry, error) {
	return append([]queue.DurableEntry(nil), f.entries...), nil
}

func (f *fakeDurableStore) MarkQueued(_ context.Context, runID string, _ time.Time, _ ...string) error {
	f.queued = append(f.queued, runID)
	return nil
}

func (f *fakeDurableStore) MarkPushed(_ context.Context, runID string, _, _ time.Time) error {
	f.pushed = append(f.pushed, runID)
	return nil
}

func (f *fakeDurableStore) MarkFailedDelivery(_ context.Context, runID, _ string, _ time.Time) error {
	f.failed = append(f.failed, runID)
	return nil
}

func (f *fakeDurableStore) MarkUncertain(_ context.Context, runID, _ string, _ time.Time) error {
	f.uncertain = append(f.uncertain, runID)
	return nil
}

func (f *fakeAborter) Abort(_ context.Context, runID, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.aborted = append(f.aborted, runID)
	return nil
}

func (f *fakeAborter) abortedRuns() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.aborted...)
}

func newScheduler(t *testing.T, limit int) (*queue.Scheduler, *fakePusher, *fakeAborter) {
	t.Helper()
	pusher := &fakePusher{failNodes: map[string]bool{}}
	aborter := &fakeAborter{}
	clk := scheduletest.New(time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC))
	return queue.NewScheduler(pusher, aborter, clk, limit), pusher, aborter
}

func job(runID, nodeID string) queue.Job {
	return queue.Job{RunID: runID, NodeID: nodeID, Scenario: "web-search", Verb: "scenario test", Args: []string{"web-search"}}
}

// [REQ:BRG-P1-004] A second job for a busy node QUEUES rather than running
// concurrently beyond the node's bound (default 1); only the first is pushed.
func TestSubmit_SecondJobForBusyNodeQueues(t *testing.T) {
	s, pusher, _ := newScheduler(t, 1)
	ctx := context.Background()

	out, delivered, err := s.Submit(ctx, job("r1", "n1"))
	require.NoError(t, err)
	require.Equal(t, queue.OutcomePushed, out)
	require.Equal(t, 1, delivered)

	out, delivered, err = s.Submit(ctx, job("r2", "n1"))
	require.NoError(t, err)
	require.Equal(t, queue.OutcomeQueued, out, "the busy node's second job queues")
	require.Equal(t, 1, delivered, "queued is accepted (delivered=1) so dispatch keeps the run")

	require.Equal(t, []string{"r1"}, pusher.pushedRunIDs(), "only the first job is pushed")

	snap := s.Snapshot("n1")
	require.Len(t, snap, 1)
	require.Equal(t, 1, snap[0].Running)
	require.Equal(t, 1, snap[0].Queued)
}

// [REQ:BRG-P1-004] When the running job completes, the next queued job is
// promoted and pushed — fair FIFO order across a sequence.
func TestComplete_PromotesNextInFIFOOrder(t *testing.T) {
	s, pusher, _ := newScheduler(t, 1)
	ctx := context.Background()

	require.NoError(t, submit(s, ctx, "r1", "n1"))
	require.NoError(t, submit(s, ctx, "r2", "n1"))
	require.NoError(t, submit(s, ctx, "r3", "n1"))
	require.Equal(t, []string{"r1"}, pusher.pushedRunIDs())

	s.Complete(ctx, "n1", "r1")
	require.Equal(t, []string{"r1", "r2"}, pusher.pushedRunIDs(), "r2 promoted after r1")

	s.Complete(ctx, "n1", "r2")
	require.Equal(t, []string{"r1", "r2", "r3"}, pusher.pushedRunIDs(), "r3 promoted after r2")

	s.Complete(ctx, "n1", "r3")
	require.Empty(t, s.Snapshot("n1"), "queue drains empty")
}

// [REQ:BRG-P1-004] A larger concurrency bound runs up to N jobs at once; the
// (N+1)th queues.
func TestSubmit_ConcurrencyBoundGreaterThanOne(t *testing.T) {
	s, pusher, _ := newScheduler(t, 2)
	ctx := context.Background()

	require.NoError(t, submit(s, ctx, "r1", "n1"))
	require.NoError(t, submit(s, ctx, "r2", "n1"))
	require.NoError(t, submit(s, ctx, "r3", "n1"))

	require.Equal(t, []string{"r1", "r2"}, pusher.pushedRunIDs(), "two run at the bound")
	snap := s.Snapshot("n1")
	require.Equal(t, 2, snap[0].Running)
	require.Equal(t, 1, snap[0].Queued)
}

// [REQ:BRG-P1-004] Different nodes run concurrently — the bound is PER node.
func TestSubmit_DifferentNodesRunConcurrently(t *testing.T) {
	s, pusher, _ := newScheduler(t, 1)
	ctx := context.Background()

	require.NoError(t, submit(s, ctx, "r1", "n1"))
	require.NoError(t, submit(s, ctx, "r2", "n2"))

	require.ElementsMatch(t, []string{"r1", "r2"}, pusher.pushedRunIDs(), "both nodes' jobs run")
}

// [REQ:BRG-P1-004] A job whose immediate push does not land reports delivered=0
// (so dispatch aborts the run) and frees the slot it optimistically took.
func TestSubmit_ImmediatePushFailureReportsZeroAndFreesSlot(t *testing.T) {
	s, pusher, _ := newScheduler(t, 1)
	pusher.failNodes["n1"] = true
	ctx := context.Background()

	_, delivered, err := s.Submit(ctx, job("r1", "n1"))
	require.NoError(t, err)
	require.Equal(t, 0, delivered, "non-delivery surfaces as 0 so the caller aborts the run")
	require.Empty(t, s.Snapshot("n1"), "the optimistically-taken slot is freed")
}

func TestSubmit_OfflineQueuesAndReconnectPromotes(t *testing.T) {
	clk := scheduletest.New(time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC))
	pusher := &fakePusher{failNodes: map[string]bool{}, available: map[string]bool{"n1": false}}
	s := queue.NewScheduler(pusher, &fakeAborter{}, clk, 1)

	out, delivered, err := s.Submit(context.Background(), job("offline-1", "n1"))
	require.NoError(t, err)
	require.Equal(t, queue.OutcomeQueued, out)
	require.Equal(t, 1, delivered)
	require.Empty(t, pusher.pushedRunIDs())

	pusher.mu.Lock()
	pusher.available["n1"] = true
	pusher.mu.Unlock()
	s.Promote(context.Background(), "n1")
	require.Equal(t, []string{"offline-1"}, pusher.pushedRunIDs())
}

func TestNewSchedulerWithStoreRestoresQueueProjection(t *testing.T) {
	clk := scheduletest.New(time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC))
	store := &fakeDurableStore{entries: []queue.DurableEntry{
		{Job: job("r1", "n1"), State: queue.StateRunning, StartedAt: clk.Now()},
		{Job: job("r2", "n1"), State: queue.StateQueued, EnqueuedAt: clk.Now()},
	}}
	s, err := queue.NewSchedulerWithStore(&fakePusher{failNodes: map[string]bool{}}, &fakeAborter{}, clk, 1, store)
	require.NoError(t, err)
	snap := s.Snapshot("n1")
	require.Len(t, snap, 1)
	require.Equal(t, 1, snap[0].Running)
	require.Equal(t, 1, snap[0].Queued)
}

func TestReconcile_TerminalizesUnownedRunAndReportsOutcome(t *testing.T) {
	clk := scheduletest.New(time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC))
	store := &fakeDurableStore{entries: []queue.DurableEntry{{Job: job("r1", "n1"), State: queue.StateQueued}}}
	presence := fakeReconcilePresence{dispatchable: false}
	outcomes, err := queue.Reconcile(context.Background(), store, presence, &fakePusher{failNodes: map[string]bool{}}, clk)
	require.NoError(t, err)
	require.Equal(t, []string{"r1"}, store.failed)
	require.Equal(t, []queue.Reconciliation{{RunID: "r1", NodeID: "n1", Reason: "node_channel_lost", Terminal: true}}, outcomes)
}

func TestReconcile_LeavesQueuedWorkForScheduler(t *testing.T) {
	clk := scheduletest.New(time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC))
	store := &fakeDurableStore{entries: []queue.DurableEntry{{Job: job("queued-1", "n1"), State: queue.StateQueued}}}
	pusher := &fakePusher{failNodes: map[string]bool{}}
	outcomes, err := queue.Reconcile(context.Background(), store, fakeReconcilePresence{dispatchable: true}, pusher, clk)
	require.NoError(t, err)
	require.Empty(t, pusher.pushedRunIDs(), "queued work must be promoted through the scheduler")
	require.Empty(t, store.pushed)
	require.Equal(t, []queue.Reconciliation{{RunID: "queued-1", NodeID: "n1", Reason: "queued_restored"}}, outcomes)
}

func TestReconcile_DoesNotReplayAcknowledgedOrStartedWork(t *testing.T) {
	clk := scheduletest.New(time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC))
	startedAt := clk.Now().Add(-time.Second)
	store := &fakeDurableStore{entries: []queue.DurableEntry{
		{Job: job("acked-1", "n1"), State: queue.StateRunning, Acked: true, AckedAt: startedAt},
		{Job: job("started-1", "n1"), State: queue.StateRunning, StartedAt: startedAt},
	}}
	pusher := &fakePusher{failNodes: map[string]bool{}}
	outcomes, err := queue.Reconcile(context.Background(), store, fakeReconcilePresence{dispatchable: true}, pusher, clk)
	require.NoError(t, err)
	require.Empty(t, pusher.pushedRunIDs(), "work with possible external effects must not be replayed")
	require.Empty(t, store.pushed)
	require.Equal(t, []queue.Reconciliation{
		{RunID: "acked-1", NodeID: "n1", Reason: "acknowledged_delivery_preserved"},
		{RunID: "started-1", NodeID: "n1", Reason: "execution_state_preserved"},
	}, outcomes)
}

func TestReconcile_RedrivenDeliveryGetsWatchdogLease(t *testing.T) {
	clk := scheduletest.New(time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC))
	store := &fakeDurableStore{entries: []queue.DurableEntry{{Job: job("redrive-1", "n1"), State: queue.StateRunning}}}
	pusher := &fakePusher{failNodes: map[string]bool{}}
	outcomes, err := queue.Reconcile(context.Background(), store, fakeReconcilePresence{dispatchable: true}, pusher, clk)
	require.NoError(t, err)
	require.Equal(t, []string{"redrive-1"}, pusher.pushedRunIDs())
	require.Equal(t, []string{"redrive-1"}, store.pushed)
	require.Equal(t, []queue.Reconciliation{{RunID: "redrive-1", NodeID: "n1", Reason: "delivery_redriven"}}, outcomes)
}

func TestReconcile_RedrivesCancellationWithoutReplayingJob(t *testing.T) {
	clk := scheduletest.New(time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC))
	store := &fakeDurableStore{entries: []queue.DurableEntry{{
		Job: job("cancel-1", "n1"), State: queue.StateRunning,
		CancelRequestedAt: clk.Now().Add(-time.Second), CancelReason: "operator abort",
	}}}
	pusher := &fakePusher{failNodes: map[string]bool{}}
	sender := &fakeCancellationSender{delivered: 1}
	outcomes, err := queue.Reconcile(context.Background(), store, fakeReconcilePresence{dispatchable: true}, pusher, clk, sender)
	require.NoError(t, err)
	require.Empty(t, pusher.pushedRunIDs(), "reconciliation must never replay the original job")
	require.Equal(t, []string{"cancel-1"}, sender.calls)
	require.Equal(t, []queue.Reconciliation{{RunID: "cancel-1", NodeID: "n1", Reason: "cancellation_redriven"}}, outcomes)
}

func TestReconcile_UnconfirmedCancellationBecomesUncertain(t *testing.T) {
	clk := scheduletest.New(time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC))
	store := &fakeDurableStore{entries: []queue.DurableEntry{{
		Job: job("cancel-uncertain", "n1"), State: queue.StateRunning,
		CancelRequestedAt: clk.Now().Add(-time.Second),
	}}}
	sender := &fakeCancellationSender{}
	outcomes, err := queue.Reconcile(context.Background(), store, fakeReconcilePresence{dispatchable: true}, &fakePusher{failNodes: map[string]bool{}}, clk, sender)
	require.NoError(t, err)
	require.Equal(t, []string{"cancel-uncertain"}, store.uncertain)
	require.Equal(t, []queue.Reconciliation{{RunID: "cancel-uncertain", NodeID: "n1", Reason: "cancellation_unconfirmed"}}, outcomes)
}

func TestReconcileAndSchedulerRestoreQueuedWorkWithoutExceedingBound(t *testing.T) {
	clk := scheduletest.New(time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC))
	store := &fakeDurableStore{entries: []queue.DurableEntry{
		{Job: job("running-1", "n1"), State: queue.StateRunning},
		{Job: job("queued-1", "n1"), State: queue.StateQueued, EnqueuedAt: clk.Now()},
	}}
	pusher := &fakePusher{failNodes: map[string]bool{}}

	_, err := queue.Reconcile(context.Background(), store, fakeReconcilePresence{dispatchable: true}, pusher, clk)
	require.NoError(t, err)
	require.Equal(t, []string{"running-1"}, pusher.pushedRunIDs(), "boot reconciliation redrives only the safe delivery attempt")

	scheduler, err := queue.NewSchedulerWithStore(pusher, &fakeAborter{}, clk, 1, store)
	require.NoError(t, err)
	scheduler.Promote(context.Background(), "n1")
	require.Equal(t, []string{"running-1"}, pusher.pushedRunIDs(), "the restored running entry still owns the slot")
	scheduler.Complete(context.Background(), "n1", "running-1")
	require.Equal(t, []string{"running-1", "queued-1"}, pusher.pushedRunIDs())
	require.Equal(t, 1, scheduler.Snapshot("n1")[0].Running)
	require.Equal(t, 0, scheduler.Snapshot("n1")[0].Queued)
}

type fakeReconcilePresence struct{ dispatchable bool }

func (f fakeReconcilePresence) Dispatchable(string) bool { return f.dispatchable }

func submit(s *queue.Scheduler, ctx context.Context, runID, nodeID string) error {
	_, _, err := s.Submit(ctx, job(runID, nodeID))
	return err
}

// findEntry returns the scheduler entry for (nodeID, runID) from the live
// snapshot, failing the test if absent.
func findEntry(t *testing.T, s *queue.Scheduler, nodeID, runID string) queue.Entry {
	t.Helper()
	for _, nq := range s.Snapshot(nodeID) {
		for _, e := range nq.Entries {
			if e.Job.RunID == runID {
				return e
			}
		}
	}
	t.Fatalf("entry %q not found on node %q", runID, nodeID)
	return queue.Entry{}
}

func TestBoundQueueWaitsThroughRestartAndExpiresBeforePromotion(t *testing.T) {
	now := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	clock := scheduletest.New(now)
	pusher := &fakePusher{available: map[string]bool{"n1": false}}
	waiting := job("bound", "n1")
	waiting.RequestFingerprint = "bound-at-admission"
	waiting.TimeoutSeconds = 9 * 24 * 60 * 60
	store := &fakeDurableStore{entries: []queue.DurableEntry{{Job: waiting, State: queue.StateQueued, EnqueuedAt: now}}}
	outcomes, err := queue.Reconcile(t.Context(), store, fakeReconcilePresence{}, pusher, clock)
	require.NoError(t, err)
	require.Equal(t, "queued_restored", outcomes[0].Reason)
	s, err := queue.NewSchedulerWithStore(pusher, &fakeAborter{}, clock, 1, store)
	require.NoError(t, err)
	s.Promote(t.Context(), "n1")
	require.Empty(t, store.failed)
	clock.Advance(queue.MaxQueueAge)
	pusher.available["n1"] = true
	s.Promote(t.Context(), "n1")
	require.Empty(t, pusher.pushed)
	require.Equal(t, []string{"bound"}, store.failed)
	require.Empty(t, s.Snapshot("n1"))
}

func TestTransientAuthorityCannotWaitForLaterDelivery(t *testing.T) {
	s, pusher, _ := newScheduler(t, 1)
	pusher.available = map[string]bool{"n1": false}
	leased, injected := job("lease", "n1"), job("grant", "n1")
	leased.DeviceID = "device"
	injected.CredentialInjections = []queue.CredentialInjection{{LogicalID: "private", EnvName: "TEST"}}
	for _, candidate := range []queue.Job{leased, injected} {
		_, n, err := s.Submit(t.Context(), candidate)
		require.NoError(t, err)
		require.Zero(t, n)
		require.Error(t, s.Requeue(t.Context(), candidate))
	}
	require.Empty(t, s.Snapshot("n1"))
}

func TestRevokeNodeCancelsPendingAndRetainsUnconfirmedSlot(t *testing.T) {
	s, pusher, aborter := newScheduler(t, 1)
	for _, j := range []queue.Job{job("run", "n1"), job("queued", "n1"), job("elsewhere", "n2")} {
		_, _, err := s.Submit(t.Context(), j)
		require.NoError(t, err)
	}
	require.NoError(t, s.RevokeNode(t.Context(), "n1"))
	require.ElementsMatch(t, []string{"run", "queued"}, aborter.abortedRuns())
	require.Equal(t, 1, s.Snapshot("n1")[0].Running)
	require.Zero(t, s.Snapshot("n1")[0].Queued)
	s.Complete(t.Context(), "n1", "run")
	require.Empty(t, s.Snapshot("n1"))
	require.Equal(t, []string{"run", "elsewhere"}, pusher.pushedRunIDs())
}
