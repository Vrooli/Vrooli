package nutrition

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"nutrition-planner/internal/decimalx"
)

type intakeSQLExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type intakeClock interface{ Now() time.Time }

type wallClock struct{}

func (wallClock) Now() time.Time { return time.Now() }

type intakeSQLiteRepository struct {
	db    intakeSQLExecutor
	clock intakeClock
}

func NewSQLiteIntakeRepository(db intakeSQLExecutor, clocks ...intakeClock) IntakeRepository {
	clock := intakeClock(wallClock{})
	if len(clocks) > 0 && clocks[0] != nil {
		clock = clocks[0]
	}
	return &intakeSQLiteRepository{db: db, clock: clock}
}

func (r *intakeSQLiteRepository) Append(ctx context.Context, workspaceID string, event IntakeEvent) error {
	_, err := r.Record(ctx, workspaceID, event)
	return err
}

func (r *intakeSQLiteRepository) Record(ctx context.Context, workspaceID string, event IntakeEvent) (IntakeEvent, error) {
	_, dateErr := time.Parse(LocalDateLayout, event.Date)
	if workspaceID == "" || event.ID == "" || dateErr != nil || event.NutrientID == "" || !isPositive(event.Amount) || event.Unit == "" {
		return IntakeEvent{}, errors.New("intake event requires workspace, id, local date, nutrient, positive amount, and unit")
	}
	event.WorkspaceID = workspaceID
	if event.timeRecorded.IsZero() {
		event.timeRecorded = r.clock.Now().UTC()
	}
	result, err := r.db.ExecContext(ctx, `
		INSERT INTO nutrition_intake_events(workspace_id,event_id,event_date,recipe_id,recipe_revision,nutrient_id,amount,unit,reason,correction_of,recorded_at)
		SELECT ?,?,?,?,?,?,?,?,?,?,?
		WHERE ?='' OR EXISTS (
			SELECT 1 FROM nutrition_intake_events AS original
			WHERE original.workspace_id=? AND original.event_id=? AND original.event_date=? AND original.nutrient_id=?
				AND NOT EXISTS (
					SELECT 1 FROM nutrition_intake_events AS later
					WHERE later.workspace_id=original.workspace_id AND later.correction_of=original.event_id
				)
		)
		ON CONFLICT(workspace_id,event_id) DO NOTHING`,
		workspaceID, event.ID, event.Date, event.RecipeID, event.RecipeRevision, event.NutrientID, event.Amount.String(), event.Unit, event.Reason, event.CorrectionOf, event.timeRecorded.UTC().Format(time.RFC3339Nano),
		event.CorrectionOf, workspaceID, event.CorrectionOf, event.Date, event.NutrientID)
	if err != nil {
		return IntakeEvent{}, fmt.Errorf("append intake event: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return IntakeEvent{}, err
	}
	if count == 1 {
		return event, nil
	}
	var oldDate, oldRecipe, oldAmount, oldNutrient, oldUnit, oldReason, oldCorrection, recorded string
	var oldRevision int64
	rowErr := r.db.QueryRowContext(ctx, `SELECT event_date,recipe_id,recipe_revision,nutrient_id,amount,unit,reason,correction_of,recorded_at
		FROM nutrition_intake_events WHERE workspace_id=? AND event_id=?`, workspaceID, event.ID).
		Scan(&oldDate, &oldRecipe, &oldRevision, &oldNutrient, &oldAmount, &oldUnit, &oldReason, &oldCorrection, &recorded)
	if errors.Is(rowErr, sql.ErrNoRows) {
		return IntakeEvent{}, errors.New("correction must reference the current intake for the same date and nutrient")
	}
	if rowErr != nil {
		return IntakeEvent{}, fmt.Errorf("read intake receipt: %w", rowErr)
	}
	if oldDate != event.Date || oldRecipe != event.RecipeID || oldRevision != event.RecipeRevision ||
		oldNutrient != event.NutrientID || oldUnit != event.Unit || oldAmount != event.Amount.String() ||
		oldReason != event.Reason || oldCorrection != event.CorrectionOf {
		return IntakeEvent{}, fmt.Errorf("idempotency key %q reused with different payload", event.ID)
	}
	event.timeRecorded, err = time.Parse(time.RFC3339Nano, recorded)
	if err != nil {
		return IntakeEvent{}, fmt.Errorf("read intake receipt timestamp: %w", err)
	}
	return event, nil
}

func (r *intakeSQLiteRepository) List(ctx context.Context, workspaceID string) ([]IntakeEvent, error) {
	return r.ListRange(ctx, workspaceID, "", "")
}

// ListRange includes corrections, which must share the original event date.
func (r *intakeSQLiteRepository) ListRange(ctx context.Context, workspaceID, from, to string) ([]IntakeEvent, error) {
	query := `SELECT event_id,event_date,recipe_id,recipe_revision,nutrient_id,amount,unit,reason,correction_of,recorded_at FROM nutrition_intake_events WHERE workspace_id=?`
	args := []any{workspaceID}
	if from != "" || to != "" {
		query += " AND event_date BETWEEN ? AND ?"
		args = append(args, from, to)
	}
	rows, err := r.db.QueryContext(ctx, query+" ORDER BY event_date,recorded_at,event_id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IntakeEvent
	for rows.Next() {
		var event IntakeEvent
		var amount, recorded string
		if err := rows.Scan(&event.ID, &event.Date, &event.RecipeID, &event.RecipeRevision, &event.NutrientID, &amount, &event.Unit, &event.Reason, &event.CorrectionOf, &recorded); err != nil {
			return nil, err
		}
		if event.Amount, err = decimalx.Parse(amount); err != nil {
			return nil, err
		}
		if event.timeRecorded, err = time.Parse(time.RFC3339Nano, recorded); err != nil {
			return nil, err
		}
		event.WorkspaceID = workspaceID
		out = append(out, event)
	}
	return out, rows.Err()
}
