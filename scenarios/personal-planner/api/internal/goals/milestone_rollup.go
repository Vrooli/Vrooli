package goals

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"personal-planner/internal/workspace"
)

// CompleteWorkMilestones records earned milestone progress inside the Work completion transaction.
func CompleteWorkMilestones(ctx context.Context, tx *sql.Tx, workID string, now time.Time) error {
	today, err := workspaceDate(ctx, tx, now)
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `UPDATE milestones SET status='complete',completed_date=?,updated_at=?,revision=revision+1
		WHERE id IN (SELECT milestone_id FROM milestone_work_links WHERE work_item_id=?) AND status<>'complete'
		AND NOT EXISTS (SELECT 1 FROM milestone_prerequisites p JOIN milestones parent ON parent.id=p.prerequisite_milestone_id
			WHERE p.milestone_id=milestones.id AND parent.status<>'complete') RETURNING goal_id`, today, now.Unix(), workID)
	if err != nil {
		return fmt.Errorf("advance linked milestones: %w", err)
	}
	defer rows.Close()
	goalIDs := make(map[string]struct{})
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		goalIDs[id] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for id := range goalIDs {
		if err := refreshMilestoneGoal(ctx, tx, id, now); err != nil {
			return err
		}
	}
	return nil
}

func refreshMilestoneGoal(ctx context.Context, tx *sql.Tx, goalID string, now time.Time) error {
	var progress int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(10000*SUM(status='complete')/NULLIF(COUNT(*),0),0) FROM milestones WHERE goal_id=?`, goalID).Scan(&progress); err != nil {
		return fmt.Errorf("calculate milestone progress: %w", err)
	}
	status, completedDate := StatusActive, ""
	if progress == 10000 {
		today, err := workspaceDate(ctx, tx, now)
		if err != nil {
			return err
		}
		status, completedDate = "complete", today
	}
	_, err := tx.ExecContext(ctx, `UPDATE goals SET progress_basis_points=?,status=?,completed_date=?,updated_at=?,revision=revision+1
		WHERE id=? AND progress_method='milestones' AND NOT EXISTS(SELECT 1 FROM goal_measures WHERE goal_id=goals.id)
		AND (progress_basis_points<>? OR status<>?)`, progress, status, completedDate, now.Unix(), goalID, progress, status)
	return err
}

// workspaceDate is now's civil date in the routed workspace's timezone, so
// a completion is dated by the owner's day rather than the server's.
func workspaceDate(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, now time.Time) (string, error) {
	zone, err := workspace.ReadPartitionTimezone(ctx, db)
	if err != nil {
		return "", fmt.Errorf("read workspace timezone: %w", err)
	}
	return now.In(zone).Format(time.DateOnly), nil
}
