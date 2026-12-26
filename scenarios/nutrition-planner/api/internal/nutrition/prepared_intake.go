package nutrition

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
)

var ErrPreparedIntakeOwnsMeal = errors.New("use the prepared intake history to change this meal")
var ErrGenericIntakeOwnsMeal = errors.New("undo the existing meal intake before recording prepared portions for this slot")

func (s CoverageService) RecordPreparedIntake(ctx context.Context, workspace string, input inventory.PreparedIntakeInput) (inventory.Event, error) {
	return s.PreparedIntakes.Record(ctx, workspace, input, func(tx *sql.Tx) error {
		var exists bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM nutrition_meal_intakes
			WHERE workspace_id=? AND event_date=? AND slot_name=?)`, workspace, input.Meal.Date, input.Meal.Slot).Scan(&exists)
		if err == nil && exists {
			return ErrGenericIntakeOwnsMeal
		}
		return err
	})
}

// ChangeMealIntake keeps the old meal correction semantics while serializing
// the no-linked-intake check with prepared intake writes.
func (s CoverageService) ChangeMealIntake(ctx context.Context, workspace string, row MealIntake, apply func(MealIntakeRepository) error) error {
	if !s.PreparedIntakes.Available() {
		return apply(s.MealIntakes)
	}
	return s.PreparedIntakes.WithWrite(ctx, workspace, func(tx *sql.Tx) error {
		meal := (planning.Occurrence{Date: row.Date, SlotName: row.SlotName}).Key()
		active, err := inventory.NewPreparedIntakes(tx).HasActive(ctx, workspace, meal)
		if err != nil {
			return err
		}
		if active {
			return ErrPreparedIntakeOwnsMeal
		}
		return apply(NewMealIntakeRepository(tx))
	})
}

func activePreparedBySlot(events []inventory.Event, date string) map[string][]inventory.Event {
	bySlot := map[string][]inventory.Event{}
	for _, event := range events {
		if event.Intake.Date == date {
			key := slotKey(event.Intake.SlotName)
			bySlot[key] = append(bySlot[key], event)
		}
	}
	return bySlot
}

func (r *coverageRead) preparedMeal(event inventory.Event, label string) ([]contributor, error) {
	key := recipeVersionKey(event.RecipeID, event.Intake.RecipeRevision)
	item, exists := r.recipes[key]
	if !exists {
		var err error
		item, err = r.Recipes.GetRevision(r.ctx, event.RecipeID, r.workspace, event.Intake.RecipeRevision)
		if isRecipeUnavailable(err) {
			return []contributor{{label: label, gap: "pinned prepared recipe is unavailable"}}, nil
		}
		if err != nil {
			return nil, err
		}
		r.recipes[key] = item
	}
	raw, exists := r.rawBasis[event.BatchID]
	if !exists {
		var err error
		raw, err = r.PreparedIntakes.RawBasis(r.ctx, r.workspace, event.BatchID)
		if err != nil {
			return nil, err
		}
		r.rawBasis[event.BatchID] = raw
	}
	if len(raw) == 0 || len(item.Ingredients) == 0 || !isPositive(event.Intake.MeasuredYield) {
		return []contributor{{label: label, gap: "measured batch ingredient quantities are unavailable"}}, nil
	}
	ratio, _ := decimalx.Div(event.Amount, event.Intake.MeasuredYield)
	byIngredient := map[string][]inventory.Event{}
	for _, evidence := range raw {
		byIngredient[evidence.ItemID] = append(byIngredient[evidence.ItemID], evidence)
	}
	var facts []contributor
	for _, ingredient := range item.Ingredients {
		ingredientKey := rawIngredientKey(ingredient)
		evidence := byIngredient[ingredientKey]
		delete(byIngredient, ingredientKey)
		title := label + " · " + ingredient.Name
		amount, unit := measuredIngredient(evidence)
		if amount.IsUnknown() {
			facts = append(facts, contributor{label: title, gap: "measured batch ingredient quantity is unavailable"})
			continue
		}
		scaled, _ := decimalx.Mul(amount, ratio)
		fact, err := r.food(ingredient.CatalogRevisionID, ingredient.CatalogRevision, title, scaled, unit)
		if err != nil {
			return nil, err
		}
		facts = append(facts, fact)
	}
	if len(byIngredient) > 0 {
		facts = append(facts, contributor{label: label, gap: "a measured batch ingredient has no pinned food mapping"})
	}
	return facts, nil
}

func rawIngredientKey(ingredient recipe.Ingredient) string {
	if key := strings.TrimSpace(ingredient.ID); key != "" {
		return key
	}
	return strings.TrimSpace(ingredient.Name)
}

func measuredIngredient(evidence []inventory.Event) (decimalx.Decimal, string) {
	if len(evidence) == 0 {
		return decimalx.Unknown, ""
	}
	unit := evidence[0].Unit
	total := decimalx.KnownInt(0)
	for _, event := range evidence {
		if (event.AmountMode != inventory.AmountExact && event.AmountMode != "") || !isPositive(event.Amount) {
			return decimalx.Unknown, ""
		}
		part := convertCoverageUnit(event.Amount, event.Unit, unit)
		total, _ = decimalx.Add(total, part)
	}
	return total, unit
}
