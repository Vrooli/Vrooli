package nutrition

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
)

func TestPreparedIntakeExcludesGenericMealAndLocksMealEditsUntilUndo(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{Schema(), planning.Schema(), catalog.Schema(), recipe.Schema(), inventory.Schema()} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	clock := schedule.System()
	foods := catalog.NewSQLiteRepository(db, clock)
	food, err := foods.Create(ctx, catalog.Revision{WorkspaceID: "home", ConceptID: "tofu", Name: "Tofu", ServingQuantity: decimalx.KnownInt(100), ServingUnit: "g",
		Nutrients: []catalog.NutrientValue{{NutrientID: "protein", Amount: decimalx.KnownInt(12), Unit: "g", Basis: decimalx.KnownInt(100), BasisUnit: "g", Evidence: catalog.EvidenceSource}}})
	if err != nil {
		t.Fatal(err)
	}
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	meal, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: "home", Name: "Tofu bowl", CanonicalYield: "4", Ingredients: []recipe.Ingredient{{ID: "tofu", Name: "Tofu", Amount: "800", Unit: "g", CatalogRevisionID: food.ID, CatalogRevision: food.Revision}}})
	if err != nil {
		t.Fatal(err)
	}
	occurrence := planning.Occurrence{Date: "2026-11-30", SlotName: "dinner", RecipeID: meal.ID, RecipeName: meal.Name, RecipeRevision: meal.Revision, Quantity: "2"}
	encoded, err := json.Marshal(planning.Draft{Occurrences: []planning.Occurrence{occurrence}})
	if err != nil {
		t.Fatal(err)
	}
	plans := planning.NewSQLiteRepository(db, clock)
	planRevision, err := plans.Apply(ctx, "home", 0, string(encoded))
	if err != nil {
		t.Fatal(err)
	}
	batchID := "cook-session:planned.2026-11-30.64696e6e6572.active"
	stock := inventory.NewSQLiteRepository(db).(inventory.BatchRepository)
	if err := inventory.NewSQLiteRepository(db).Append(ctx, "home", inventory.Event{ID: "tofu-buy", LotID: "tofu-buy", Kind: inventory.Purchase, ItemID: "tofu", Amount: decimalx.KnownInt(1000), Unit: "g", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if _, err := stock.PrepareBatch(ctx, "home", "cook-1", batchID, meal.ID, meal.Revision, decimalx.KnownInt(4), "serving", []inventory.Event{{ItemID: "tofu", Amount: decimalx.KnownInt(800), Unit: "g"}}); err != nil {
		t.Fatal(err)
	}
	s := CoverageService{PreparedIntakes: inventory.NewPreparedIntakes(db), MealIntakes: NewMealIntakeRepository(db), Recipes: recipes,
		Catalog: foods, Intakes: NewSQLiteIntakeRepository(db)}
	generic := MealIntake{Date: occurrence.Date, SlotName: occurrence.SlotName, RecipeID: meal.ID, RecipeRevision: meal.Revision, Quantity: decimalx.KnownInt(1), RemainingQuantity: decimalx.KnownInt(0)}
	if err := s.MealIntakes.Set(ctx, "home", planRevision, generic); err != nil {
		t.Fatal(err)
	}
	input := inventory.PreparedIntakeInput{OperationID: "serve-1", Meal: occurrence.Key(), Recipe: occurrence.RecipeVersion(), PlanRevision: planRevision, BatchID: batchID, Quantity: decimalx.KnownInt(1)}
	if _, err := s.RecordPreparedIntake(ctx, "home", input); !errors.Is(err, ErrGenericIntakeOwnsMeal) {
		t.Fatalf("prepared intake overlapping a generic meal record error=%v", err)
	}
	if err := s.MealIntakes.Undo(ctx, "home", generic); err != nil {
		t.Fatal(err)
	}
	called := false
	if err := s.ChangeMealIntake(ctx, "home", generic, func(MealIntakeRepository) error { called = true; return nil }); err != nil || !called {
		t.Fatalf("meal update with no active prepared receipt: called=%v err=%v", called, err)
	}
	receipt, err := s.RecordPreparedIntake(ctx, "home", input)
	if err != nil || receipt.Kind != inventory.PreparedEaten || receipt.Intake == nil {
		t.Fatalf("prepared receipt=%+v err=%v", receipt, err)
	}
	prepared, err := s.read(ctx, "home").preparedMeal(receipt, "Recorded meal")
	if err != nil || len(prepared) != 1 || prepared[0].values["protein"].amount.String() != "24" {
		t.Fatalf("prepared meal contributors=%+v err=%v", prepared, err)
	}
	called = false
	if err := s.ChangeMealIntake(ctx, "home", generic, func(MealIntakeRepository) error { called = true; return nil }); !errors.Is(err, ErrPreparedIntakeOwnsMeal) || called {
		t.Fatalf("active prepared receipt did not protect its meal: called=%v err=%v", called, err)
	}
	grouped := activePreparedBySlot([]inventory.Event{receipt}, occurrence.Date)
	if len(grouped["dinner"]) != 1 || grouped["dinner"][0].ID != receipt.ID {
		t.Fatal("prepared intake was not grouped by its actual meal slot")
	}
	if _, err := s.PreparedIntakes.Undo(ctx, "home", "undo-serve-1", input.OperationID); err != nil {
		t.Fatal(err)
	}
	called = false
	if err := s.ChangeMealIntake(ctx, "home", generic, func(MealIntakeRepository) error { called = true; return nil }); err != nil || !called {
		t.Fatalf("meal update after prepared undo: called=%v err=%v", called, err)
	}
}

func TestMeasuredIngredientCombinesCompatibleExactEvidenceAndRejectsUnknownBasis(t *testing.T) {
	measured, unit := measuredIngredient([]inventory.Event{
		{Amount: decimalx.KnownInt(500), Unit: "g"},
		{Amount: decimalx.KnownInt(1), Unit: "kg"},
	})
	if measured.String() != "1500" || unit != "g" {
		t.Fatalf("compatible evidence total=%s %s", measured, unit)
	}
	for _, events := range [][]inventory.Event{
		nil,
		{{Amount: decimalx.Unknown, Unit: "g"}},
		{{Amount: decimalx.KnownInt(10), Unit: "g", AmountMode: inventory.AmountEstimated}},
		{{Amount: decimalx.KnownInt(10), Unit: "g"}, {Amount: decimalx.KnownInt(1), Unit: "each"}},
	} {
		amount, _ := measuredIngredient(events)
		if !amount.IsUnknown() {
			t.Errorf("incomplete or incompatible measured evidence returned %s", amount)
		}
	}
}
