package calendar

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

type PreviewMoveInput struct {
	AllocationID     string
	ExpectedRevision int64
	LocalDate        string
	StartMinutes     int
}

type AllocationMoveProposal struct {
	ID           string     `json:"id"`
	AllocationID string     `json:"allocationId"`
	BaseRevision int64      `json:"baseRevision"`
	State        string     `json:"state"`
	Reason       string     `json:"reason,omitempty"`
	Before       Allocation `json:"before"`
	After        Allocation `json:"after"`
}

type ApplyMoveInput struct {
	ProposalID, IdempotencyKey string
	ExpectedScheduleRevision   int64
}

type UndoMoveInput struct {
	ProposalID, IdempotencyKey string
}

type UndoMoveResult struct {
	Restored       bool        `json:"restored"`
	Allocation     *Allocation `json:"allocation,omitempty"`
	ReversePreview *Allocation `json:"reversePreview,omitempty"`
	Reason         string      `json:"reason,omitempty"`
}

func (s *service) PreviewMove(ctx context.Context, in PreviewMoveInput) (AllocationMoveProposal, error) {
	if strings.TrimSpace(in.AllocationID) == "" || in.ExpectedRevision < 1 || in.StartMinutes < 0 || in.StartMinutes >= 1440 {
		return AllocationMoveProposal{}, ErrInvalidAllocation{"move_preview", "allocation, positive revision, and valid destination time are required"}
	}
	if _, err := time.Parse(civilDayLayout, in.LocalDate); err != nil {
		return AllocationMoveProposal{}, ErrInvalidAllocation{"local_date", "must be YYYY-MM-DD"}
	}
	return s.repo.PreviewMove(ctx, in)
}

func (s *service) ApplyMove(ctx context.Context, in ApplyMoveInput) (Allocation, error) {
	if strings.TrimSpace(in.ProposalID) == "" || strings.TrimSpace(in.IdempotencyKey) == "" || in.ExpectedScheduleRevision < 1 {
		return Allocation{}, ErrInvalidAllocation{"move_apply", "proposal, positive schedule revision, and idempotency key are required"}
	}
	return s.repo.ApplyMove(ctx, in)
}

func (s *service) UndoMove(ctx context.Context, in UndoMoveInput) (UndoMoveResult, error) {
	if strings.TrimSpace(in.ProposalID) == "" || strings.TrimSpace(in.IdempotencyKey) == "" {
		return UndoMoveResult{}, ErrInvalidAllocation{"move_undo", "proposal and idempotency key are required"}
	}
	return s.repo.UndoMove(ctx, in)
}

func (r *sqliteRepository) PreviewMove(ctx context.Context, in PreviewMoveInput) (AllocationMoveProposal, error) {
	tx, err := beginScheduleWrite(ctx, r.db)
	if err != nil {
		return AllocationMoveProposal{}, err
	}
	defer tx.Rollback()
	source, err := loadAllocation(ctx, tx, in.AllocationID)
	if err != nil {
		return AllocationMoveProposal{}, err
	}
	if source.State != "accepted" || source.Revision != in.ExpectedRevision {
		return AllocationMoveProposal{}, ErrAllocationRevisionConflict{source.ID}
	}
	if source.Locked {
		return AllocationMoveProposal{}, ErrAllocationLocked{source.ID}
	}
	after := source
	after.LocalDate, after.StartMinutes = in.LocalDate, in.StartMinutes
	if source.Dated {
		after.StartMinutes = 0
	}
	if source.LocalDate == after.LocalDate && source.StartMinutes == after.StartMinutes {
		return AllocationMoveProposal{}, ErrInvalidAllocation{"move_preview", "destination matches the current placement"}
	}
	state, reason := "feasible", "This move fits the current availability and allocation constraints."
	if err := r.checkExistingSession(ctx, tx, &after, source.DurationMinutes, false); err != nil {
		state, reason = "blocked", err.Error()
	} else if err := r.validatePlacement(ctx, tx, after, source.ID, 0); err != nil {
		state, reason = "blocked", err.Error()
	}
	base, err := scheduleRevision(ctx, tx)
	if err != nil {
		return AllocationMoveProposal{}, err
	}
	id := r.id()
	if _, err := tx.ExecContext(ctx, `INSERT INTO calendar_allocation_move_proposals(id,allocation_id,source_revision,base_schedule_revision,before_date,before_start_minutes,after_date,after_start_minutes,state,reason) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		id, source.ID, source.Revision, base, source.LocalDate, source.StartMinutes, after.LocalDate, after.StartMinutes, state, reason); err != nil {
		return AllocationMoveProposal{}, err
	}
	if err := tx.Commit(); err != nil {
		return AllocationMoveProposal{}, err
	}
	return AllocationMoveProposal{ID: id, AllocationID: source.ID, BaseRevision: base, State: state, Reason: reason, Before: source, After: after}, nil
}

func (r *sqliteRepository) ApplyMove(ctx context.Context, in ApplyMoveInput) (Allocation, error) {
	return runScheduleCommand(ctx, r.db, "apply allocation move", in.ProposalID, in.IdempotencyKey, in, func(tx *sql.Tx) (Allocation, error) {
		var allocationID, beforeDate, afterDate, state string
		var sourceRevision, base, beforeStart, afterStart int64
		err := tx.QueryRowContext(ctx, `SELECT allocation_id,source_revision,base_schedule_revision,before_date,before_start_minutes,after_date,after_start_minutes,state FROM calendar_allocation_move_proposals WHERE id=?`, in.ProposalID).
			Scan(&allocationID, &sourceRevision, &base, &beforeDate, &beforeStart, &afterDate, &afterStart, &state)
		if errors.Is(err, sql.ErrNoRows) {
			return Allocation{}, ErrProposalNotFound{in.ProposalID}
		}
		if err != nil {
			return Allocation{}, err
		}
		if state != "feasible" {
			return Allocation{}, ErrProposalNotFeasible{in.ProposalID}
		}
		if err := checkProposalRevision(ctx, tx, in.ExpectedScheduleRevision, base); err != nil {
			return Allocation{}, err
		}
		source, err := loadAllocation(ctx, tx, allocationID)
		if err != nil {
			return Allocation{}, err
		}
		if source.State != "accepted" || source.Revision != sourceRevision || source.LocalDate != beforeDate || int64(source.StartMinutes) != beforeStart {
			return Allocation{}, ErrAllocationRevisionConflict{source.ID}
		}
		if source.Locked {
			return Allocation{}, ErrAllocationLocked{source.ID}
		}
		source.LocalDate, source.StartMinutes = afterDate, int(afterStart)
		if source.Dated {
			source.StartMinutes = 0
		}
		if err := r.checkExistingSession(ctx, tx, &source, source.DurationMinutes, false); err != nil {
			return Allocation{}, err
		}
		if err := r.validatePlacement(ctx, tx, source, source.ID, 0); err != nil {
			return Allocation{}, err
		}
		if err := updateAllocation(ctx, tx, &source); err != nil {
			return Allocation{}, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE calendar_allocation_move_proposals SET state='applied',applied_revision=? WHERE id=? AND state='feasible'`, source.Revision, in.ProposalID); err != nil {
			return Allocation{}, err
		}
		return source, bumpScheduleRevision(ctx, tx)
	})
}

