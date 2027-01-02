package queue_test

import (
	"context"
	"testing"
	"time"

	"vrooli-bridge/internal/queue"

	"github.com/vrooli/api-core/scheduletest"

	"github.com/stretchr/testify/require"
)

func watchdog(t *testing.T, entry queue.DurableEntry, aborter *fakeAborter) (*queue.Watchdog, *fakeDurableStore, *queue.Scheduler, time.Time) {
	t.Helper()
	now := time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC)
	clk := scheduletest.New(now)
	store := &fakeDurableStore{entries: []queue.DurableEntry{entry}}
	scheduler, err := queue.NewSchedulerWithStore(&fakePusher{failNodes: map[string]bool{}, available: map[string]bool{"n1": false}}, aborter, clk, 1, store)
	require.NoError(t, err)
	w := queue.NewWatchdog(store, scheduler, aborter, clk, queue.WatchdogConfig{
		DeliveryLease: time.Second, Interval: time.Second, MaxAttempts: 3,
		StartDeadline: 10 * time.Second, DeadlineGrace: time.Second, CancellationGrace: time.Second,
	}, nil)
	return w, store, scheduler, now
}

func TestWatchdog_ExpiredLeaseRedeliversBeforeTerminalFailure(t *testing.T) {
	aborter := &fakeAborter{}
	w, store, scheduler, now := watchdog(t, queue.DurableEntry{
		Job: job("lease-1", "n1"), State: queue.StateRunning,
		LeaseExpiresAt: time.Unix(1, 0), DeliveryAttempts: 1,
	}, aborter)
	store.entries[0].LeaseExpiresAt = now.Add(-time.Second)

	require.NoError(t, w.Sweep(context.Background()))
	require.Equal(t, []string{"lease-1"}, store.queued)
	require.Empty(t, store.failed)
	require.Empty(t, aborter.abortedRuns())
	require.Len(t, scheduler.Snapshot("n1"), 1)
	require.Equal(t, 1, scheduler.Snapshot("n1")[0].Queued)
}

func TestWatchdog_MaxDeliveryAttemptsTerminalizesLostNode(t *testing.T) {
	aborter := &fakeAborter{}
	w, store, scheduler, _ := watchdog(t, queue.DurableEntry{
		Job: job("lease-max", "n1"), State: queue.StateRunning,
		LeaseExpiresAt: time.Unix(1, 0), DeliveryAttempts: 3,
	}, aborter)
	require.NoError(t, w.Sweep(context.Background()))
	require.Equal(t, []string{"lease-max"}, store.failed)
	require.Empty(t, scheduler.Snapshot("n1"))
}

func TestWatchdog_ExpiredLeaseDoesNotRedeliverStartedWork(t *testing.T) {
	aborter := &fakeAborter{}
	w, store, scheduler, now := watchdog(t, queue.DurableEntry{
		Job: job("started-unacked", "n1"), State: queue.StateRunning,
		StartedAt: time.Unix(1, 0), LeaseExpiresAt: time.Unix(1, 0), DeliveryAttempts: 1,
	}, aborter)
	store.entries[0].LeaseExpiresAt = now.Add(-time.Second)

	require.NoError(t, w.Sweep(context.Background()))
	require.Empty(t, store.queued, "started work must not be delivered a second time")
	require.Empty(t, store.failed)
	require.Empty(t, aborter.abortedRuns())
	require.Len(t, scheduler.Snapshot("n1"), 1)
	require.Equal(t, 0, scheduler.Snapshot("n1")[0].Queued)
}

func TestWatchdog_AckWithoutStartTerminalizesNoStart(t *testing.T) {
	aborter := &fakeAborter{}
	w, store, scheduler, _ := watchdog(t, queue.DurableEntry{
		Job: job("no-start", "n1"), State: queue.StateRunning,
		Acked: true, AckedAt: time.Unix(1, 0), DeliveryAttempts: 1,
	}, aborter)
	require.NoError(t, w.Sweep(context.Background()))
	require.Equal(t, []string{"no-start"}, store.failed)
	require.Empty(t, scheduler.Snapshot("n1"))
}

func TestWatchdog_ExecutionDeadlineRequestsCancellationAndRetainsSlot(t *testing.T) {
	aborter := &fakeAborter{}
	w, store, scheduler, _ := watchdog(t, queue.DurableEntry{
		Job: queue.Job{RunID: "deadline", NodeID: "n1", TimeoutSeconds: 10}, State: queue.StateRunning,
		StartedAt: time.Unix(1, 0), Acked: true, AckedAt: time.Unix(1, 0),
	}, aborter)
	require.NoError(t, w.Sweep(context.Background()))
	require.Equal(t, []string{"deadline"}, aborter.abortedRuns())
	require.Empty(t, store.failed)
	require.Len(t, scheduler.Snapshot("n1"), 1, "the slot remains occupied until node EXIT evidence")
}

