package goals

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// CompleteWorkMilestones records earned milestone progress inside the Work completion transaction.
func CompleteWorkMilestones(ctx context.Context, tx *sql.Tx, workID string, now time.Time) error {
	rows, err := tx.QueryContext(ctx, `UPDATE milestones SET status='complete',completed_date=?,updated_at=?,revision=revision+1
		WHERE id IN (SELECT milestone_id FROM milestone_work_links WHERE work_item_id=?) AND status<>'complete'
		AND NOT EXISTS (SELECT 1 FROM milestone_prerequisites p JOIN milestones parent ON parent.id=p.prerequisite_milestone_id
			WHERE p.milestone_id=milestones.id AND parent.status<>'complete') RETURNING goal_id`, now.Format("2006-01-02"), now.Unix(), workID)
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
		status, completedDate = "complete", now.Format("2006-01-02")
	}
	_, err := tx.ExecContext(ctx, `UPDATE goals SET progress_basis_points=?,status=?,completed_date=?,updated_at=?,revision=revision+1
		WHERE id=? AND progress_method='milestones' AND NOT EXISTS(SELECT 1 FROM goal_measures WHERE goal_id=goals.id)
		AND (progress_basis_points<>? OR status<>?)`, progress, status, completedDate, now.Unix(), goalID, progress, status)
	return err
}
