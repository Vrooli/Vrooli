package calendar

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/vrooli/api-core/schedule"
)

const futureWorkAllocation = `(a.local_date>?1 OR (a.local_date=?1 AND
	(a.start_minutes<0 OR a.start_minutes+a.duration_minutes+COALESCE(d.setup_minutes,0)>?2)))`

// RestoreArchivedWorkAllocations restores future slots only while their
// capacity is still available. The caller owns one write transaction for
// task state, schedule changes and its revision.
func RestoreArchivedWorkAllocations(ctx context.Context, tx *sql.Tx, clock schedule.Clock, workID string, now time.Time) error {
	rows, err := tx.QueryContext(ctx, `SELECT a.id FROM calendar_allocations a
		LEFT JOIN calendar_allocation_details d ON d.allocation_id=a.id
		WHERE `+futureWorkAllocation+` AND a.work_item_id=?3 AND a.state='archived'
		ORDER BY a.local_date,a.start_minutes,a.id`, now.Format("2006-01-02"), now.Hour()*60+now.Minute(), workID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return errors.Join(err, rows.Close())
		}
		ids = append(ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	r := &sqliteRepository{db: tx, clock: clock}
	for _, id := range ids {
		a, err := loadAllocation(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := r.validatePlacement(ctx, tx, a, id, 0); err != nil {
			return err
		}
		a.State = "accepted"
		if err := updateAllocation(ctx, tx, &a); err != nil {
			return err
		}
	}
	return nil
}

// ArchiveWorkAllocations releases future reservations while keeping their
// record identities and advancing their revisions.
func ArchiveWorkAllocations(ctx context.Context, tx *sql.Tx, workID string, now time.Time) error {
	date := now.Format("2006-01-02")
	minute := now.Hour()*60 + now.Minute()
	if _, err := tx.ExecContext(ctx, `INSERT INTO calendar_allocation_details(allocation_id,setup_minutes,revision,parent_allocation_id)
		SELECT a.id,0,2,'' FROM calendar_allocations a LEFT JOIN calendar_allocation_details d ON d.allocation_id=a.id
		WHERE `+futureWorkAllocation+` AND a.work_item_id=?3 AND a.state='accepted'
		ON CONFLICT(allocation_id) DO UPDATE SET revision=revision+1`, date, minute, workID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE calendar_allocations SET state='archived' WHERE id IN (
		SELECT a.id FROM calendar_allocations a LEFT JOIN calendar_allocation_details d ON d.allocation_id=a.id
		WHERE `+futureWorkAllocation+` AND a.work_item_id=?3 AND a.state='accepted')`, date, minute, workID)
	return err
}
