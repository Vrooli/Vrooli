package goals

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// LinkedOpenMilestones lists the open milestones a work completion would
// advance. Work reads it before CompleteWorkMilestones so a later reopen can
// revert exactly the milestones that completion closed.
func LinkedOpenMilestones(ctx context.Context, tx *sql.Tx, workID string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT m.id FROM milestones m JOIN milestone_work_links l ON l.milestone_id=m.id
		WHERE l.work_item_id=? AND m.status<>'complete' ORDER BY m.id`, workID)
	if err != nil {
		return nil, fmt.Errorf("read linked open milestones: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// MilestoneRevisions returns the current revision of each completed milestone
// in ids. Milestones that are not complete are omitted.
func MilestoneRevisions(ctx context.Context, tx *sql.Tx, ids []string) (map[string]int64, error) {
	out := make(map[string]int64, len(ids))
	for _, id := range ids {
		var revision int64
		err := tx.QueryRowContext(ctx, `SELECT revision FROM milestones WHERE id=? AND status='complete'`, id).Scan(&revision)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read milestone revision: %w", err)
		}
		out[id] = revision
	}
	return out, nil
}

// ReopenWorkMilestones reverts milestones a work completion closed, keyed by
// the revision each had right after that completion. A milestone edited since
// then keeps its current state, so a reopen never overwrites later owner work.
func ReopenWorkMilestones(ctx context.Context, tx *sql.Tx, closed map[string]int64, now time.Time) error {
	goalIDs := map[string]struct{}{}
	for id, revision := range closed {
		var goalID string
		err := tx.QueryRowContext(ctx, `UPDATE milestones SET status=?,completed_date='',updated_at=?,revision=revision+1
			WHERE id=? AND status='complete' AND revision=? RETURNING goal_id`, MilestoneOpen, now.Unix(), id, revision).Scan(&goalID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return fmt.Errorf("reopen milestone %q: %w", id, err)
		}
		goalIDs[goalID] = struct{}{}
	}
	for id := range goalIDs {
		if err := refreshMilestoneGoal(ctx, tx, id, now); err != nil {
			return err
		}
	}
	return nil
}
