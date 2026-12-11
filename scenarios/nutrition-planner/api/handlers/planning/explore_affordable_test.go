package planning

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	_ "modernc.org/sqlite"
	"nutrition-planner/internal/cost"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/money"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
)

type explorePriceReader struct{ observations []cost.Observation }

func (r *explorePriceReader) Create(context.Context, cost.Observation) (cost.Observation, error) {
	panic("unexpected price write")
}

func (r *explorePriceReader) List(_ context.Context, workspaceID, itemID string) ([]cost.Observation, error) {
	var result []cost.Observation
	for _, observation := range r.observations {
		if observation.WorkspaceID == workspaceID && (itemID == "" || observation.ItemID == itemID) {
			result = append(result, observation)
		}
	}
	return result, nil
}

// [REQ:EXPL-002]
func TestExploreAffordableReasonRequiresFullCurrentPricingAndACompatiblePlannedNeed(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(recipe.Schema()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, schedule.System()))
	existing, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: "w1", Name: "Planned bean bowl", CanonicalYield: "2", ServingUnit: "bowls", Groups: []string{"plant"}, Ingredients: []recipe.Ingredient{{ID: "beans", Name: "Beans", Amount: "100", Unit: "g"}}, Methods: []recipe.Method{{ID: "assemble", Name: "Assemble", PreparationMode: "assembly", Steps: []recipe.MethodStep{{ID: "serve", Inputs: []string{"beans"}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	candidateRecipe, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: "w1", Name: "Bean and rice bowl", CanonicalYield: "2", ServingUnit: "bowls", Groups: []string{"plant"}, Ingredients: []recipe.Ingredient{{ID: "beans", Name: "Beans", Amount: "100", Unit: "g"}, {ID: "rice", Name: "Rice", Amount: "100", Unit: "g"}}, Methods: []recipe.Method{{ID: "assemble", Name: "Assemble", PreparationMode: "assembly", Steps: []recipe.MethodStep{{ID: "serve", Inputs: []string{"beans", "rice"}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)
	price, _ := money.New(100, "USD", 2)
	observations := []cost.Observation{
		{ID: "beans-price", WorkspaceID: "w1", ItemID: "beans", PackageAmount: decimalx.KnownInt(100), PackageUnit: "g", Price: price, ObservedAt: now.Add(-time.Hour), ValidThrough: now.Add(24 * time.Hour), Available: true, Source: "reviewed fixture"},
		{ID: "rice-price", WorkspaceID: "w1", ItemID: "rice", PackageAmount: decimalx.KnownInt(100), PackageUnit: "g", Price: price, ObservedAt: now.Add(-time.Hour), ValidThrough: now.Add(24 * time.Hour), Available: true, Source: "reviewed fixture"},
	}
	week, err := json.Marshal(internal.Draft{Occurrences: []internal.Occurrence{{Date: "2026-10-05", SlotName: "lunch", RecipeID: existing.ID, RecipeRevision: existing.Revision, RecipeName: existing.Name, Quantity: "1"}}})
	if err != nil {
		t.Fatal(err)
	}
	candidate := &v1.ExploreRecipeCandidate{RecipeId: candidateRecipe.ID, RecipeRevision: candidateRecipe.Revision}
	candidateModels := map[string]recipe.Recipe{recipeRevisionKey(candidateRecipe.ID, candidateRecipe.Revision): candidateRecipe}
	handler := &connectHandler{recipes: recipes}
	reader := &explorePriceReader{observations: observations}
	if err := handler.addAffordableExploreReasons(ctx, "w1", "2026-10-08", string(week), 1, []*v1.ExploreRecipeCandidate{candidate}, candidateModels, reader, now); err != nil {
		t.Fatal(err)
	}
	if len(candidate.FitReasons) != 1 || candidate.FitReasons[0].Code != "affordable_addition" || !strings.Contains(candidate.FitReasons[0].Message, "Beans") || !strings.Contains(candidate.FitReasons[0].Message, "every recipe ingredient") || !strings.Contains(candidate.FitReasons[0].Message, "stock sufficiency are not included") {
		t.Fatalf("expected complete modeled pricing and compatible need disclosure, got %+v", candidate.FitReasons)
	}
	candidate.FitReasons = nil
	reader.observations = observations[:1]
	if err := handler.addAffordableExploreReasons(ctx, "w1", "2026-10-08", string(week), 1, []*v1.ExploreRecipeCandidate{candidate}, candidateModels, reader, now); err != nil {
		t.Fatal(err)
	}
	if len(candidate.FitReasons) != 0 {
		t.Fatalf("partial price coverage must not earn the affordable section: %+v", candidate.FitReasons)
	}
	candidate.FitReasons = nil
	emptyWeek, _ := json.Marshal(internal.Draft{Occurrences: []internal.Occurrence{{Date: "2026-10-05", SlotName: "lunch", RecipeID: "unpriced-plan-meal", RecipeRevision: 1}}})
	if err := handler.addAffordableExploreReasons(ctx, "w1", "2026-10-08", string(emptyWeek), 1, []*v1.ExploreRecipeCandidate{candidate}, candidateModels, reader, now); err != nil {
		t.Fatal(err)
	}
	if len(candidate.FitReasons) != 0 {
		t.Fatalf("unavailable pinned plan ingredients must not imply reuse: %+v", candidate.FitReasons)
	}
}
