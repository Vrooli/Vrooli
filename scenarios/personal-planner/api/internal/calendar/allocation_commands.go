package calendar

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/vrooli/api-core/database"
)

const dateOnlyStart = -1

type ChangeAllocationInput struct {
	AllocationID, IdempotencyKey string
	ExpectedRevision             int64
	Move                         *AllocationMove
	Split                        *AllocationSplit
	Cancel                       bool
	SetLocked                    *bool `json:",omitempty"`
	// Unpin hands a timed block back to the planner (flexible work).
	Unpin bool `json:",omitempty"`
}

type AllocationMove struct {
	LocalDate    string
	StartMinutes int
}
type AllocationSplit struct {
	LocalDate                                   string
	StartMinutes, DurationMinutes, SetupMinutes int
}
type UndoProposalInput struct {
	ProposalID, IdempotencyKey string
}
type UndoProposalResult struct {
	Allocations    []Allocation
	ReversePreview []Allocation
}

type ErrAllocationRevisionConflict struct{ ID string }

func (e ErrAllocationRevisionConflict) Error() string {
	return fmt.Sprintf("allocation %q changed; reload before editing it", e.ID)
}

type ErrAllocationLocked struct{ ID string }

func (e ErrAllocationLocked) Error() string {
	return fmt.Sprintf("allocation %q is locked; unlock it before changing its placement", e.ID)
}

type ErrScheduleCommandConflict struct{ Operation string }

func (e ErrScheduleCommandConflict) Error() string {
	return fmt.Sprintf("the %s command key already has a different request", e.Operation)
}

func beginScheduleWrite(ctx context.Context, db database.SQLExecutor) (*sql.Tx, error) {
	beginner, ok := db.(interface {
		BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	})
	if !ok {
		return nil, errors.New("calendar storage does not support schedule transactions")
	}
	tx, err := beginner.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	// Acquire SQLite's write lock before reading the inputs to this command.
	// Concurrent commands then recheck their revision and receipt after waiting.
	if _, err := tx.ExecContext(ctx, `UPDATE calendar_schedule_state SET revision=revision WHERE id='default'`); err != nil {
		return nil, rollbackCalendarWrite(tx, err)
	}
	return tx, nil
}

func rollbackCalendarWrite(tx *sql.Tx, cause error) error {
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		return errors.Join(cause, fmt.Errorf("roll back calendar write: %w", err))
	}
	return cause
}

