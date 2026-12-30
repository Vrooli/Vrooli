package queue

import (
	"context"
	"errors"
	"testing"
	"time"

	"vrooli-bridge/internal/queue"
	"vrooli-bridge/internal/runs"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	db "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/scheduletest"

	localdb "vrooli-bridge/internal/database"
)

type orderedPushFunc func(context.Context, queue.Job) (int, error)

type orderedPusher struct {
	calls  []string
	onPush orderedPushFunc
}

func (p *orderedPusher) Push(ctx context.Context, job queue.Job) (int, error) {
	p.calls = append(p.calls, job.RunID)
	return p.onPush(ctx, job)
}

func newOrderedScheduler(t *testing.T, makePush func(runs.Service) orderedPushFunc) (runs.Service, *queue.Scheduler, *orderedPusher, schedule.Clock) {
	t.Helper()
	d := db.NewSQLite(t)
	clk := scheduletest.New(time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC))
	require.NoError(t, apidb.EnsureSchemas(context.Background(), d,
		apidb.SchemaProviderFunc(localdb.SystemSchema),
		apidb.SchemaProviderFunc(runs.Schema),
	))
	var scheduler *queue.Scheduler
	svc := runs.NewService(runs.NewSQLiteRepository(d, clk), clk,
		runs.WithTerminalHook(func(ctx context.Context, run runs.Run) {
			if scheduler != nil {
				scheduler.Complete(ctx, run.NodeID, run.ID)
			}
		}))
	pusher := &orderedPusher{onPush: makePush(svc)}
	var err error
	scheduler, err = queue.NewSchedulerWithStore(pusher, NewAborter(svc), clk, 1, NewDurableStore(svc))
	require.NoError(t, err)
	return svc, scheduler, pusher, clk
}

func createOrderedRun(t *testing.T, svc runs.Service) runs.Run {
	t.Helper()
	run, err := svc.Create(context.Background(), runs.CreateInput{
		NodeID: "n1", Scenario: "vrooli", Verb: "host inventory",
		Args: []string{"--json"}, TimeoutSeconds: 30,
	})
	require.NoError(t, err)
	return run
}

func inventoryJob(runID string) queue.Job {
	return queue.Job{
		RunID: runID, NodeID: "n1", Scenario: "vrooli", Verb: "host inventory",
		Args: []string{"--json"}, TimeoutSeconds: 30,
	}
}

// Regression: a fast node can acknowledge and report RUNNING while Push is
// still returning. The delivery attempt must already be durably PUSHED before
// the frame leaves, so the reply cannot race a post-send status write.
func TestDeliveryIsDurableBeforeFastAgentReply(t *testing.T) {
	svc, scheduler, pusher, _ := newOrderedScheduler(t, func(svc runs.Service) orderedPushFunc {
		return func(ctx context.Context, job queue.Job) (int, error) {
			run, err := svc.Lookup(ctx, job.RunID)
			require.NoError(t, err)
			require.Equal(t, runs.StatusPushed, run.Status, "delivery must be durable before the agent sees the frame")
			require.Equal(t, 1, run.DeliveryAttempts)
			require.NoError(t, svc.RecordDeliveryAck(ctx, runs.DeliveryAck{
				NodeID: job.NodeID, RunID: job.RunID, FrameID: "frame-" + job.RunID,
			}))
			accepted, err := svc.AppendEvent(ctx, runs.RunEvent{
				RunID: job.RunID, Kind: runs.EventStatus, Sequence: 1, Status: "running",
			})
			require.NoError(t, err)
			require.True(t, accepted)
			return 1, nil
		}
	})
	ctx := context.Background()
	run := createOrderedRun(t, svc)
	outcome, delivered, err := scheduler.Submit(ctx, inventoryJob(run.ID))
	require.NoError(t, err)
	require.Equal(t, queue.OutcomePushed, outcome)
	require.Equal(t, 1, delivered)
	require.Len(t, pusher.calls, 1)

	running, err := svc.Lookup(ctx, run.ID)
	require.NoError(t, err)
	require.Equal(t, runs.StatusRunning, running.Status)
	require.False(t, running.StartedAt.IsZero())
	require.False(t, running.AckedAt.IsZero())
	require.Equal(t, 1, running.DeliveryAttempts)

	accepted, err := svc.AppendEvent(ctx, runs.RunEvent{
		RunID: run.ID, Kind: runs.EventExit, Sequence: 2, ExitCode: 0,
	})
	require.NoError(t, err)
	require.True(t, accepted)
	final, err := svc.Lookup(ctx, run.ID)
	require.NoError(t, err)
	require.Equal(t, runs.StatusPassed, final.Status)
	require.Equal(t, int32(0), final.ExitCode)
	require.False(t, final.FinishedAt.IsZero())
	require.Equal(t, 1, final.DeliveryAttempts)
	require.Len(t, pusher.calls, 1, "the job is not repeated")
	require.Empty(t, scheduler.Snapshot("n1"))
}

