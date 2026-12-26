package goals

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// lockOwnedGoal reads the goal's revision inside tx and checks it.
func lockOwnedGoal(ctx context.Context, tx *sql.Tx, owner, id string, expectedRevision int64) error {
	var revision int64
	err := tx.QueryRowContext(ctx, `SELECT g.revision FROM goals g JOIN goal_owners o ON o.goal_id=g.id WHERE g.id=? AND o.owner_subject=?`, id, owner).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrGoalNotFound{id}
	}
	if err != nil {
		return err
	}
	if revision != expectedRevision {
		return ErrRevisionConflict{id}
	}
	return nil
}

func (r *sqliteRepository) Update(ctx context.Context, in UpdateInput) (Goal, error) {
	owner, err := goalOwner(ctx)
	if err != nil {
		return Goal{}, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Goal{}, err
	}
	defer tx.Rollback()
	if err := lockOwnedGoal(ctx, tx, owner, in.ID, in.ExpectedRevision); err != nil {
		return Goal{}, err
	}
	current, err := getGoal(ctx, tx, owner, in.ID)
	if err != nil {
		return Goal{}, err
	}
	next := current
	if in.Title != nil {
		next.Title = *in.Title
	}
	if in.Purpose != nil {
		next.Purpose = *in.Purpose
	}
	if in.PaceMinutesPerWeek != nil {
		next.PaceMinutesPerWeek = *in.PaceMinutesPerWeek
	}
	if in.ColorToken != nil {
		next.ColorToken = *in.ColorToken
	}
	now := r.clock.Now().UTC()
	if _, err := tx.ExecContext(ctx, `UPDATE goals SET title=?,purpose=?,updated_at=?,revision=revision+1 WHERE id=? AND revision=?`, next.Title, next.Purpose, now.Unix(), in.ID, in.ExpectedRevision); err != nil {
		return Goal{}, fmt.Errorf("update goal: %w", err)
	}
	if err := upsertPlan(ctx, tx, next); err != nil {
		return Goal{}, err
	}
	if next.PaceMinutesPerWeek != current.PaceMinutesPerWeek {
		if _, err := tx.ExecContext(ctx, `INSERT INTO goal_pace_history (goal_id,previous_minutes,minutes,changed_at) VALUES (?,?,?,?)`, in.ID, current.PaceMinutesPerWeek, next.PaceMinutesPerWeek, now.Format(time.RFC3339Nano)); err != nil {
			return Goal{}, fmt.Errorf("record goal pace change: %w", err)
		}
	}
	updated, err := getGoal(ctx, tx, owner, in.ID)
	if err != nil {
		return Goal{}, err
	}
	return updated, tx.Commit()
}

func (r *sqliteRepository) Complete(ctx context.Context, id, lesson string, expectedRevision int64) (Goal, error) {
	owner, err := goalOwner(ctx)
	if err != nil {
		return Goal{}, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Goal{}, err
	}
	defer tx.Rollback()
	if err := lockOwnedGoal(ctx, tx, owner, id, expectedRevision); err != nil {
		return Goal{}, err
	}
	current, err := getGoal(ctx, tx, owner, id)
	if err != nil {
		return Goal{}, err
	}
	if current.Status == StatusComplete {
		return Goal{}, ErrInvalidGoal{"status", "goal is already finished"}
	}
	now := r.clock.Now()
	today, err := workspaceDate(ctx, tx, now)
	if err != nil {
		return Goal{}, err
	}
	// Manual progress is the owner's statement, so finishing means 100%.
	// Derived methods keep reporting what the evidence shows.
	if _, err := tx.ExecContext(ctx, `UPDATE goals SET status=?,completed_date=?,
		progress_basis_points=CASE WHEN progress_method=? THEN 10000 ELSE progress_basis_points END,
		updated_at=?,revision=revision+1 WHERE id=? AND revision=?`, StatusComplete, today, ProgressManual, now.Unix(), id, expectedRevision); err != nil {
		return Goal{}, fmt.Errorf("finish goal: %w", err)
	}
	current.Lesson = lesson
	if err := upsertPlan(ctx, tx, current); err != nil {
		return Goal{}, err
	}
	finished, err := getGoal(ctx, tx, owner, id)
	if err != nil {
		return Goal{}, err
	}
	return finished, tx.Commit()
}

func upsertPlan(ctx context.Context, tx *sql.Tx, g Goal) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO goal_plans (goal_id,pace_minutes_per_week,color_token,lesson) VALUES (?,?,?,?)
		ON CONFLICT(goal_id) DO UPDATE SET pace_minutes_per_week=excluded.pace_minutes_per_week,color_token=excluded.color_token,lesson=excluded.lesson`,
		g.ID, g.PaceMinutesPerWeek, g.ColorToken, g.Lesson)
	if err != nil {
		return fmt.Errorf("save goal plan: %w", err)
	}
	return nil
}
