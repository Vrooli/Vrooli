package portability

import (
	"context"
	"testing"
	"time"

	"github.com/vrooli/api-core/schedule"
	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/nutrition"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/supplement"
)

func TestWorkspaceTransferRemapsPinnedFoodAndMealIntake(t *testing.T) {
	ctx := context.Background()
	db := restoreDB(t)
	clock := schedule.System()
	catalogRepo := catalog.NewSQLiteRepository(db, clock)
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))

	createCatalog := func(id, workspace string, protein int64) catalog.Revision {
		t.Helper()
		item, err := catalogRepo.Create(ctx, catalog.Revision{ID: id, WorkspaceID: workspace, ConceptID: id,
			Name: "Beans", ServingQuantity: decimalx.KnownInt(100), ServingUnit: "g",
			Nutrients: []catalog.NutrientValue{{NutrientID: "protein", Amount: decimalx.KnownInt(protein), Unit: "g", Basis: decimalx.KnownInt(100), BasisUnit: "g", Evidence: catalog.EvidenceLabel}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	prior := createCatalog("previous", "w1", 3)
	incoming := createCatalog("shared", "source", 10)
	srcRecipe, err := recipes.Create(ctx, recipe.CreateInput{ID: "recipe", WorkspaceID: "source", Name: "Beans", CanonicalYield: "1",
		Ingredients: []recipe.Ingredient{{ID: "b", Name: "Beans", Amount: "100", Unit: "g", CatalogRevisionID: incoming.ID, CatalogRevision: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	logged := nutrition.MealIntake{Date: "2026-11-30", SlotName: "dinner", RecipeID: srcRecipe.ID, RecipeRevision: 1, Quantity: decimalx.KnownInt(2), RemainingQuantity: decimalx.KnownInt(1)}
	fixed := supplement.Schedule{ID: "fixed", Revision: 1, WorkspaceID: "source", ProductRevisionID: "catalog:shared:1", Dose: decimalx.KnownInt(100), DoseUnit: "g",
		Weekdays: []int{1}, StartDate: "2026-11-30", Confirmed: true, CreatedAt: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)}
	content, err := Workspace(WorkspaceSnapshot{ID: "source", Revision: 1, Recipes: []recipe.Recipe{srcRecipe}, CatalogRevisions: []catalog.Revision{incoming},
		MealIntakes: []nutrition.MealIntake{logged}, SupplementSchedules: []supplement.Schedule{fixed}})
	if err != nil {
		t.Fatal(err)
	}
	input, err := ImportWorkspace(content)
	if err != nil {
		t.Fatal(err)
	}
	restorer := NewSQLiteRestorer(db, clock)
	result, err := restorer.ApplyWorkspace(ctx, "w1", 3, "bring-nutrients", input)
	if err != nil {
		t.Fatal(err)
	}
	dstRecipes, err := recipes.List(ctx, "w1")
	if err != nil || len(dstRecipes) != 1 || dstRecipes[0].ID == srcRecipe.ID {
		t.Fatalf("restored recipes = %+v (%v)", dstRecipes, err)
	}
	ingredient := dstRecipes[0].Ingredients[0]
	if ingredient.CatalogRevisionID == incoming.ID || ingredient.CatalogRevision != 1 {
		t.Fatalf("restored ingredient pin = %#v", ingredient)
	}
	s := nutrition.CoverageService{Recipes: recipes, Catalog: catalogRepo}
	coverage, err := s.RecipeCoverage(ctx, "w1", dstRecipes[0].ID, 1, decimalx.KnownInt(1))
	if err != nil || coverage.Nutrients[1].Known != "10" {
		t.Fatalf("restored recipe nutrition = %#v (%v)", coverage.Nutrients, err)
	}
	rows, err := nutrition.NewMealIntakeRepository(db).List(ctx, "w1", logged.Date, logged.Date)
	if err != nil || len(rows) != 1 || rows[0].RecipeID != dstRecipes[0].ID || rows[0].RemainingQuantity.String() != "1" {
		t.Fatalf("restored meal intakes = %+v (%v)", rows, err)
	}
	schedules, err := supplement.NewSQLiteRepository(db, clock).List(ctx, "w1")
	if err != nil || len(schedules) != 1 || schedules[0].ProductRevisionID != "catalog:"+ingredient.CatalogRevisionID+":1" {
		t.Fatalf("restored supplements = %+v (%v)", schedules, err)
	}
	if _, err := restorer.RecoverRestoreCheckpoint(ctx, "w1", result.CheckpointID, result.WorkspaceRevision, "recover-foods"); err != nil {
		t.Fatal(err)
	}
	catalogRows, err := catalogRepo.List(ctx, "w1")
	if err != nil || len(catalogRows) != 1 || catalogRows[0].ID != prior.ID {
		t.Fatalf("recovered food = %+v (%v)", catalogRows, err)
	}
	rows, err = nutrition.NewMealIntakeRepository(db).List(ctx, "w1", logged.Date, logged.Date)
	if err != nil || len(rows) != 0 {
		t.Fatalf("recovered intake = %+v (%v)", rows, err)
	}
}
