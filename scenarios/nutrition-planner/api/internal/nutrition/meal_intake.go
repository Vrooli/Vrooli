package nutrition

import (
	"context"
	"errors"

	"nutrition-planner/internal/decimalx"
)

type MealIntake struct {
	Date              string           `json:"date"`
	SlotName          string           `json:"slotName"`
	RecipeID          string           `json:"recipeId"`
	RecipeRevision    int64            `json:"recipeRevision"`
	Quantity          decimalx.Decimal `json:"quantity"`
	RemainingQuantity decimalx.Decimal `json:"remainingQuantity"`
	// EatenMinute is the local minute after midnight the meal was eaten,
	// or nil when unknown.
	EatenMinute *int `json:"eatenMinute,omitempty"`
}

// storedMinute encodes an unknown eaten time as -1.
func storedMinute(minute *int) int {
	if minute == nil {
		return -1
	}
	return *minute
}

var ErrMealIntakeStale = errors.New("the saved meal changed; refresh the plan before recording intake")

type MealIntakeRepository struct {
	db intakeSQLExecutor
}

func NewMealIntakeRepository(db intakeSQLExecutor) MealIntakeRepository {
	return MealIntakeRepository{db}
}

// Set checks the plan revision in the same SQL statement as the write.
func (r MealIntakeRepository) Set(ctx context.Context, workspaceID string, planRevision int64, intake MealIntake) error {
	return r.SetReviewed(ctx, workspaceID, planRevision, intake, nil)
}

// SetReviewed also checks the intake observed during review. A nil expectation
// preserves the ordinary online set operation, and an empty recipe means absent.
func (r MealIntakeRepository) SetReviewed(ctx context.Context, workspaceID string, planRevision int64, intake MealIntake, expected *MealIntake) error {
	var base MealIntake
	if expected != nil {
		base = *expected
	}
	result, err := r.db.ExecContext(ctx, `
		INSERT INTO nutrition_meal_intakes(workspace_id,event_date,slot_name,recipe_id,recipe_revision,quantity,remaining_quantity,eaten_minute)
		SELECT ?,?,?,?,?,?,?,? FROM plan_state AS p
		JOIN plan_occurrences AS m ON m.workspace_id = p.workspace_id
		LEFT JOIN nutrition_meal_intakes AS current ON current.workspace_id = m.workspace_id
			AND current.event_date = m.date AND current.slot_name = m.slot_name
		WHERE p.workspace_id = ? AND p.revision = ? AND m.date = ? AND m.slot_name = ?
			AND m.recipe_id = ? AND m.recipe_revision = ?
			AND (NOT ? OR (? = '' AND current.recipe_id IS NULL)
				OR (current.recipe_id = ? AND current.recipe_revision = ?
					AND current.quantity = ? AND current.remaining_quantity = ?))
		ON CONFLICT(workspace_id,event_date,slot_name) DO UPDATE SET recipe_id=excluded.recipe_id,
			recipe_revision=excluded.recipe_revision, quantity=excluded.quantity, remaining_quantity=excluded.remaining_quantity,
			eaten_minute=CASE WHEN excluded.eaten_minute >= 0 THEN excluded.eaten_minute ELSE nutrition_meal_intakes.eaten_minute END
		WHERE nutrition_meal_intakes.recipe_id=excluded.recipe_id
			AND nutrition_meal_intakes.recipe_revision=excluded.recipe_revision`,
		workspaceID, intake.Date, intake.SlotName, intake.RecipeID, intake.RecipeRevision, intake.Quantity.String(), intake.RemainingQuantity.String(), storedMinute(intake.EatenMinute),
		workspaceID, planRevision, intake.Date, intake.SlotName, intake.RecipeID, intake.RecipeRevision,
		expected != nil, base.RecipeID, base.RecipeID, base.RecipeRevision, base.Quantity.String(), base.RemainingQuantity.String())
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return ErrMealIntakeStale
	}
	return err
}

func (r MealIntakeRepository) Undo(ctx context.Context, workspaceID string, intake MealIntake) error {
	return r.UndoReviewed(ctx, workspaceID, 0, intake)
}

func (r MealIntakeRepository) UndoReviewed(ctx context.Context, workspaceID string, planRevision int64, intake MealIntake) error {
	result, err := r.db.ExecContext(ctx, `DELETE FROM nutrition_meal_intakes
		WHERE workspace_id=? AND event_date=? AND slot_name=? AND recipe_id=? AND recipe_revision=?
		AND quantity=? AND remaining_quantity=?
		AND (?=0 OR EXISTS (SELECT 1 FROM plan_state WHERE workspace_id=? AND revision=?))`, workspaceID, intake.Date, intake.SlotName,
		intake.RecipeID, intake.RecipeRevision, intake.Quantity.String(), intake.RemainingQuantity.String(), planRevision, workspaceID, planRevision)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil || count == 1 {
		return err
	}
	var exists bool
	if err := r.db.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM nutrition_meal_intakes WHERE workspace_id=? AND event_date=? AND slot_name=?
	)`, workspaceID, intake.Date, intake.SlotName).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return ErrMealIntakeStale
	}
	return nil
}

func (r MealIntakeRepository) List(ctx context.Context, workspaceID, from, to string) ([]MealIntake, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT event_date,slot_name,recipe_id,recipe_revision,quantity,remaining_quantity,eaten_minute
		FROM nutrition_meal_intakes WHERE workspace_id=? AND event_date BETWEEN ? AND ? ORDER BY event_date,slot_name`, workspaceID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var output []MealIntake
	for rows.Next() {
		var item MealIntake
		var quantity, remaining string
		var eaten int
		if err := rows.Scan(&item.Date, &item.SlotName, &item.RecipeID, &item.RecipeRevision, &quantity, &remaining, &eaten); err != nil {
			return nil, err
		}
		if eaten >= 0 {
			item.EatenMinute = &eaten
		}
		item.Quantity, err = decimalx.Parse(quantity)
		if err != nil {
			return nil, err
		}
		item.RemainingQuantity, err = decimalx.Parse(remaining)
		if err != nil {
			return nil, err
		}
		output = append(output, item)
	}
	return output, rows.Err()
}
