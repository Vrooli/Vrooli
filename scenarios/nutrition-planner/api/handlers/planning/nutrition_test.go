package planning

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/nutrition"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/routine"
	"nutrition-planner/internal/supplement"
	"nutrition-planner/internal/workspace"
)

func TestSwapReviewsWholeDayNutritionAndRejectsChangedTargetEvidence(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{workspace.Schema(), recipe.Schema(), internal.Schema(), nutrition.Schema(), catalog.Schema(), routine.Schema(), supplement.Schema()} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	clock := schedule.System()
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	ws, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Nutrition", OwnerSubject: workspace.LocalOwnerSubject})
	if err != nil {
		t.Fatal(err)
	}
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	repo := catalog.NewSQLiteRepository(db, clock)
	plans := internal.NewSQLiteRepository(db, clock)
	coverage := &nutrition.CoverageService{Recipes: recipes, Catalog: repo, Targets: nutrition.NewSQLiteTargetRepository(db, clock),
		Intakes: nutrition.NewSQLiteIntakeRepository(db, clock), MealIntakes: nutrition.NewMealIntakeRepository(db),
		Routines: routine.NewSQLiteRepository(db, clock), Supplements: supplement.NewSQLiteRepository(db, clock),
	}
	makeMeal := func(name string, protein int64) recipe.Recipe {
		t.Helper()
		data, err := repo.Create(ctx, catalog.Revision{WorkspaceID: ws.ID, ConceptID: name, Name: name, ServingQuantity: decimalx.KnownInt(100), ServingUnit: "g",
			Nutrients: []catalog.NutrientValue{{NutrientID: "protein", Amount: decimalx.KnownInt(protein), Unit: "g", Basis: decimalx.KnownInt(100), BasisUnit: "g", Evidence: catalog.EvidenceSource}},
		})
		if err != nil {
			t.Fatal(err)
		}
		r, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: ws.ID, Name: name, CanonicalYield: "1",
			Ingredients: []recipe.Ingredient{{Name: name, Amount: "100", Unit: "g", CatalogRevisionID: data.ID, CatalogRevision: 1}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	old, replacement := makeMeal("Potato", 4), makeMeal("Beans", 12)
	const date = "2027-01-01"
	planned := func(slot string) internal.Occurrence {
		return internal.Occurrence{Date: date, SlotName: slot, RecipeID: old.ID, RecipeName: old.Name, RecipeRevision: 1, Quantity: "1"}
	}
	draft, _ := json.Marshal(internal.Draft{Occurrences: []internal.Occurrence{planned("breakfast"), planned("lunch"), planned("dinner")}})
	if _, err := plans.Apply(ctx, ws.ID, 0, string(draft)); err != nil {
		t.Fatal(err)
	}
	handler := NewConnectHandler(workspaces, recipes, nil, plans, nil, nil, nil)
	handler.coverage = coverage
	previewReq := connect.NewRequest(&v1.PreviewSwapRequest{WorkspaceId: ws.ID, ExpectedRevision: 1, Date: date, SlotName: "dinner", ReplacementRecipeId: replacement.ID})
	preview, err := handler.PreviewSwap(ctx, previewReq)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Draft   json.RawMessage      `json:"draft"`
		Changes []dayNutritionImpact `json:"nutritionChanges"`
	}
	if err := json.Unmarshal([]byte(preview.Msg.PreviewJson), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Changes) != 1 || payload.Changes[0].Before.Nutrients[1].Known != "12" || payload.Changes[0].After.Nutrients[1].Known != "20" {
		t.Fatalf("swap nutrition did not include all three meals: %+v", payload.Changes)
	}
	_, err = coverage.Targets.Create(ctx, nutrition.Target{WorkspaceID: ws.ID, NutrientID: "protein", Lower: decimalx.KnownInt(10), Upper: decimalx.Unknown,
		Scope: "planned_day", Period: "local_day", Enforcement: "preferred", EffectiveFrom: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	apply := connect.NewRequest(&v1.ApplyPlanRequest{WorkspaceId: ws.ID, ExpectedRevision: 1, DraftJson: string(payload.Draft)})
	_, err = handler.ApplyPlan(ctx, apply)
	if connect.CodeOf(err) != connect.CodeAborted || !strings.Contains(err.Error(), "nutrition impact input changed") {
		t.Fatalf("old review applied after targets changed: %v", err)
	}
	preview, err = handler.PreviewSwap(ctx, previewReq)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(preview.Msg.PreviewJson), &payload); err != nil {
		t.Fatal(err)
	}
	apply.Msg.DraftJson = string(payload.Draft)
	if _, err := handler.ApplyPlan(ctx, apply); err != nil {
		t.Fatal(err)
	}
}
