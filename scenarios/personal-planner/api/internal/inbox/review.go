package inbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"personal-planner/internal/calendar"
	"personal-planner/internal/sourceintake"
	"personal-planner/internal/work"
)

const decisionKept = "kept"

// reviewReason says why booked source time needs a look, or "" when the
// booking still matches its request.
func reviewReason(entry sourceintake.Entry) string {
	if entry.State != "needs_review" || entry.Reservation == nil {
		return ""
	}
	switch {
	case entry.Intent.Removed:
		return ReviewWithdrawn
	case entry.AppliedSequence != entry.Intent.Source.Sequence:
		return ReviewChanged
	default:
		return ReviewExpired
	}
}

// reviewBasis names the version of the request a keep decision answers, so a
// later change asks again.
func reviewBasis(entry sourceintake.Entry) string {
	return fmt.Sprintf("%d:%s:%s", entry.Intent.Source.Sequence, entry.Intent.Source.SourceRevision, reviewReason(entry))
}

// reviewItem is booked time, today or later, whose source request changed,
// was withdrawn or expired after the owner booked it.
func (s *Service) reviewItem(ctx context.Context, entry sourceintake.Entry, today string) (Item, bool, error) {
	reason := reviewReason(entry)
	if reason == "" || entry.Reservation.Date < today {
		return Item{}, false, nil
	}
	held := entry.Reservation
	out := sourceFields(KindReservationReview, entry)
	if out.Title == "" {
		// A withdrawal carries no title; the booked work keeps the one the
		// owner accepted.
		err := s.db.QueryRowContext(ctx, `SELECT title FROM work_items WHERE id=?`, entry.WorkItemID).Scan(&out.Title)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return Item{}, false, err
		}
		if out.Title == "" {
			out.Title = out.Line
		}
	}
	start, minutes := held.Start, held.Duration
	out.Date, out.StartMinutes, out.EstimateMinutes = held.Date, &start, &minutes
	out.Review = &ReservationReview{Reason: reason, LocalDate: held.Date, StartMinutes: held.Start, Minutes: held.Duration,
		AllocationRevision: entry.AllocationRevision}
	out.Allowed = []Action{ActionKeep, ActionRelease}
	return out, true, nil
}

func (s *Service) triageReview(ctx context.Context, in TriageInput, now time.Time, rec *record) error {
	entries, err := s.sources.ListAll(ctx)
	if err != nil {
		return err
	}
	index := slices.IndexFunc(entries, func(e sourceintake.Entry) bool { return e.ID == in.Ref.ID })
	if index < 0 {
		return ErrNotFound
	}
	entry := entries[index]
	item, ok, err := s.reviewItem(ctx, entry, now.Format(time.DateOnly))
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	if !slices.Contains(item.Allowed, in.Action) {
		return ErrNotAllowed
	}
	rec.Inverse.Basis = reviewBasis(entry)
	if in.Action == ActionKeep {
		return s.work.InTx(ctx, func(tx *sql.Tx) error {
			if err := s.decide(ctx, tx, rec, decisionKept, ""); err != nil {
				return err
			}
			return s.save(ctx, tx, rec)
		})
	}
	released, err := s.sources.Release(ctx, entry.ID, sourceintake.Release{
		CommandKey: derivedKey("inbox", in.IdempotencyKey), AllocationRevision: entry.AllocationRevision,
	})
	if err != nil {
		return err
	}
	rec.WorkItemID = released.WorkItemID
	if item.Review.Reason == ReviewChanged {
		rec.Inverse.Rebook = &rebook{IntentID: entry.ID, Placement: sourceintake.Placement{Date: item.Review.LocalDate, Start: item.Review.StartMinutes}}
	} else {
		// A withdrawn or expired request cannot be held again: no undo.
		rec.Final = true
	}
	return s.work.InTx(ctx, func(tx *sql.Tx) error { return s.save(ctx, tx, rec) })
}

// rebook is released source time an undo holds again.
type rebook struct {
	IntentID  string                 `json:"intentId"`
	Placement sourceintake.Placement `json:"placement"`
}

// undoRebook holds the released time again under the request's current
// version. It is refused once the time is taken or the source no longer
// accepts it there.
func (s *Service) undoRebook(ctx context.Context, ownerKey, token string, held rebook) (*work.Reservation, error) {
	preview, err := s.sources.Preview(ctx, ownerKey, held.IntentID, held.Placement)
	var invalid sourceintake.Invalid
	var occupied calendar.ErrAllocationConflict
	switch {
	case errors.Is(err, sourceintake.ErrUnavailableSlot), errors.Is(err, sourceintake.ErrWithdrawn), errors.Is(err, sourceintake.ErrStale),
		errors.Is(err, sourceintake.ErrAccepted), errors.As(err, &invalid), errors.As(err, &occupied):
		return nil, ErrUndoUnavailable
	case err != nil:
		return nil, err
	}
	applied, err := s.sources.Apply(ctx, ownerKey, held.IntentID, sourceintake.Apply{
		Placement: preview.Placement, CommandKey: derivedKey("inbox-undo", token), Digest: preview.Digest,
	})
	if errors.Is(err, sourceintake.ErrPreview) {
		return nil, ErrUndoUnavailable
	}
	if err != nil {
		return nil, err
	}
	start := applied.Reservation.Start
	return &work.Reservation{AllocationID: applied.AllocationID, LocalDate: applied.Reservation.Date, StartMinutes: &start,
		DurationMinutes: applied.Reservation.Duration}, nil
}
