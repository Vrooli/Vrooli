package planning

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	planningconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning/planning_v1connect"
	recipev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/recipe"
	recipeconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/recipe/recipe_v1connect"
	recipehandler "nutrition-planner/handlers/recipe"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/workspace"
)

func TestScaledBatchUsesReviewedMethodCapacity(t *testing.T) {
	for _, tc := range []struct {
		name, limit, consumerAmount string
		hasCookware, wantBatch      bool
	}{
		{"reviewed four-serving stovetop run", "4", "2", true, true},
		{"no reviewed scale-up", "", "2", true, false},
		{"above the reviewed limit", "4", "2.1", true, false},
		{"missing required skillet", "4", "2", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			db, err := sql.Open("sqlite", ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			db.SetMaxOpenConns(1)
			for _, schema := range []string{workspace.Schema(), recipe.Schema(), profile.Schema(), internal.Schema()} {
				if _, err := db.Exec(schema); err != nil {
					t.Fatal(err)
				}
			}
			clock := schedule.System()
			workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
			owner, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Batch evidence", OwnerSubject: workspace.LocalOwnerSubject})
			if err != nil {
				t.Fatal(err)
			}
			profiles := profile.NewService(profile.NewSQLiteRepository(db, clock))
			kitchen := profile.ApplyInput{WorkspaceID: owner.ID, Appliances: []string{"stove"}}
			if tc.hasCookware {
				kitchen.Cookware = []string{"skillet"}
			}
			if _, err := profiles.Apply(ctx, kitchen); err != nil {
				t.Fatal(err)
			}
			recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
			plans := internal.NewSQLiteRepository(db, clock)
			routes := http.NewServeMux()
			routes.Handle(planningconnect.NewPlanningServiceHandler(NewConnectHandler(workspaces, recipes, profiles, plans, nil, nil, nil)))
			routes.Handle(recipeconnect.NewRecipeServiceHandler(recipehandler.NewConnectHandler(recipes, workspaces, nil)))
			server := httptest.NewServer(routes)
			defer server.Close()
			planner := planningconnect.NewPlanningServiceClient(server.Client(), server.URL)
			library := recipeconnect.NewRecipeServiceClient(server.Client(), server.URL)

			zero, rice, prep, tofu, finish, reheat := int32(0), int32(15), int32(5), int32(6), int32(4), int32(2)
			recipeRequest := &recipev1.CreateRecipeRequest{
				WorkspaceId: owner.ID, Name: "Sesame tofu bowl", CanonicalYield: "2", ServingUnit: "serving",
				Ingredients: []*recipev1.RecipeIngredient{
					{Id: "tofu", Name: "Firm tofu", Amount: "400", Unit: "g"},
					{Id: "broccoli", Name: "Broccoli", Amount: "1", Unit: "head"},
					{Id: "rice", Name: "Dry rice", Amount: "150", Unit: "g"},
					{Id: "soy", Name: "Soy sauce", Amount: "2", Unit: "tbsp"},
					{Id: "oil", Name: "Cooking oil", Amount: "1", Unit: "tbsp"},
					{Id: "seeds", Name: "Sesame seeds", Amount: "1", Unit: "tbsp"},
				},
				Methods: []*recipev1.RecipeMethod{
					// A quicker alternate can serve two, but has no evidence for a four-serving run.
					{Id: "alternate", Name: "Small skillet", PreparationMode: "cooking", RequiredAppliances: []string{"stove"}, Batchable: true, ReheatMinutes: &reheat,
						Steps: []*recipev1.RecipeStep{{Id: "serve", Instruction: "Cook and serve", ActiveMinutes: &prep, PassiveMinutes: &zero}}},
					{Id: "stovetop", Name: "Stovetop", PreparationMode: "cooking", RequiredAppliances: []string{"stove"},
						RequiredCookware: []string{"skillet"}, Batchable: true, ReheatMinutes: &reheat, MaxBatchServings: tc.limit,
						Steps: []*recipev1.RecipeStep{
							{Id: "rice", Title: "Cook rice", Instruction: "Cook rice", Inputs: []string{"rice"}, Outputs: []string{"cooked rice"}, ActiveMinutes: &zero, PassiveMinutes: &rice},
							{Id: "prep", Title: "Prep tofu and broccoli", Instruction: "Prep tofu and broccoli", Inputs: []string{"tofu", "broccoli"}, Outputs: []string{"prepared tofu", "florets"}, ActiveMinutes: &prep, PassiveMinutes: &zero},
							{Id: "tofu", Title: "Cook tofu", Instruction: "Cook tofu", DependsOn: []string{"prep"}, Inputs: []string{"prepared tofu", "oil"}, Outputs: []string{"cooked tofu"}, ActiveMinutes: &tofu, PassiveMinutes: &zero},
							{Id: "finish", Title: "Finish and serve", Instruction: "Finish and serve", DependsOn: []string{"rice", "tofu"}, Inputs: []string{"cooked rice", "cooked tofu", "florets", "soy", "seeds"}, ActiveMinutes: &finish, PassiveMinutes: &zero},
						}},
				},
			}
			created, err := library.CreateRecipe(ctx, connect.NewRequest(recipeRequest))
			if err != nil {
				t.Fatal(err)
			}
			item := created.Msg.Recipe
			if item.CanonicalYield != "2" || item.Ingredients[0].Amount != "400" || item.Methods[1].MaxBatchServings != tc.limit {
				t.Fatalf("saved recipe lost its basis or method evidence: %v", item)
			}
			const source, consumer = "2026-11-30", "2026-12-01"
			generated, err := planner.GeneratePlan(ctx, connect.NewRequest(&v1.GeneratePlanRequest{WorkspaceId: owner.ID, MealSlots: []*v1.MealSlot{
				{Date: source, SlotName: "dinner", Mode: "flexible", Quantity: "2"},
				{Date: consumer, SlotName: "lunch", Mode: "flexible", Quantity: tc.consumerAmount},
			}}))
			if err != nil {
				t.Fatal(err)
			}
			var draft draftWithPrep
			if err := json.Unmarshal([]byte(generated.Msg.DraftJson), &draft); err != nil {
				t.Fatal(err)
			}
			if len(draft.Occurrences) != 2 || (draft.Occurrences[1].LeftoverSourceDate == source) != tc.wantBatch {
				t.Fatalf("generated plan linked without the right method evidence: %+v", draft)
			}
			if draft.PrepHandoff != nil {
				t.Fatal("an unsaved draft must not offer a Planner handoff")
			}
			raw := generated.Msg.DraftJson
			if !tc.wantBatch {
				if len(draft.Prep.Days[1].Meals[0].ReuseOptions) != 0 {
					t.Fatalf("reuse option contradicts batch eligibility: %+v", draft.Prep)
				}
				draft.Occurrences[1].LeftoverSourceDate, draft.Occurrences[1].LeftoverSourceSlot = source, "dinner"
				encoded, err := json.Marshal(draft.Draft)
				if err != nil {
					t.Fatal(err)
				}
				raw = string(encoded)
			}
			applied, err := planner.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{WorkspaceId: owner.ID, ExpectedRevision: 0, DraftJson: raw}))
			if !tc.wantBatch {
				if connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "in one run") {
					t.Fatalf("forced unsupported batch: %v", err)
				}
				if revision, _, err := plans.Get(ctx, owner.ID); err != nil || revision != 0 {
					t.Fatalf("rejected batch changed the saved plan: revision %d, %v", revision, err)
				}
				return
			}
			if err != nil || applied.Msg.Revision != 1 {
				t.Fatalf("apply four planned portions: %v, %v", applied, err)
			}
			reopened, err := planner.GetPlan(ctx, connect.NewRequest(&v1.GetPlanRequest{WorkspaceId: owner.ID, FromDate: source, ToDate: consumer}))
			if err != nil {
				t.Fatal(err)
			}
			var saved draftWithPrep
			if err := json.Unmarshal([]byte(reopened.Msg.DraftJson), &saved); err != nil {
				t.Fatal(err)
			}
			dinner, lunch := saved.Prep.Days[0], saved.Prep.Days[1]
			if saved.Occurrences[0].Quantity != "2" || saved.Occurrences[1].Quantity != "2" ||
				dinner.Meals[0].BatchYield != "4" || dinner.Meals[0].MethodID != "stovetop" ||
				lunch.Meals[0].LeftoverFrom == nil || lunch.Meals[0].LeftoverFrom.Date != source || lunch.Meals[0].MethodID != "stovetop" ||
				len(dinner.Tasks) != 6 || dinner.ActiveMinutes != 18 || lunch.ActiveMinutes != 2 {
				t.Fatalf("saved plan lost its reservations or treated the scale as extra runs: %+v", saved)
			}
			handoff := saved.PrepHandoff
			if handoff == nil || handoff.Sequence < 1 || handoff.Revision != "workspace-1.plan-1.profile-1" ||
				handoff.ValidatedAt.IsZero() || handoff.ValidUntil.Sub(handoff.ValidatedAt) != 30*24*time.Hour ||
				len(handoff.Meals) != 1 || handoff.Meals[0].Date != source || handoff.Meals[0].ActiveMinutes != 18 ||
				handoff.Meals[0].SlotName != "dinner" || !strings.HasPrefix(handoff.Meals[0].ObjectID, "prep-") {
				t.Fatalf("saved batch lost its active-only Planner handoff: %+v", handoff)
			}
			reread, err := planner.GetPlan(ctx, connect.NewRequest(&v1.GetPlanRequest{WorkspaceId: owner.ID, FromDate: source, ToDate: source}))
			if err != nil {
				t.Fatal(err)
			}
			var same draftWithPrep
			if err := json.Unmarshal([]byte(reread.Msg.DraftJson), &same); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(handoff, same.PrepHandoff) {
				t.Fatalf("same saved revision changed across reads: %+v / %+v", handoff, same.PrepHandoff)
			}
			if _, err := profiles.Apply(ctx, kitchen); err != nil {
				t.Fatal(err)
			}
			reread, err = planner.GetPlan(ctx, connect.NewRequest(&v1.GetPlanRequest{WorkspaceId: owner.ID, FromDate: source, ToDate: source}))
			if err != nil {
				t.Fatal(err)
			}
			var revised draftWithPrep
			if err := json.Unmarshal([]byte(reread.Msg.DraftJson), &revised); err != nil {
				t.Fatal(err)
			}
			next := revised.PrepHandoff
			if next == nil || next.Sequence != handoff.Sequence+1 || next.Revision != "workspace-1.plan-1.profile-2" ||
				handoff.Meals[0] != next.Meals[0] || next.ValidatedAt.Before(handoff.ValidatedAt) ||
				reread.Msg.CurrentRevision != 1 {
				t.Fatalf("profile edit failed to advance the existing handoff: %+v", next)
			}
			shopping, err := planner.GetShoppingPreview(ctx, connect.NewRequest(&v1.GetShoppingPreviewRequest{WorkspaceId: owner.ID, ExpectedRevision: 1, FromDate: source, ToDate: source}))
			if err != nil {
				t.Fatal(err)
			}
			for _, line := range shopping.Msg.Lines {
				if line.Key == "ingredient:tofu" && line.Need == "800 g" {
					return
				}
			}
			t.Fatalf("source-date shopping did not scale the canonical tofu quantity: %v", shopping.Msg.Lines)
		})
	}
}

