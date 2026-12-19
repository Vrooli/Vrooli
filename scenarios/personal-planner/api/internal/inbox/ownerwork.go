package inbox

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"personal-planner/internal/portfolioread"
	"personal-planner/internal/sourceintake"
)

// triageOwnerWork decides on Content Desk owner work. Putting it on a day or
// saying how long it takes is the owner's acceptance: Planner takes the work
// in as a Content Desk request (its delivery), records the estimate, and for
// a day also holds time the source accepts. Someday and drop are decisions
// on the owner work itself.
func (s *Service) triageOwnerWork(ctx context.Context, ownerKey string, in TriageInput, now time.Time, rec *record) error {
	snap, err := s.read(ctx)
	if err != nil {
		return err
	}
	pending := snap.pendingOwnerWork()
	index := slices.IndexFunc(pending, func(w portfolioread.ContentDeskWork) bool { return w.SourceItemID == in.Ref.ID })
	if index < 0 {
		return ErrNotFound
	}
	owner := pending[index]
	if !slices.Contains(ownerWorkItem(owner, snap).Allowed, in.Action) {
		return ErrNotAllowed
	}
	switch in.Action {
	case ActionSomeday, ActionDrop:
		return s.decideOnly(ctx, rec, in.Action)
	}
	minutes := owner.EffortMinutes
	if in.Action == ActionEstimate {
		if in.EstimateMinutes == nil {
			return ErrInvalid{"estimate_minutes", "say how long this takes"}
		}
		minutes = in.EstimateMinutes
	}
	entry, err := s.sources.DeliverContentDesk(ctx, sourceintake.ContentDeskIntentFor(owner), derivedKey("inbox-deliver", in.IdempotencyKey))
	if err != nil {
		return err
	}
	if _, err := s.sources.SetPlannerEstimate(ctx, entry.ID, sourceintake.PlannerEstimate{
		Minutes: *minutes, CommandKey: derivedKey("inbox-estimate", in.IdempotencyKey),
	}); err != nil {
		return err
	}
	rec.WorkItemID = entry.WorkItemID
	rec.Inverse.Estimate = &estimateRestore{IntentID: entry.ID, Previous: entry.Intent.PlannerEstimateMinutes}
	if in.Action == ActionEstimate {
		return s.work.InTx(ctx, func(tx *sql.Tx) error { return s.save(ctx, tx, rec) })
	}
	return s.reserveSource(ctx, ownerKey, entry.ID, in, now, rec)
}

// estimateRestore is the Planner estimate an undo puts back.
type estimateRestore struct {
	IntentID string `json:"intentId"`
	Previous *int   `json:"previous,omitempty"`
}

// decideOnly records Someday or drop on an item Planner does not own.
func (s *Service) decideOnly(ctx context.Context, rec *record, action Action) error {
	decision := string(ActionSomeday)
	if action == ActionDrop {
		decision = decisionDropped
	}
	return s.work.InTx(ctx, func(tx *sql.Tx) error {
		if err := s.decide(ctx, tx, rec, decision, ""); err != nil {
			return err
		}
		return s.save(ctx, tx, rec)
	})
}