// Regression: a promoted queued job follows the same ordering invariant.
func TestPromotedDeliveryIsDurableBeforeFastAgentReply(t *testing.T) {
	secondID := ""
	svc, scheduler, pusher, _ := newOrderedScheduler(t, func(svc runs.Service) orderedPushFunc {
		return func(ctx context.Context, job queue.Job) (int, error) {
			run, err := svc.Lookup(ctx, job.RunID)
			require.NoError(t, err)
			require.Equal(t, runs.StatusPushed, run.Status)
			if job.RunID == secondID {
				require.NoError(t, svc.RecordDeliveryAck(ctx, runs.DeliveryAck{
					NodeID: job.NodeID, RunID: job.RunID, FrameID: "frame-" + job.RunID,
				}))
				accepted, err := svc.AppendEvent(ctx, runs.RunEvent{
					RunID: job.RunID, Kind: runs.EventStatus, Sequence: 1, Status: "running",
				})
				require.NoError(t, err)
				require.True(t, accepted)
			}
			return 1, nil
		}
	})
	ctx := context.Background()
	first := createOrderedRun(t, svc)
	second := createOrderedRun(t, svc)
	secondID = second.ID
	_, delivered, err := scheduler.Submit(ctx, inventoryJob(first.ID))
	require.NoError(t, err)
	require.Equal(t, 1, delivered)
	outcome, delivered, err := scheduler.Submit(ctx, inventoryJob(second.ID))
	require.NoError(t, err)
	require.Equal(t, queue.OutcomeQueued, outcome)
	require.Equal(t, 1, delivered)

	scheduler.Complete(ctx, "n1", first.ID)
	require.Equal(t, []string{first.ID, second.ID}, pusher.calls)
	running, err := svc.Lookup(ctx, second.ID)
	require.NoError(t, err)
	require.Equal(t, runs.StatusRunning, running.Status)
	require.Equal(t, 1, running.DeliveryAttempts)

	accepted, err := svc.AppendEvent(ctx, runs.RunEvent{
		RunID: second.ID, Kind: runs.EventExit, Sequence: 2, ExitCode: 0,
	})
	require.NoError(t, err)
	require.True(t, accepted)
	final, err := svc.Lookup(ctx, second.ID)
	require.NoError(t, err)
	require.Equal(t, runs.StatusPassed, final.Status)
	require.Equal(t, 1, final.DeliveryAttempts)
	require.Empty(t, scheduler.Snapshot("n1"))
}

// Regression: once the delivery attempt is durably reserved, a pre-send miss
// becomes a terminal delivery failure rather than an uncertain execution the
// dispatch caller could later retry or abort ambiguously.
func TestReservedDeliveryMissIsTerminalAndNotRepeated(t *testing.T) {
	svc, scheduler, pusher, _ := newOrderedScheduler(t, func(svc runs.Service) orderedPushFunc {
		return func(ctx context.Context, job queue.Job) (int, error) {
			run, err := svc.Lookup(ctx, job.RunID)
			require.NoError(t, err)
			require.Equal(t, runs.StatusPushed, run.Status)
			require.Equal(t, 1, run.DeliveryAttempts)
			return 0, nil
		}
	})
	ctx := context.Background()
	run := createOrderedRun(t, svc)
	_, delivered, err := scheduler.Submit(ctx, inventoryJob(run.ID))
	require.NoError(t, err)
	require.Equal(t, 0, delivered)
	failed, err := svc.Lookup(ctx, run.ID)
	require.NoError(t, err)
	require.Equal(t, runs.StatusFailedDelivery, failed.Status)
	require.Equal(t, 1, failed.DeliveryAttempts)
	require.Contains(t, failed.LastDeliveryError, "before send")

	// Dispatch's standard failure path aborts the run; terminal failure stays.
	aborted, err := svc.Abort(ctx, run.ID, "job delivery failed")
	require.NoError(t, err)
	require.Equal(t, runs.StatusFailedDelivery, aborted.Status)
	require.Len(t, pusher.calls, 1)
	require.Empty(t, scheduler.Snapshot("n1"))
}

type orderedPresence struct{ dispatchable bool }

func (p orderedPresence) Dispatchable(string) bool { return p.dispatchable }

