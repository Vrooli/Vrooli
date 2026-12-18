package starter_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/nutrition"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/routine"
	"nutrition-planner/internal/starter"
	"nutrition-planner/internal/workspace"
)

func TestNutrientEvidenceReconcileKeepsSavedPlanOnPinnedRecipeRevision(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "nutrient-revision.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	for _, schema := range []string{
		workspace.Schema(), catalog.Schema(), recipe.Schema(), planning.Schema(),
		profile.Schema(), nutrition.Schema(), inventory.Schema(), routine.Schema(),
	} {
		if _, err := db.ExecContext(ctx, schema); err != nil {
			t.Fatal(err)
		}
	}
	clock := schedule.NewFake(time.Date(2026, time.December, 9, 12, 0, 0, 0, time.UTC))
	if _, err := starter.EnsureDemo(ctx, db, clock); err != nil {
		t.Fatal(err)
	}
	const workspaceID = starter.DemoWorkspaceID
	recipeRepo := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	var chili recipe.Recipe
	for _, item := range mustListRecipes(t, recipeRepo, workspaceID) {
		if item.Name == "Smoky bean chili" {
			chili = item
			break
		}
	}
	if chili.ID == "" {
		t.Fatal("demo chili recipe is missing")
	}

	plans := planning.NewSQLiteRepository(db, clock)
	planRevision, rawPlan, err := plans.Get(ctx, workspaceID)
	if err != nil {
		t.Fatal(err)
	}
	var week planning.Draft
	if err := json.Unmarshal([]byte(rawPlan), &week); err != nil {
		t.Fatal(err)
	}
	oldRecipeRevision := chili.Revision + 1
	found := false
	for i := range week.Occurrences {
		if week.Occurrences[i].RecipeID == chili.ID {
			week.Occurrences[i].RecipeRevision = oldRecipeRevision
			found = true
		}
	}
	if !found {
		t.Fatal("demo week does not contain smoky bean chili")
	}
	payload, err := json.Marshal(week)
	if err != nil {
		t.Fatal(err)
	}
	planRevision, err = plans.Apply(ctx, workspaceID, planRevision, string(payload))
	if err != nil {
		t.Fatal(err)
	}

	foods := catalog.NewSQLiteRepository(db, clock)
	currentFood, err := foods.Get(ctx, "nooch-food-"+workspaceID+"-iodized-salt", workspaceID, 15)
	if err != nil {
		t.Fatal(err)
	}
	priorFood := currentFood
	priorFood.Revision = 14
	for i := range priorFood.Nutrients {
		if priorFood.Nutrients[i].NutrientID == "iodine" {
			priorFood.Nutrients[i].Evidence = catalog.EvidenceSource
		}
	}
	if _, err := foods.Create(ctx, priorFood); err != nil {
		t.Fatal(err)
	}

	ingredients := append([]recipe.Ingredient(nil), chili.Ingredients...)
	for i := range ingredients {
		if ingredients[i].ID == "iodized-salt" {
			ingredients[i].CatalogRevision = 14
		}
	}
	if _, err := recipeRepo.Update(ctx, recipe.UpdateInput{
		WorkspaceID: workspaceID, ID: chili.ID, ExpectedRevision: chili.Revision,
		Name: chili.Name, Notes: chili.Notes, SourceURL: chili.SourceURL, SourceType: chili.SourceType,
		OriginalText: chili.OriginalText, CanonicalYield: chili.CanonicalYield, ServingUnit: chili.ServingUnit,
		Methods: chili.Methods, Groups: chili.Groups, RequiredAppliances: chili.RequiredAppliances,
		MealSlots: chili.MealSlots, AllergenEvidence: chili.AllergenEvidence, Ingredients: ingredients,
	}); err != nil {
		t.Fatal(err)
	}

	if err := starter.ReconcileNutrientEvidence(ctx, db); err != nil {
		t.Fatal(err)
	}
	latest, err := recipeRepo.Get(ctx, chili.ID, workspaceID)
	if err != nil {
		t.Fatal(err)
	}
	if latest.Revision != chili.Revision+2 {
		t.Fatalf("recipe latest revision=%d, want reconciled revision %d", latest.Revision, chili.Revision+2)
	}
	currentPinFound := false
	for _, ingredient := range latest.Ingredients {
		if ingredient.ID == "iodized-salt" {
			currentPinFound = ingredient.CatalogRevision == 15
		}
	}
	if !currentPinFound {
		t.Fatalf("reconciled chili does not pin current food evidence revision 15: %+v", latest.Ingredients)
	}
	oldRevision, err := recipeRepo.GetRevision(ctx, chili.ID, workspaceID, oldRecipeRevision)
	if err != nil {
		t.Fatal(err)
	}
	oldPinFound := false
	for _, ingredient := range oldRevision.Ingredients {
		if ingredient.ID == "iodized-salt" {
			oldPinFound = ingredient.CatalogRevision == 14
		}
	}
	if !oldPinFound {
		t.Fatalf("prior immutable chili revision should retain food revision 14: %+v", oldRevision.Ingredients)
	}

	finalPlanRevision, finalRawPlan, err := plans.Get(ctx, workspaceID)
	if err != nil {
		t.Fatal(err)
	}
	if finalPlanRevision != planRevision {
		t.Fatalf("nutrient evidence migration changed saved plan revision: %d -> %d", planRevision, finalPlanRevision)
	}
	var finalWeek planning.Draft
	if err := json.Unmarshal([]byte(finalRawPlan), &finalWeek); err != nil {
		t.Fatal(err)
	}
	for _, occurrence := range finalWeek.Occurrences {
		if occurrence.RecipeID == chili.ID && occurrence.RecipeRevision != oldRecipeRevision {
			t.Fatalf("saved demo week moved from pinned chili revision %d to %d", oldRecipeRevision, occurrence.RecipeRevision)
		}
	}
}

func mustListRecipes(t *testing.T, repo recipe.Service, workspaceID string) []recipe.Recipe {
	t.Helper()
	items, err := repo.List(context.Background(), workspaceID)
	if err != nil {
		t.Fatal(err)
	}
	return items
}
