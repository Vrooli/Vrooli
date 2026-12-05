package starter

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/nutrition"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/workspace"
)

// EnsureDemo installs one complete snapshot of example data. A committed demo
// workspace is retained verbatim on later runs, including any user edits.
func EnsureDemo(ctx context.Context, db database.SQLTxExecutor, clock schedule.Clock) (bool, error) {
	return EnsureDemoDataset(ctx, db, clock, DemoWorkspaceID, DemoWorkspaceName)
}

// EnsureDemoDataset installs the curated review fixture under the supplied
// local dataset identity. Test Genie uses the normal implicit local dataset ID
// so the ordinary single-dataset API path can read it without a demo selector.
func EnsureDemoDataset(ctx context.Context, db database.SQLTxExecutor, clock schedule.Clock, workspaceID, workspaceName string) (bool, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	workspaces := workspace.NewSQLiteRepository(tx, clock)
	if _, err := workspaces.Get(ctx, workspaceID, workspace.LocalOwnerSubject); err == nil {
		return false, nil
	} else {
		var missing workspace.ErrNotFound
		if !errors.As(err, &missing) {
			return false, err
		}
	}
	if _, err := workspaces.Create(ctx, workspace.Workspace{
		ID: workspaceID, Name: workspaceName, OwnerSubject: workspace.LocalOwnerSubject,
	}); err != nil {
		return false, err
	}
	if err := installLibrary(ctx, tx, clock, workspaceID); err != nil {
		return false, err
	}
	if _, err := profile.NewSQLiteRepository(tx, clock).Apply(ctx, profile.ApplyInput{
		WorkspaceID: workspaceID, Preset: "everything", Appliances: []string{"stove", "oven"},
	}); err != nil {
		return false, err
	}
	now := clock.Now().In(time.Local)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	if err := installDemoPlan(ctx, tx, workspaceID, today, now); err != nil {
		return false, err
	}
	if err := installDemoNutrition(ctx, tx, clock, workspaceID, today); err != nil {
		return false, err
	}
	if err := installDemoStock(ctx, tx, workspaceID, now); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func installDemoPlan(ctx context.Context, tx *sql.Tx, workspaceID string, today, now time.Time) error {
	type menuItem struct {
		mealKey, reason string
		leftoverFromDay int
	}
	weeklyDinners := []menuItem{
		{chili, "Cook once tonight. Two later lunches use this batch.", -1},
		{salmon, "Oven salmon and broccoli with warm brown rice.", -1},
		{tofu, "Use the rest of the cooked rice in a crisp tofu bowl.", -1},
		{salmon, "Revisit the sheet-pan method with fresh salmon.", -1},
		{chili, "A freezer-friendly choice for the last weekday.", -1},
		{tofu, "An easy stovetop dinner with vegetables.", -1},
		{salmon, "Finish the week with a sheet-pan meal.", -1},
	}
	weeklyLunches := []menuItem{
		{chickpeas, "Cold assembly keeps lunch simple.", -1},
		{chili, "Reheat one portion from the first dinner batch.", 0},
		{chili, "Reheat the final planned portion from the first dinner batch.", 0},
		{chickpeas, "A make-ahead salad for a portable lunch.", -1},
		{chickpeas, "Keep the dressing separate until lunch.", -1},
		{chili, "Use one portion from the previous dinner batch.", 4},
		{chickpeas, "Use the remaining chickpeas for a cold lunch.", -1},
	}
	mealNames := make(map[string]string)
	for _, example := range recipes() {
		mealNames[example.key] = example.input.Name
	}
	draft := planning.Draft{
		RunID: "nooch-demo-starter-week", ObjectiveVersion: "curated-v1",
		InputReferences: []string{"Nooch starter library", "Example kitchen and stock", "USDA FoodData Central ingredient evidence"},
	}
	for day := range weeklyDinners {
		date := today.AddDate(0, 0, day).Format(time.DateOnly)
		breakfast := menuItem{yogurt, "A quick breakfast with apple, walnuts, and Greek yogurt.", -1}
		if day%2 != 0 {
			breakfast = menuItem{oats, "Make breakfast the previous evening.", -1}
		}
		for _, entry := range []struct {
			slot string
			menuItem
		}{{"breakfast", breakfast}, {"lunch", weeklyLunches[day]}, {"dinner", weeklyDinners[day]}} {
			occurrence := planning.Occurrence{
				Date: date, SlotName: entry.slot, Mode: "flexible", Quantity: "1",
				RecipeID: starterRecipeID(workspaceID, entry.mealKey), RecipeRevision: 1,
				RecipeName: mealNames[entry.mealKey], Reason: entry.reason,
			}
			if entry.leftoverFromDay >= 0 {
				occurrence.LeftoverSourceDate = today.AddDate(0, 0, entry.leftoverFromDay).Format(time.DateOnly)
				occurrence.LeftoverSourceSlot = "dinner"
			}
			draft.Occurrences = append(draft.Occurrences, occurrence)
		}
	}
	payload, err := json.Marshal(draft)
	if err != nil {
		return err
	}
	return planning.ReplacePlanTx(ctx, tx, workspaceID, 1, string(payload), now.UTC().Format(time.RFC3339Nano))
}

func installDemoStock(ctx context.Context, tx *sql.Tx, workspaceID string, now time.Time) error {
	repo := inventory.NewSQLiteRepository(tx)
	for _, item := range []struct {
		id, storage string
		grams       int64
	}{{"oats", "pantry", 440}, {"olive-oil", "pantry", 160}, {"kidney-beans", "pantry", 480}, {"brown-rice", "fridge", 310}, {"greek-yogurt", "fridge", 450}, {"walnuts", "pantry", 140}, {"salmon", "freezer", 170}} {
		event := inventory.Event{
			ID: "demo-stock-" + item.id, Kind: inventory.Purchase, ItemID: item.id,
			Amount: decimalx.KnownInt(item.grams), Unit: "g", Storage: item.storage,
			CreatedAt: now.Add(-24 * time.Hour),
		}
		if err := repo.Append(ctx, workspaceID, event); err != nil {
			return fmt.Errorf("install demo stock %s: %w", item.id, err)
		}
	}
	_, err := repo.(inventory.BatchRepository).PrepareBatch(ctx, workspaceID, "demo-previous-salad", "demo-salad-batch",
		starterRecipeID(workspaceID, chickpeas), 1, decimalx.KnownInt(1), "servings", nil)
	return err
}

func installDemoNutrition(ctx context.Context, tx *sql.Tx, clock schedule.Clock, workspaceID string, today time.Time) error {
	targets := nutrition.NewSQLiteTargetRepository(tx, clock)
	for _, goal := range []struct {
		id           string
		lower, upper int64
	}{
		{"energy_kcal", 1900, 2300}, {"protein", 80, 0}, {"fiber", 28, 0}, {"calcium", 1000, 0},
		{"iron", 8, 0}, {"potassium", 3000, 0}, {"sodium", 0, 2300}, {"vitamin_c", 75, 0}, {"vitamin_d", 15, 0},
	} {
		target := nutrition.Target{
			ID: "demo-target-" + goal.id, WorkspaceID: workspaceID, NutrientID: goal.id,
			Period: "local_day", Scope: "planned_day", Enforcement: "informational",
			Provenance: "Illustrative demo target", EffectiveFrom: today,
			Lower: decimalx.Unknown, Upper: decimalx.Unknown,
		}
		if goal.lower > 0 {
			target.Lower = decimalx.KnownInt(goal.lower)
		}
		if goal.upper > 0 {
			target.Upper = decimalx.KnownInt(goal.upper)
		}
		if _, err := targets.Create(ctx, target); err != nil {
			return err
		}
	}
	return nutrition.NewMealIntakeRepository(tx).Set(ctx, workspaceID, 1, nutrition.MealIntake{
		Date: today.Format(time.DateOnly), SlotName: "breakfast",
		RecipeID: starterRecipeID(workspaceID, yogurt), RecipeRevision: 1,
		Quantity: decimalx.KnownInt(1), RemainingQuantity: decimalx.KnownInt(0),
	})
}