// Regression: ordinary restored work redriven at boot follows the same
// durable-before-Push ordering and is not repeated after a fast reply.
func TestRestoredDeliveryIsDurableBeforeFastAgentReply(t *testing.T) {
	observedAttempts := 0
	svc, _, pusher, clk := newOrderedScheduler(t, func(svc runs.Service) orderedPushFunc {
		return func(ctx context.Context, job queue.Job) (int, error) {
			run, err := svc.Lookup(ctx, job.RunID)
			require.NoError(t, err)
			require.Equal(t, runs.StatusPushed, run.Status)
			observedAttempts = run.DeliveryAttempts
			require.NoError(t, svc.RecordDeliveryAck(ctx, runs.DeliveryAck{
				NodeID: job.NodeID, RunID: job.RunID, FrameID: "frame-" + job.RunID,
			}))
			accepted, err := svc.AppendEvent(ctx, runs.RunEvent{
				RunID: job.RunID, Kind: runs.EventStatus, Sequence: 1, Status: "running",
			})
			require.NoError(t, err)
			require.True(t, accepted)
			return 1, nil
		}
	})
	ctx := context.Background()
	run := createOrderedRun(t, svc)
	require.NoError(t, svc.MarkDeliveryState(ctx, run.ID, runs.StatusPushed, "", time.Time{}))

	outcomes, err := queue.Reconcile(ctx, NewDurableStore(svc), orderedPresence{dispatchable: true}, pusher, clk)
	require.NoError(t, err)
	require.Equal(t, []queue.Reconciliation{{RunID: run.ID, NodeID: "n1", Reason: "delivery_redriven"}}, outcomes)
	require.Equal(t, 2, observedAttempts, "the redrive reservation is durable before the frame leaves")
	require.Len(t, pusher.calls, 1)

	running, err := svc.Lookup(ctx, run.ID)
	require.NoError(t, err)
	require.Equal(t, runs.StatusRunning, running.Status)
	require.False(t, running.AckedAt.IsZero())
	require.Equal(t, 2, running.DeliveryAttempts)

	accepted, err := svc.AppendEvent(ctx, runs.RunEvent{
		RunID: run.ID, Kind: runs.EventExit, Sequence: 2, ExitCode: 0,
	})
	require.NoError(t, err)
	require.True(t, accepted)
	final, err := svc.Lookup(ctx, run.ID)
	require.NoError(t, err)
	require.Equal(t, runs.StatusPassed, final.Status)
	require.Equal(t, 2, final.DeliveryAttempts)
	require.Len(t, pusher.calls, 1, "restored work is not redriven twice")
}

// Regression: a promoted pre-send miss is terminal rather than uncertain, and
// an ambiguous result is fenced as uncertain without claiming failed before send.
func TestPromoteDeliveryFailureClassification(t *testing.T) {
	for _, test := range []struct {
		name       string
		delivered  int
		err        error
		wantStatus runs.RunStatus
	}{
		{name: "definitive pre-send miss", delivered: 0, wantStatus: runs.StatusFailedDelivery},
		{name: "ambiguous delivery", delivered: 1, err: errors.New("ambiguous transport result"), wantStatus: runs.StatusUncertain},
	} {
		t.Run(test.name, func(t *testing.T) {
			secondID := ""
			svc, scheduler, pusher, _ := newOrderedScheduler(t, func(svc runs.Service) orderedPushFunc {
				return func(ctx context.Context, job queue.Job) (int, error) {
					run, err := svc.Lookup(ctx, job.RunID)
					require.NoError(t, err)
					require.Equal(t, runs.StatusPushed, run.Status)
					if job.RunID == secondID {
						return test.delivered, test.err
					}
					return 1, nil
				}
			})
			ctx := context.Background()
			first := createOrderedRun(t, svc)
			second := createOrderedRun(t, svc)
			secondID = second.ID
			_, _, err := scheduler.Submit(ctx, inventoryJob(first.ID))
			require.NoError(t, err)
			outcome, _, err := scheduler.Submit(ctx, inventoryJob(second.ID))
			require.NoError(t, err)
			require.Equal(t, queue.OutcomeQueued, outcome)

			scheduler.Complete(ctx, "n1", first.ID)
			require.Equal(t, []string{first.ID, second.ID}, pusher.calls)
			got, err := svc.Lookup(ctx, second.ID)
			require.NoError(t, err)
			require.Equal(t, test.wantStatus, got.Status)
			require.Equal(t, 1, got.DeliveryAttempts)
			if test.wantStatus == runs.StatusUncertain {
				snap := scheduler.Snapshot("n1")
				require.Len(t, snap, 1, "an uncertain delivery keeps its slot until terminal evidence")
				require.Equal(t, second.ID, snap[0].Entries[0].Job.RunID)
			} else {
				require.Empty(t, scheduler.Snapshot("n1"))
			}
		})
	}
}

