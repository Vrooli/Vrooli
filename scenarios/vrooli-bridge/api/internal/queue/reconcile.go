package queue

import (
	"context"

	"github.com/vrooli/api-core/schedule"
)

// ReconcilePresence is the minimal boot-time eligibility projection.
type ReconcilePresence interface {
	Dispatchable(nodeID string) bool
}

type Reconciliation struct {
	RunID    string
	NodeID   string
	Reason   string
	Terminal bool
}

// Reconcile restores durable delivery state before traffic is accepted. Only a
// pre-start, unacknowledged delivery is safe to redrive: queued work must pass
// through Scheduler.Promote so the per-node bound and FIFO order remain in
// force, while acknowledged or already-started work may have an external
// effect and must not be blindly replayed.
func Reconcile(ctx context.Context, store DurableStore, presence ReconcilePresence, pusher Pusher, clk schedule.Clock, cancellationSenders ...CancellationSender) ([]Reconciliation, error) {
	entries, err := store.Load(ctx)
	if err != nil {
		return nil, err
	}
	var outcomes []Reconciliation
	for _, entry := range entries {
		now := clk.Now().UTC()
		if !entry.CancelRequestedAt.IsZero() && !entry.CancellationConfirmed {
			if len(cancellationSenders) == 0 || !presence.Dispatchable(entry.Job.NodeID) {
				outcomes = append(outcomes, Reconciliation{RunID: entry.Job.RunID, NodeID: entry.Job.NodeID, Reason: "cancellation_preserved"})
				continue
			}
			reason := entry.CancelReason
			if reason == "" {
				reason = "reconcile cancellation"
			}
			delivered, sendErr := cancellationSenders[0].CancelJob(ctx, entry.Job.NodeID, entry.Job.RunID, reason)
			if sendErr != nil || delivered == 0 {
				if err := store.MarkUncertain(ctx, entry.Job.RunID, "cancellation delivery unconfirmed", now); err != nil {
					return nil, err
				}
				outcomes = append(outcomes, Reconciliation{RunID: entry.Job.RunID, NodeID: entry.Job.NodeID, Reason: "cancellation_unconfirmed"})
				continue
			}
			outcomes = append(outcomes, Reconciliation{RunID: entry.Job.RunID, NodeID: entry.Job.NodeID, Reason: "cancellation_redriven"})
			continue
		}
		if !entry.Job.CaseDeadline.IsZero() {
			// A reviewed job was either never sent or already spent its one
			// delivery attempt. Restore the latter for watchdog/cancellation.
			if entry.State == StateQueued {
				if err := store.MarkFailedDelivery(ctx, entry.Job.RunID, "case_interrupted_before_push", now); err != nil {
					return nil, err
				}
			}
			outcomes = append(outcomes, Reconciliation{RunID: entry.Job.RunID, NodeID: entry.Job.NodeID, Reason: "case_not_replayed", Terminal: entry.State == StateQueued})
			continue
		}
		if entry.State == StateQueued {
			// Only a timestamped, bound decision may wait through a
			// controller restart. Wake still requires fresh admission.
			bound := !entry.EnqueuedAt.IsZero() && entry.Job.RequestFingerprint != "" && !entry.Job.immediateOnly()
			expired := entry.Job.expired(entry.EnqueuedAt, now, 0)
			if expired || !bound && !presence.Dispatchable(entry.Job.NodeID) {
				reason := "node_channel_lost"
				if expired {
					reason = "deadline_exceeded"
				}
				if err := store.MarkFailedDelivery(ctx, entry.Job.RunID, reason, now); err != nil {
					return nil, err
				}
				outcomes = append(outcomes, Reconciliation{RunID: entry.Job.RunID, NodeID: entry.Job.NodeID, Reason: reason, Terminal: true})
				continue
			}
			outcomes = append(outcomes, Reconciliation{RunID: entry.Job.RunID, NodeID: entry.Job.NodeID, Reason: "queued_restored"})
			continue
		}
		if entry.Uncertain {
			outcomes = append(outcomes, Reconciliation{RunID: entry.Job.RunID, NodeID: entry.Job.NodeID, Reason: "uncertain_execution_preserved"})
			continue
		}
		if entry.Acked || !entry.StartedAt.IsZero() {
			reason := "execution_state_preserved"
			if entry.Acked {
				reason = "acknowledged_delivery_preserved"
			}
			outcomes = append(outcomes, Reconciliation{RunID: entry.Job.RunID, NodeID: entry.Job.NodeID, Reason: reason})
			continue
		}
		if presence.Dispatchable(entry.Job.NodeID) {
			// Reserve the redelivery durably before handing the frame to the
			// channel; a fast acknowledgement must not overtake the write.
			if err := store.MarkPushed(ctx, entry.Job.RunID, now, now.Add(DefaultDeliveryLease)); err != nil {
				return nil, err
			}
			delivered, pushErr := pusher.Push(ctx, entry.Job)
			if pushErr == nil && delivered > 0 {
				outcomes = append(outcomes, Reconciliation{RunID: entry.Job.RunID, NodeID: entry.Job.NodeID, Reason: "delivery_redriven"})
				continue
			}
			if !preSendMiss(delivered, pushErr) {
				// A frame may have reached a node that started work. Preserve
				// fencing as uncertain and never redrive it.
				if err := store.MarkUncertain(ctx, entry.Job.RunID, "delivery outcome unconfirmed", now); err != nil {
					return nil, err
				}
				outcomes = append(outcomes, Reconciliation{RunID: entry.Job.RunID, NodeID: entry.Job.NodeID, Reason: "delivery_unconfirmed"})
				continue
			}
		}
		reason := "node_channel_lost"
		if err := store.MarkFailedDelivery(ctx, entry.Job.RunID, reason, now); err != nil {
			return nil, err
		}
		outcomes = append(outcomes, Reconciliation{RunID: entry.Job.RunID, NodeID: entry.Job.NodeID, Reason: reason, Terminal: true})
	}
	return outcomes, nil
}
