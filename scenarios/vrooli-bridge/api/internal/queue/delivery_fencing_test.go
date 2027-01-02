package queue_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"vrooli-bridge/internal/queue"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/scheduletest"
)

type pushResult struct {
	delivered int
	err       error
}

type outcomePusher struct {
	mu       sync.Mutex
	results  map[string]pushResult
	fallback pushResult
	calls    []string
}

func (p *outcomePusher) Push(_ context.Context, job queue.Job) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, job.RunID)
	if result, ok := p.results[job.RunID]; ok {
		return result.delivered, result.err
	}
	return p.fallback.delivered, p.fallback.err
}

type reasonAborter struct {
	ids     []string
	reasons []string
}

func (a *reasonAborter) Abort(_ context.Context, runID, reason string) error {
	a.ids = append(a.ids, runID)
	a.reasons = append(a.reasons, reason)
	return nil
}

func TestSubmitAmbiguousPushIsNotMarkedFailedBeforeSend(t *testing.T) {
	for name, result := range map[string]pushResult{
		"delivered with error":      {delivered: 1, err: errors.New("ambiguous transport result")},
		"zero with transport error": {delivered: 0, err: errors.New("transport failed")},
	} {
		t.Run(name, func(t *testing.T) {
			store := &fakeDurableStore{}
			pusher := &outcomePusher{results: map[string]pushResult{"r1": result}}
			clk := scheduletest.New(time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC))
			s, err := queue.NewSchedulerWithStore(pusher, &fakeAborter{}, clk, 1, store)
			require.NoError(t, err)

			_, delivered, err := s.Submit(context.Background(), job("r1", "n1"))
			require.Error(t, err)
			require.Equal(t, result.delivered, delivered)
			require.Equal(t, []string{"r1"}, store.pushed, "the attempt is reserved before Push")
			require.Empty(t, store.failed, "an ambiguous result must not be recorded as failed before send")
			snap := s.Snapshot("n1")
			require.Len(t, snap, 1, "an executing node may still hold the only slot")
			require.Equal(t, 1, snap[0].Running)
		})
	}
}

func TestPromotePreSendMissMarksFailedOnceBeforeAbort(t *testing.T) {
	store := &fakeDurableStore{}
	pusher := &fakePusher{failNodes: map[string]bool{}}
	aborter := &reasonAborter{}
	clk := scheduletest.New(time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC))
	s, err := queue.NewSchedulerWithStore(pusher, aborter, clk, 1, store)
	require.NoError(t, err)
	ctx := context.Background()
	require.NoError(t, submit(s, ctx, "r1", "n1"))
	require.NoError(t, submit(s, ctx, "r2", "n1"))
	pusher.failNodes["n1"] = true

	s.Complete(ctx, "n1", "r1")
	require.Equal(t, []string{"r2"}, store.failed, "failure is persisted exactly once")
	require.Equal(t, []string{"r2"}, aborter.ids)
	require.Equal(t, []string{"node unreachable when promoting from queue"}, aborter.reasons)
	require.Empty(t, s.Snapshot("n1"))
}

func TestPromoteAmbiguousPushIsFencedWithoutFailedBeforeSend(t *testing.T) {
	for name, result := range map[string]pushResult{
		"delivered with error":      {delivered: 1, err: errors.New("ambiguous transport result")},
		"zero with transport error": {delivered: 0, err: errors.New("transport failed")},
	} {
		t.Run(name, func(t *testing.T) {
			store := &fakeDurableStore{}
			pusher := &outcomePusher{
				results:  map[string]pushResult{"r2": result},
				fallback: pushResult{delivered: 1},
			}
			aborter := &reasonAborter{}
			clk := scheduletest.New(time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC))
			s, err := queue.NewSchedulerWithStore(pusher, aborter, clk, 1, store)
			require.NoError(t, err)
			ctx := context.Background()
			require.NoError(t, submit(s, ctx, "r1", "n1"))
			require.NoError(t, submit(s, ctx, "r2", "n1"))

			s.Complete(ctx, "n1", "r1")
			require.Equal(t, []string{"r1", "r2"}, pusher.calls)
			require.Empty(t, store.failed, "ambiguous delivery must not be marked failed before send")
			require.Equal(t, []string{"r2"}, aborter.ids, "abort fences the run instead of redelivering")
			require.Equal(t, []string{"delivery outcome unconfirmed"}, aborter.reasons)
			snap := s.Snapshot("n1")
			require.Len(t, snap, 1, "the ambiguous delivery keeps its running slot")
			require.Equal(t, "r2", snap[0].Entries[0].Job.RunID)
		})
	}
}