func (r *sqliteRepository) UndoMove(ctx context.Context, in UndoMoveInput) (UndoMoveResult, error) {
	return runScheduleCommand(ctx, r.db, "undo allocation move", in.ProposalID, in.IdempotencyKey, in, func(tx *sql.Tx) (UndoMoveResult, error) {
		var allocationID, beforeDate, afterDate, state string
		var beforeStart, afterStart, appliedRevision int64
		err := tx.QueryRowContext(ctx, `SELECT allocation_id,before_date,before_start_minutes,after_date,after_start_minutes,state,applied_revision FROM calendar_allocation_move_proposals WHERE id=?`, in.ProposalID).
			Scan(&allocationID, &beforeDate, &beforeStart, &afterDate, &afterStart, &state, &appliedRevision)
		if errors.Is(err, sql.ErrNoRows) {
			return UndoMoveResult{}, ErrProposalNotFound{in.ProposalID}
		}
		if err != nil {
			return UndoMoveResult{}, err
		}
		if state != "applied" {
			return UndoMoveResult{}, ErrScheduleCommandConflict{"undo allocation move"}
		}
		current, err := loadAllocation(ctx, tx, allocationID)
		if err != nil {
			return UndoMoveResult{}, err
		}
		if current.State != "accepted" || current.Revision != appliedRevision || current.LocalDate != afterDate || int64(current.StartMinutes) != afterStart {
			return UndoMoveResult{ReversePreview: &current, Reason: "The allocation changed after this move. Review its current placement before restoring the earlier time."}, nil
		}
		if current.Locked {
			return UndoMoveResult{ReversePreview: &current, Reason: "The allocation is locked. Unlock it before restoring the earlier time."}, nil
		}
		current.LocalDate, current.StartMinutes = beforeDate, int(beforeStart)
		if current.Dated {
			current.StartMinutes = 0
		}
		if err := r.checkExistingSession(ctx, tx, &current, current.DurationMinutes, false); err != nil {
			return UndoMoveResult{ReversePreview: &current, Reason: "The earlier time no longer satisfies the work session policy."}, nil
		}
		if err := r.validatePlacement(ctx, tx, current, current.ID, 0); err != nil {
			return UndoMoveResult{ReversePreview: &current, Reason: "The earlier time is no longer available. Review the reverse move before changing the schedule."}, nil
		}
		if err := updateAllocation(ctx, tx, &current); err != nil {
			return UndoMoveResult{}, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE calendar_allocation_move_proposals SET state='undone' WHERE id=? AND state='applied'`, in.ProposalID); err != nil {
			return UndoMoveResult{}, err
		}
		if err := bumpScheduleRevision(ctx, tx); err != nil {
			return UndoMoveResult{}, err
		}
		return UndoMoveResult{Restored: true, Allocation: &current}, nil
	})
}