func TestPrepPlanPersistsAndShopsForLeftoversOnTheSourceDate(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{workspace.Schema(), recipe.Schema(), internal.Schema()} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	clock := schedule.System()
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	owner, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Test", OwnerSubject: workspace.LocalOwnerSubject})
	if err != nil {
		t.Fatal(err)
	}
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	active, passive, reheat := int32(7), int32(0), int32(1)
	item, err := recipes.Create(ctx, recipe.CreateInput{
		WorkspaceID: owner.ID, Name: "Bean salad", CanonicalYield: "2", ServingUnit: "bowls",
		Ingredients: []recipe.Ingredient{{ID: "beans", Name: "Beans", Amount: "400", Unit: "g"}},
		Methods: []recipe.Method{{
			ID: "assembly", Name: "Cold assembly", PreparationMode: "assembly", Batchable: true, ReheatMinutes: &reheat,
			Steps: []recipe.MethodStep{
				{ID: "mix", Instruction: "Mix beans", Inputs: []string{"beans"}, Outputs: []string{"mixed"}, ActiveMinutes: &active, PassiveMinutes: &passive},
				{ID: "serve", Instruction: "Serve", Inputs: []string{"mixed"}, ActiveMinutes: &passive, PassiveMinutes: &passive},
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	plans := internal.NewSQLiteRepository(db, clock)
	h := NewConnectHandler(workspaces, recipes, nil, plans, nil, nil, nil)
	const source, consumer = "2026-11-30", "2026-12-02"
	draft, err := h.GeneratePlan(ctx, connect.NewRequest(&v1.GeneratePlanRequest{WorkspaceId: owner.ID, Dates: []string{source, consumer}}))
	if err != nil {
		t.Fatal(err)
	}
	var generated draftWithPrep
	if err := json.Unmarshal([]byte(draft.Msg.DraftJson), &generated); err != nil {
		t.Fatal(err)
	}
	if len(generated.Occurrences) != 2 || generated.Occurrences[1].LeftoverSourceDate != source || generated.Prep.SavingsMinutes != 7 {
		t.Fatalf("generated preview didn't link or calculate the batch: %+v", generated)
	}
	req := connect.NewRequest(&v1.ApplyPlanRequest{WorkspaceId: owner.ID, ExpectedRevision: 0, DraftJson: draft.Msg.DraftJson})
	for range 2 {
		applied, err := h.ApplyPlan(ctx, req)
		if err != nil || applied.Msg.Revision != 1 {
			t.Fatalf("same apply must persist one revision: %v, %v", applied, err)
		}
	}
	read, err := h.GetPlan(ctx, connect.NewRequest(&v1.GetPlanRequest{WorkspaceId: owner.ID, FromDate: consumer, ToDate: consumer}))
	if err != nil {
		t.Fatal(err)
	}
	var saved draftWithPrep
	if err := json.Unmarshal([]byte(read.Msg.DraftJson), &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Occurrences) != 1 || saved.Occurrences[0].RecipeID != item.ID || saved.Prep.Days[0].Meals[0].LeftoverFrom.Date != source {
		t.Fatalf("saved read lost the cross-range source: %+v", saved)
	}
	if saved.PrepHandoff != nil {
		t.Fatal("a serving of already planned leftovers must not create a fresh preparation handoff")
	}
	read, err = h.GetPlan(ctx, connect.NewRequest(&v1.GetPlanRequest{WorkspaceId: owner.ID, FromDate: source, ToDate: source}))
	if err != nil {
		t.Fatal(err)
	}
	var beforeSwap draftWithPrep
	if err := json.Unmarshal([]byte(read.Msg.DraftJson), &beforeSwap); err != nil {
		t.Fatal(err)
	}
	if beforeSwap.PrepHandoff == nil || len(beforeSwap.PrepHandoff.Meals) != 1 {
		t.Fatalf("source meal should supply one prep handoff: %+v", beforeSwap.PrepHandoff)
	}
	for _, date := range []string{source, consumer} {
		lines, err := h.GetShoppingPreview(ctx, connect.NewRequest(&v1.GetShoppingPreviewRequest{WorkspaceId: owner.ID, ExpectedRevision: 1, FromDate: date, ToDate: date}))
		if err != nil {
			t.Fatal(err)
		}
		if date == source && (len(lines.Msg.Lines) != 1 || lines.Msg.Lines[0].Need != "400 g") {
			t.Fatalf("source date should shop once for both servings: %+v", lines.Msg.Lines)
		}
		if date == consumer && len(lines.Msg.Lines) != 0 {
			t.Fatalf("consumer date must not add raw ingredients: %+v", lines.Msg.Lines)
		}
	}
	replacement, err := recipes.Create(ctx, recipe.CreateInput{
		WorkspaceID: owner.ID, Name: "Citrus salad", CanonicalYield: "2",
		Methods: []recipe.Method{{ID: "assembly", Name: "Assembly", PreparationMode: "assembly",
			Steps: []recipe.MethodStep{{ID: "mix", Instruction: "Mix", ActiveMinutes: &reheat, PassiveMinutes: &passive}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	swap, err := h.PreviewSwap(ctx, connect.NewRequest(&v1.PreviewSwapRequest{
		WorkspaceId: owner.ID, ExpectedRevision: 1, Date: source, SlotName: "dinner", ReplacementRecipeId: replacement.ID,
	}))
	if err != nil {
		t.Fatal(err)
	}
	var review struct {
		internal.SwapPreview
		PrepChanges []prepDayImpact
	}
	if err := json.Unmarshal([]byte(swap.Msg.PreviewJson), &review); err != nil {
		t.Fatal(err)
	}
	if len(review.PrepChanges) != 2 || review.PrepChanges[0].Before.ActiveMinutes != 10 ||
		review.PrepChanges[0].After.ActiveMinutes != 3 || review.PrepChanges[1].After.ActiveMinutes != 9 {
		t.Fatalf("swap effects must include source and later prep: %+v", review.PrepChanges)
	}
	payload, err := json.Marshal(review.Draft)
	if err != nil {
		t.Fatal(err)
	}
	applied, err := h.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{WorkspaceId: owner.ID, ExpectedRevision: 1, DraftJson: string(payload)}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(applied.Msg.PlanJson, "prep-impact:") {
		t.Fatalf("accepted plan retained preview-only inputs: %s", applied.Msg.PlanJson)
	}
	after, err := h.GetPlan(ctx, connect.NewRequest(&v1.GetPlanRequest{WorkspaceId: owner.ID, FromDate: source, ToDate: consumer}))
	if err != nil || strings.Contains(after.Msg.DraftJson, "prep-impact:") {
		t.Fatalf("reopened plan retained obsolete preview inputs: %v, %v", after, err)
	}
	var afterSwap draftWithPrep
	if err := json.Unmarshal([]byte(after.Msg.DraftJson), &afterSwap); err != nil {
		t.Fatal(err)
	}
	oldSnap, newSnap := beforeSwap.PrepHandoff, afterSwap.PrepHandoff
	if newSnap == nil || len(newSnap.Meals) != 2 || newSnap.Sequence <= oldSnap.Sequence || newSnap.Revision == oldSnap.Revision ||
		newSnap.Meals[0].ObjectID != oldSnap.Meals[0].ObjectID ||
		oldSnap.Meals[0].ActiveMinutes != 10 || newSnap.Meals[0].ActiveMinutes != 3 {
		t.Fatalf("saved swap should change the prep estimate without changing its occurrence identity: %+v -> %+v", oldSnap, newSnap)
	}
}