func TestWatchdog_QueuedDeadlineTerminalizesStrandedWork(t *testing.T) {
	aborter := &fakeAborter{}
	now := time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC)
	w, store, scheduler, _ := watchdog(t, queue.DurableEntry{
		Job:        queue.Job{RunID: "queued-deadline", NodeID: "n1", TimeoutSeconds: 10},
		State:      queue.StateQueued,
		EnqueuedAt: now.Add(-12 * time.Second),
	}, aborter)

	require.NoError(t, w.Sweep(context.Background()))
	require.Equal(t, []string{"queued-deadline"}, store.failed)
	require.Empty(t, scheduler.Snapshot("n1"))
	require.Empty(t, aborter.abortedRuns(), "deadline cleanup does not require a second abort")
}

func TestWatchdog_UnconfirmedCancellationRetainsSchedulerSlot(t *testing.T) {
	aborter := &fakeAborter{}
	now := time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC)
	w, store, scheduler, _ := watchdog(t, queue.DurableEntry{
		Job: queue.Job{RunID: "cancel-uncertain", NodeID: "n1"}, State: queue.StateRunning,
		CancelRequestedAt: now.Add(-2 * time.Second),
	}, aborter)

	require.NoError(t, w.Sweep(context.Background()))
	require.Equal(t, []string{"cancel-uncertain"}, store.uncertain)
	require.Empty(t, store.failed)
	require.Empty(t, aborter.abortedRuns())
	require.Len(t, scheduler.Snapshot("n1"), 1, "uncertain cancellation still owns the execution slot")
}

func TestCaseUnconfirmedDeliveryNeverReplays(t *testing.T) {
	now := time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC)
	pending := job("unanswered", "n1")
	pending.CaseDeadline = now.Add(time.Hour)
	for _, entry := range []queue.DurableEntry{
		{Job: pending, State: queue.StateRunning, LeaseExpiresAt: now.Add(-time.Second), DeliveryAttempts: 1},
		{Job: pending, State: queue.StateRunning, Acked: true, AckedAt: now.Add(-time.Minute)},
		{Job: queue.Job{RunID: pending.RunID, NodeID: pending.NodeID, CaseDeadline: now}, State: queue.StateRunning, StartedAt: now.Add(-time.Second)},
	} {
		aborter := &fakeAborter{}
		w, store, scheduler, _ := watchdog(t, entry, aborter)
		pusher := &fakePusher{}
		_, err := queue.Reconcile(t.Context(), store, fakeReconcilePresence{dispatchable: true}, pusher, scheduletest.New(now))
		require.NoError(t, err)
		require.Empty(t, pusher.pushedRunIDs())
		require.NoError(t, w.Sweep(t.Context()))
		require.Empty(t, store.queued)
		require.Empty(t, store.failed)
		require.Equal(t, []string{pending.RunID}, aborter.abortedRuns())
		require.Equal(t, 1, scheduler.Snapshot("n1")[0].Running)
	}
}

func TestCaseOnlyUsesAnImmediateSlot(t *testing.T) {
	now := time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC)
	candidate := job("case", "n1")
	candidate.CaseDeadline = now.Add(time.Minute)
	candidate.TimeoutSeconds = 20
	pusher := &fakePusher{available: map[string]bool{"n1": false}}
	store := &fakeDurableStore{}
	s, err := queue.NewSchedulerWithStore(pusher, &fakeAborter{}, scheduletest.New(now), 1, store)
	require.NoError(t, err)
	submit := func(j queue.Job) int {
		_, n, err := s.Submit(t.Context(), j)
		require.NoError(t, err)
		return n
	}
	require.Zero(t, submit(candidate), "offline")
	pusher.available["n1"] = true
	late := candidate
	late.CaseDeadline = now.Add(time.Second)
	require.Zero(t, submit(late), "insufficient time")
	require.Equal(t, 1, submit(job("ordinary", "n1")))
	require.Zero(t, submit(candidate), "busy")
	require.Empty(t, store.queued)
	s.Complete(t.Context(), "n1", "ordinary")
	require.Equal(t, 1, submit(candidate))
	require.Equal(t, []string{"ordinary", "case"}, pusher.pushedRunIDs())
	require.Equal(t, []string{"ordinary", "case"}, store.pushed)
	require.Error(t, s.Requeue(t.Context(), candidate))
	require.Empty(t, store.queued)
	require.Equal(t, 1, s.Snapshot("n1")[0].Running)

	store.entries = []queue.DurableEntry{{Job: candidate, State: queue.StateQueued}}
	restored, err := queue.NewSchedulerWithStore(pusher, &fakeAborter{}, scheduletest.New(now), 1, store)
	require.NoError(t, err)
	restored.Promote(t.Context(), "n1")
	require.Empty(t, restored.Snapshot("n1"))
	_, err = queue.Reconcile(t.Context(), store, fakeReconcilePresence{dispatchable: true}, pusher, scheduletest.New(now))
	require.NoError(t, err)
	require.Equal(t, []string{"case"}, store.failed)
	require.Equal(t, []string{"ordinary", "case"}, pusher.pushedRunIDs())
}