// Regression: at concurrency one, an uncertain first push keeps its running
// slot so a queued job is not delivered until terminal evidence proves the
// first operation ended. Covers immediate and promoted delivery paths.
func TestUncertainDeliveryRetainsSlotUntilTerminalEvidence(t *testing.T) {
	for _, mode := range []string{"immediate", "promoted"} {
		t.Run(mode, func(t *testing.T) {
			ambiguous := map[string]bool{}
			svc, scheduler, pusher, _ := newOrderedScheduler(t, func(svc runs.Service) orderedPushFunc {
				return func(ctx context.Context, job queue.Job) (int, error) {
					run, err := svc.Lookup(ctx, job.RunID)
					require.NoError(t, err)
					require.Equal(t, runs.StatusPushed, run.Status)
					if ambiguous[job.RunID] {
						return 1, errors.New("ambiguous transport result")
					}
					return 1, nil
				}
			})
			ctx := context.Background()
			first := createOrderedRun(t, svc)
			second := createOrderedRun(t, svc)
			third := createOrderedRun(t, svc)

			var uncertainID string
			if mode == "immediate" {
				uncertainID = first.ID
				ambiguous[first.ID] = true
				_, delivered, err := scheduler.Submit(ctx, inventoryJob(first.ID))
				require.Error(t, err)
				require.Equal(t, 1, delivered)
				_, err = svc.Abort(ctx, first.ID, "job delivery failed")
				require.NoError(t, err)
				for _, run := range []runs.Run{second, third} {
					outcome, delivered, err := scheduler.Submit(ctx, inventoryJob(run.ID))
					require.NoError(t, err)
					require.Equal(t, queue.OutcomeQueued, outcome)
					require.Equal(t, 1, delivered)
				}
				require.Equal(t, []string{first.ID}, pusher.calls)
				snap := scheduler.Snapshot("n1")
				require.Len(t, snap, 1)
				require.Equal(t, 1, snap[0].Running)
				require.Equal(t, 2, snap[0].Queued)

				accepted, err := svc.AppendEvent(ctx, runs.RunEvent{
					RunID: first.ID, Kind: runs.EventExit, Sequence: 1, Status: "aborted",
				})
				require.NoError(t, err)
				require.True(t, accepted)
				require.Equal(t, []string{first.ID, second.ID}, pusher.calls,
					"only the next queued job is promoted after terminal evidence")
				accepted, err = svc.AppendEvent(ctx, runs.RunEvent{
					RunID: second.ID, Kind: runs.EventExit, Sequence: 1, ExitCode: 0,
				})
				require.NoError(t, err)
				require.True(t, accepted)
				require.Equal(t, []string{first.ID, second.ID, third.ID}, pusher.calls)
				return
			}

			uncertainID = second.ID
			_, delivered, err := scheduler.Submit(ctx, inventoryJob(first.ID))
			require.NoError(t, err)
			require.Equal(t, 1, delivered)
			outcome, delivered, err := scheduler.Submit(ctx, inventoryJob(second.ID))
			require.NoError(t, err)
			require.Equal(t, queue.OutcomeQueued, outcome)
			require.Equal(t, 1, delivered)
			ambiguous[second.ID] = true
			accepted, err := svc.AppendEvent(ctx, runs.RunEvent{
				RunID: first.ID, Kind: runs.EventExit, Sequence: 1, ExitCode: 0,
			})
			require.NoError(t, err)
			require.True(t, accepted)
			require.Equal(t, []string{first.ID, second.ID}, pusher.calls,
				"promotion delivers the next job once")
			uncertain, err := svc.Lookup(ctx, uncertainID)
			require.NoError(t, err)
			require.Equal(t, runs.StatusUncertain, uncertain.Status)

			outcome, delivered, err = scheduler.Submit(ctx, inventoryJob(third.ID))
			require.NoError(t, err)
			require.Equal(t, queue.OutcomeQueued, outcome)
			require.Equal(t, 1, delivered)
			require.Equal(t, []string{first.ID, second.ID}, pusher.calls,
				"the uncertain promoted delivery still owns the only slot")
			snap := scheduler.Snapshot("n1")
			require.Len(t, snap, 1)
			require.Equal(t, 1, snap[0].Running)
			require.Equal(t, 1, snap[0].Queued)

			accepted, err = svc.AppendEvent(ctx, runs.RunEvent{
				RunID: uncertainID, Kind: runs.EventExit, Sequence: 1, Status: "aborted",
			})
			require.NoError(t, err)
			require.True(t, accepted)
			require.Equal(t, []string{first.ID, second.ID, third.ID}, pusher.calls)
		})
	}
}