func TestReconcileAmbiguousDeliveryIsUncertainAndNeverRedriven(t *testing.T) {
	clk := scheduletest.New(time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC))
	original := job("restored", "n1")
	store := &fakeDurableStore{entries: []queue.DurableEntry{{Job: original, State: queue.StateRunning}}}
	pusher := &outcomePusher{results: map[string]pushResult{
		"restored": {delivered: 1, err: errors.New("ambiguous transport result")},
	}}
	outcomes, err := queue.Reconcile(context.Background(), store, fakeReconcilePresence{dispatchable: true}, pusher, clk)
	require.NoError(t, err)
	require.Equal(t, []string{"restored"}, pusher.calls)
	require.Equal(t, []string{"restored"}, store.pushed)
	require.Equal(t, []string{"restored"}, store.uncertain, "ambiguous outcome is fenced as uncertain")
	require.Empty(t, store.failed, "ambiguous outcome is not failed before send")
	require.Equal(t, []queue.Reconciliation{{RunID: "restored", NodeID: "n1", Reason: "delivery_unconfirmed"}}, outcomes)

	// A later reconciliation sees the fenced state and does not redrive it.
	store.entries = []queue.DurableEntry{{Job: original, State: queue.StateRunning, Uncertain: true}}
	outcomes, err = queue.Reconcile(context.Background(), store, fakeReconcilePresence{dispatchable: true}, pusher, clk)
	require.NoError(t, err)
	require.Equal(t, []string{"restored"}, pusher.calls, "uncertain work is never redriven")
	require.Equal(t, []queue.Reconciliation{{RunID: "restored", NodeID: "n1", Reason: "uncertain_execution_preserved"}}, outcomes)
}

func TestReconcilePreSendMissUsesSingleTerminalFallthrough(t *testing.T) {
	clk := scheduletest.New(time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC))
	store := &fakeDurableStore{entries: []queue.DurableEntry{{Job: job("missed", "n1"), State: queue.StateRunning}}}
	pusher := &outcomePusher{results: map[string]pushResult{"missed": {delivered: 0}}}
	outcomes, err := queue.Reconcile(context.Background(), store, fakeReconcilePresence{dispatchable: true}, pusher, clk)
	require.NoError(t, err)
	require.Equal(t, []string{"missed"}, store.pushed)
	require.Equal(t, []string{"missed"}, store.failed)
	require.Empty(t, store.uncertain)
	require.Equal(t, []queue.Reconciliation{{RunID: "missed", NodeID: "n1", Reason: "node_channel_lost", Terminal: true}}, outcomes)
}

type reentrantStore struct {
	*fakeDurableStore
	scheduler *queue.Scheduler
	snapshots int
}

func (s *reentrantStore) MarkQueued(ctx context.Context, runID string, at time.Time, detail ...string) error {
	if s.scheduler != nil {
		_ = s.scheduler.Snapshot("n1")
		s.snapshots++
	}
	return s.fakeDurableStore.MarkQueued(ctx, runID, at, detail...)
}

func TestStoreCallbackDoesNotRunUnderSchedulerMutex(t *testing.T) {
	clk := scheduletest.New(time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC))
	store := &reentrantStore{fakeDurableStore: &fakeDurableStore{}}
	pusher := &fakePusher{failNodes: map[string]bool{}, available: map[string]bool{"n1": false}}
	s, err := queue.NewSchedulerWithStore(pusher, &fakeAborter{}, clk, 1, store)
	require.NoError(t, err)
	store.scheduler = s

	done := make(chan error, 1)
	go func() {
		_, _, err := s.Submit(context.Background(), job("reentrant", "n1"))
		done <- err
	}()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("store callback re-entered the scheduler while its mutex was held")
	}
	require.Equal(t, 1, store.snapshots)
	require.Equal(t, []string{"reentrant"}, store.queued)
}

func TestWatchdogUncertainDeliveryIsNotRequeued(t *testing.T) {
	aborter := &fakeAborter{}
	now := time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC)
	w, store, scheduler, _ := watchdog(t, queue.DurableEntry{
		Job: job("uncertain", "n1"), State: queue.StateRunning,
		Uncertain: true, LeaseExpiresAt: now.Add(-time.Second), DeliveryAttempts: 1,
	}, aborter)

	require.NoError(t, w.Sweep(context.Background()))
	require.Empty(t, store.queued)
	require.Empty(t, store.failed)
	require.Empty(t, aborter.abortedRuns())
	require.Len(t, scheduler.Snapshot("n1"), 1)
}

func TestWatchdogUncertainCaseDeadlineRequestsCancellationOnce(t *testing.T) {
	aborter := &fakeAborter{}
	now := time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC)
	entry := queue.DurableEntry{
		Job:            queue.Job{RunID: "case-uncertain", NodeID: "n1", CaseDeadline: now.Add(-time.Second)},
		State:          queue.StateRunning,
		Uncertain:      true,
		LeaseExpiresAt: now.Add(-time.Second),
	}
	w, store, _, _ := watchdog(t, entry, aborter)

	require.NoError(t, w.Sweep(context.Background()))
	require.Equal(t, []string{"case-uncertain"}, aborter.abortedRuns(),
		"an uncertain case-bound delivery still requests cancellation")
	require.Empty(t, store.queued, "cancellation must not requeue the effect")

	store.entries[0].CancelRequestedAt = now
	require.NoError(t, w.Sweep(context.Background()))
	require.Equal(t, []string{"case-uncertain"}, aborter.abortedRuns(),
		"the cancellation request is not repeated")
}
