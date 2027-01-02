package plannerlink

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// retainDays keeps past blocks visible for a while after their day.
const retainDays = 14

// Syncer reconciles the saved plan's blocks with Personal Planner.
type Syncer struct {
	Store  Store
	Client Client
}

// Sync records what the plan needs, delivers new or changed requests,
// withdraws blocks the plan dropped, and pulls the planner's changes. A
// planner outage stops the pass after the first refused call; everything
// undelivered is retried next pass and reminded about by the app meanwhile.
func (s Syncer) Sync(ctx context.Context, workspaceID string, desired []Desired, today string, now time.Time) error {
	connection, err := s.Store.Connection(ctx, workspaceID)
	if err != nil {
		return err
	}
	cutoff, err := time.Parse(time.DateOnly, today)
	if err != nil {
		return fmt.Errorf("today %q: %w", today, err)
	}
	if err := s.Store.Prune(ctx, workspaceID, cutoff.AddDate(0, 0, -retainDays).Format(time.DateOnly)); err != nil {
		return err
	}
	existing, err := s.Store.Blocks(ctx, workspaceID, cutoff.AddDate(0, 0, -retainDays).Format(time.DateOnly), "9999-12-31")
	if err != nil {
		return err
	}
	wanted := make(map[string]bool, len(desired))
	for _, item := range desired {
		wanted[item.ExternalID] = true
		if err := s.Store.SaveWanted(ctx, workspaceID, item, now); err != nil {
			return err
		}
	}
	for _, block := range existing {
		// A block whose meal day has passed is retired: the plan no longer
		// needs that time, and leaving it wanted keeps the planner's work
		// open, so it re-places the skipped or missed block every time its
		// time passes and floods the calendar. Mark it unwanted once (deliver
		// then withdraws it, retrying a pending withdrawal across midnight);
		// the block stays recorded as history and is never rescheduled again.
		if block.Wanted && !wanted[block.ExternalID] {
			if err := s.Store.MarkUnwanted(ctx, workspaceID, block.ExternalID, now); err != nil {
				return err
			}
		}
	}

	connection.LastAttemptAt = now
	outage := s.deliver(ctx, workspaceID, desired, existing, wanted, now)
	var refused error
	if errors.Is(outage, ErrRefused) && !errors.Is(outage, ErrPlannerUnavailable) {
		refused, outage = outage, nil
	}
	if outage == nil {
		outage = s.pull(ctx, workspaceID, &connection, now)
	}
	if outage != nil {
		connection.LastError = boundError(outage)
		blocks, err := s.Store.Blocks(ctx, workspaceID, today, "9999-12-31")
		if err != nil {
			return err
		}
		for _, block := range blocks {
			if block.Wanted && block.DeliveredRevision != block.SourceRevision {
				if err := s.Store.MarkUnreachable(ctx, workspaceID, block.ExternalID, now); err != nil {
					return err
				}
			}
		}
	} else {
		connection.LastError = ""
		if refused != nil {
			connection.LastError = boundError(refused)
		}
		connection.LastSyncedAt = now
	}
	if err := s.Store.SaveConnection(ctx, workspaceID, connection); err != nil {
		return err
	}
	if outage != nil && !errors.Is(outage, ErrPlannerUnavailable) {
		return outage
	}
	return nil
}

// deliver returns the first planner outage, else every refusal joined, or nil.
func (s Syncer) deliver(ctx context.Context, workspaceID string, desired []Desired, existing []Block, wanted map[string]bool, now time.Time) error {
	var refused error
	delivered := make(map[string]Block, len(existing))
	for _, block := range existing {
		delivered[block.ExternalID] = block
	}
	for _, item := range desired {
		previous, known := delivered[item.ExternalID]
		if known && previous.Wanted && previous.DeliveredRevision == item.SourceRevision && previous.State != StatePlannerUnreachable && previous.State != StateWithdrawn {
			continue
		}
		view, err := s.Client.Upsert(ctx, item.Request)
		if errors.Is(err, ErrRefused) {
			// Delivered and answered: the planner will not take this one, so
			// the app keeps its reminder and does not resend the same facts.
			view = View{State: StateRefused}
			refused = errors.Join(refused, err)
		} else if err != nil {
			return err
		}
		view.ExternalID = item.ExternalID
		if err := s.Store.SaveView(ctx, workspaceID, view, item.SourceRevision, now); err != nil {
			return err
		}
	}
	for _, block := range existing {
		if wanted[block.ExternalID] || block.State == StateWithdrawn {
			continue
		}
		// An upsert may have reached Planner even if its reply was lost.
		// Only an acknowledged withdrawal or confirmed absence closes it.
		view, err := s.Client.Withdraw(ctx, block.ExternalID)
		if err != nil {
			return err
		}
		view.ExternalID, view.State = block.ExternalID, StateWithdrawn
		if err := s.Store.SaveView(ctx, workspaceID, view, block.DeliveredRevision, now); err != nil {
			return err
		}
	}
	return refused
}

// pull applies the planner's own changes (the owner moved a block, the
// placer re-flowed it, it was marked done).
func (s Syncer) pull(ctx context.Context, workspaceID string, connection *Connection, now time.Time) error {
	views, err := s.Client.List(ctx, connection.ListRevision)
	if err != nil {
		return err
	}
	for _, view := range views {
		if err := s.Store.SaveView(ctx, workspaceID, view, "", now); err != nil {
			return err
		}
		connection.ListRevision = max(connection.ListRevision, view.Revision)
	}
	return nil
}

func boundError(err error) string {
	text := strings.Join(strings.Fields(err.Error()), " ")
	if len(text) > 300 {
		text = text[:300] + "…"
	}
	return text
}
