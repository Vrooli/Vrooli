package calendar

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
)

// Native work commands (capture, triage, snooze, drop and their undo) change
// a work item and its reservations in one transaction. These helpers expose
// the canonical schedule writer and placement rules to that transaction; the
// caller commits. Every helper that changes the schedule advances its revision
// so open proposals are invalidated exactly as by the Calendar commands.

// ScheduleWrite begins a transaction that holds the canonical schedule writer.
func ScheduleWrite(ctx context.Context, db database.SQLExecutor) (*sql.Tx, error) {
	return beginScheduleWrite(ctx, db)
}

// AcceptWorkSlot reserves a timed or date-only slot for native work under the
// same session, readiness, capacity and demand rules as CreateAllocation.
func AcceptWorkSlot(ctx context.Context, tx *sql.Tx, clock schedule.Clock, a Allocation) (Allocation, error) {
	r := &sqliteRepository{db: tx, clock: clock, id: uuid.NewString}
	day, err := r.daySchedule(ctx, tx, a.LocalDate, "")
	if err != nil {
		return Allocation{}, err
	}
	accepted, err := r.acceptPlacement(ctx, tx, &day, a, "")
	if err != nil {
		return Allocation{}, err
	}
	return accepted, bumpScheduleRevision(ctx, tx)
}

// ReleaseWorkSlots cancels the work item's accepted reservations that have not
// started by now and returns their ids so an undo can restore exactly them.
func ReleaseWorkSlots(ctx context.Context, tx *sql.Tx, workID string, now time.Time) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT a.id FROM calendar_allocations a
		LEFT JOIN calendar_allocation_details d ON d.allocation_id=a.id
		WHERE `+futureWorkAllocation+` AND a.work_item_id=?3 AND a.state='accepted'
		ORDER BY a.local_date,a.start_minutes,a.id`, now.Format(time.DateOnly), now.Hour()*60+now.Minute(), workID)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, errors.Join(err, rows.Close())
		}
		ids = append(ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	for _, id := range ids {
		a, err := loadAllocation(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		a.State = "canceled"
		if err := updateAllocation(ctx, tx, &a); err != nil {
			return nil, err
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return ids, bumpScheduleRevision(ctx, tx)
}

// RestoreWorkSlots re-accepts reservations released by ReleaseWorkSlots while
// their capacity is still free. A taken slot returns ErrAllocationConflict.
func RestoreWorkSlots(ctx context.Context, tx *sql.Tx, clock schedule.Clock, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	r := &sqliteRepository{db: tx, clock: clock, id: uuid.NewString}
	for _, id := range ids {
		a, err := loadAllocation(ctx, tx, id)
		if err != nil {
			return err
		}
		if a.State == "accepted" {
			continue
		}
		if a.State != "canceled" {
			return ErrAllocationRevisionConflict{id}
		}
		if err := r.validatePlacement(ctx, tx, a, id); err != nil {
			return err
		}
		a.State = "accepted"
		if err := updateAllocation(ctx, tx, &a); err != nil {
			return err
		}
	}
	return bumpScheduleRevision(ctx, tx)
}

// DiscardWorkSlots removes reservations created by the command being undone.
// It refuses a reservation that has since been moved, split or carried.
func DiscardWorkSlots(ctx context.Context, tx *sql.Tx, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	for _, id := range ids {
		a, err := loadAllocation(ctx, tx, id)
		var missing ErrAllocationNotFound
		if errors.As(err, &missing) {
			continue
		}
		if err != nil {
			return err
		}
		var referenced bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM manual_actuals WHERE allocation_id=?1)
			OR EXISTS(SELECT 1 FROM allocation_carry_forwards WHERE source_allocation_id=?1)`, id).Scan(&referenced); err != nil {
			return err
		}
		if a.Revision != 1 || a.CarriedFromID != "" || referenced {
			return ErrAllocationRevisionConflict{id}
		}
		for _, stmt := range []string{
			`DELETE FROM calendar_allocation_locks WHERE allocation_id=?`,
			`DELETE FROM calendar_allocation_details WHERE allocation_id=?`,
			`DELETE FROM calendar_allocations WHERE id=?`,
		} {
			if _, err := tx.ExecContext(ctx, stmt, id); err != nil {
				return err
			}
		}
	}
	return bumpScheduleRevision(ctx, tx)
}