func runScheduleCommand[Response any](ctx context.Context, db database.SQLExecutor, operation, targetID, key string, input any, apply func(*sql.Tx) (Response, error)) (out Response, err error) {
	payload, err := json.Marshal(input)
	if err != nil {
		return out, err
	}
	tx, err := beginScheduleWrite(ctx, db)
	if err != nil {
		return out, err
	}
	defer func() { err = rollbackCalendarWrite(tx, err) }()
	if key != "" {
		var previous, response string
		err := tx.QueryRowContext(ctx, `SELECT request_json,response_json FROM calendar_schedule_commands WHERE operation=? AND target_id=? AND idempotency_key=?`, operation, targetID, key).Scan(&previous, &response)
		switch {
		case err == nil:
			if previous != string(payload) {
				return out, ErrScheduleCommandConflict{operation}
			}
			err := json.Unmarshal([]byte(response), &out)
			return out, err
		case !errors.Is(err, sql.ErrNoRows):
			return out, err
		}
	}
	out, err = apply(tx)
	if err != nil {
		return out, err
	}
	if key != "" {
		response, err := json.Marshal(out)
		if err != nil {
			return out, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO calendar_schedule_commands(operation,target_id,idempotency_key,request_json,response_json) VALUES(?,?,?,?,?)`, operation, targetID, key, string(payload), string(response)); err != nil {
			return out, err
		}
	}
	return out, tx.Commit()
}

func insertAllocation(ctx context.Context, db database.SQLExecutor, a Allocation) error {
	start := a.StartMinutes
	if a.Dated {
		start = dateOnlyStart
	}
	_, err := db.ExecContext(ctx, `INSERT INTO calendar_allocations(id,work_item_id,local_date,start_minutes,duration_minutes,state,created_at) VALUES(?,?,?,?,?,?,?)`, a.ID, a.WorkItemID, a.LocalDate, start, a.DurationMinutes, a.State, a.CreatedAt.Format(time.RFC3339Nano))
	if err != nil || a.SetupMinutes == 0 && a.ParentAllocationID == "" {
		return err
	}
	return saveAllocationDetails(ctx, db, a)
}

func saveAllocationDetails(ctx context.Context, db database.SQLExecutor, a Allocation) error {
	_, err := db.ExecContext(ctx, `INSERT INTO calendar_allocation_details(allocation_id,setup_minutes,revision,parent_allocation_id) VALUES(?,?,?,?)
		ON CONFLICT(allocation_id) DO UPDATE SET revision=excluded.revision`, a.ID, a.SetupMinutes, a.Revision, a.ParentAllocationID)
	return err
}

func updateAllocation(ctx context.Context, tx *sql.Tx, a *Allocation) error {
	start := a.StartMinutes
	if a.Dated {
		start = dateOnlyStart
	}
	result, err := tx.ExecContext(ctx, `UPDATE calendar_allocations SET local_date=?,start_minutes=?,duration_minutes=?,state=? WHERE id=?`, a.LocalDate, start, a.DurationMinutes, a.State, a.ID)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed != 1 {
		return ErrAllocationRevisionConflict{a.ID}
	}
	a.Revision++
	return saveAllocationDetails(ctx, tx, *a)
}

func (r *sqliteRepository) ChangeAllocation(ctx context.Context, in ChangeAllocationInput) ([]Allocation, error) {
	return runScheduleCommand(ctx, r.db, "change allocation", in.AllocationID, in.IdempotencyKey, in, func(tx *sql.Tx) ([]Allocation, error) {
		source, err := loadAllocation(ctx, tx, in.AllocationID)
		if err != nil {
			return nil, err
		}
		if source.State != "accepted" || source.Revision != in.ExpectedRevision {
			return nil, ErrAllocationRevisionConflict{source.ID}
		}
		if source.Locked && in.SetLocked == nil {
			return nil, ErrAllocationLocked{source.ID}
		}
		if in.Cancel {
			var managed bool
			if err := tx.QueryRowContext(ctx, `SELECT status IN ('source_managed','source_released') FROM work_items WHERE id=?`, source.WorkItemID).Scan(&managed); err != nil {
				return nil, err
			}
			if managed {
				return nil, ErrInvalidAllocation{"allocation", "release this reservation in Source work"}
			}
		} else if _, err := workItem(ctx, tx, source.WorkItemID); err != nil {
			return nil, err
		}
		switch {
		case in.Unpin:
			if source.Dated {
				return nil, ErrInvalidAllocation{"unpin", "only a block with a time can be handed to the planner"}
			}
			if source.Flexible {
				return []Allocation{source}, nil
			}
			if err := markFlexible(ctx, tx, source); err != nil {
				return nil, err
			}
			source.Flexible = true
		case in.SetLocked != nil:
			if source.Locked == *in.SetLocked {
				return []Allocation{source}, nil
			}
			query := `DELETE FROM calendar_allocation_locks WHERE allocation_id=?`
			if *in.SetLocked {
				query = `INSERT INTO calendar_allocation_locks(allocation_id) VALUES(?)`
			}
			if _, err := tx.ExecContext(ctx, query, source.ID); err != nil {
				return nil, err
			}
			source.Locked = *in.SetLocked
			err = updateAllocation(ctx, tx, &source)
		case in.Cancel:
			source.State = "canceled"
			err = updateAllocation(ctx, tx, &source)
		case in.Move != nil:
			source.LocalDate, source.StartMinutes = in.Move.LocalDate, in.Move.StartMinutes
			if source.Dated {
				source.StartMinutes = 0
			}
			if err := r.checkExistingSession(ctx, tx, &source, source.DurationMinutes, false); err != nil {
				return nil, err
			}
			if err := r.validatePlacement(ctx, tx, source, source.ID); err != nil {
				return nil, err
			}
			// The owner put it here: the placer no longer moves it.
			if err := unmarkFlexible(ctx, tx, source.ID); err != nil {
				return nil, err
			}
			source.Flexible = false
			err = updateAllocation(ctx, tx, &source)
		case in.Split != nil:
			if !source.Dated || source.DurationMinutes < in.Split.DurationMinutes {
				return nil, ErrInvalidAllocation{"split", "requires a dated allocation with enough assigned minutes"}
			}
			part := Allocation{ID: r.id(), WorkItemID: source.WorkItemID, Title: source.Title, SourceLabel: source.SourceLabel,
				LocalDate: in.Split.LocalDate, StartMinutes: in.Split.StartMinutes, DurationMinutes: in.Split.DurationMinutes,
				SetupMinutes: in.Split.SetupMinutes, ParentAllocationID: source.ID, Revision: 1, State: "accepted", CreatedAt: r.clock.Now().UTC()}
			if err := r.checkExistingSession(ctx, tx, &part, source.DurationMinutes, true); err != nil {
				return nil, err
			}
			if err := r.validatePlacement(ctx, tx, part, ""); err != nil {
				return nil, err
			}
			source.DurationMinutes -= part.DurationMinutes
			if source.DurationMinutes == 0 {
				source.State = "converted"
			}
			if err := updateAllocation(ctx, tx, &source); err != nil {
				return nil, err
			}
			if err := insertAllocation(ctx, tx, part); err != nil {
				return nil, err
			}
			return []Allocation{source, part}, bumpScheduleRevision(ctx, tx)
		}
		if err != nil {
			return nil, err
		}
		return []Allocation{source}, bumpScheduleRevision(ctx, tx)
	})
}

func (s *service) ChangeAllocation(ctx context.Context, in ChangeAllocationInput) ([]Allocation, error) {
	if in.AllocationID == "" || in.IdempotencyKey == "" || in.ExpectedRevision < 1 {
		return nil, ErrInvalidAllocation{"change", "allocation id, expected revision, and idempotency key are required"}
	}
	actions := 0
	if in.Move != nil {
		actions++
		if _, err := time.Parse("2006-01-02", in.Move.LocalDate); err != nil || in.Move.StartMinutes < 0 || in.Move.StartMinutes >= 1440 {
			return nil, ErrInvalidAllocation{"move", "requires a valid date and start within the day"}
		}
	}
	if in.Split != nil {
		actions++
		if _, err := time.Parse("2006-01-02", in.Split.LocalDate); err != nil || in.Split.StartMinutes < 0 || in.Split.StartMinutes >= 1440 || in.Split.DurationMinutes < 1 || in.Split.DurationMinutes > 480 || in.Split.SetupMinutes < 0 || in.Split.SetupMinutes > 480 {
			return nil, ErrInvalidAllocation{"split", "requires a valid date, start, effort and setup"}
		}
	}
	if in.Cancel {
		actions++
	}
	if in.SetLocked != nil {
		actions++
	}
	if in.Unpin {
		actions++
	}
	if actions != 1 {
		return nil, ErrInvalidAllocation{"change", "choose one action"}
	}
	return s.repo.ChangeAllocation(ctx, in)
}

func (s *service) UndoProposal(ctx context.Context, in UndoProposalInput) (UndoProposalResult, error) {
	if in.ProposalID == "" || in.IdempotencyKey == "" {
		return UndoProposalResult{}, ErrInvalidAllocation{"undo", "proposal id and idempotency key are required"}
	}
	return s.repo.UndoProposal(ctx, in)
}
