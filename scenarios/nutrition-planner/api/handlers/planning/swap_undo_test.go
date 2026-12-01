package planning

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	planningconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning/planning_v1connect"
	_ "modernc.org/sqlite"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/cooking"
	"nutrition-planner/internal/cost"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/eligibility"
	"nutrition-planner/internal/feedback"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/nutrition"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/routine"
	"nutrition-planner/internal/shopping"
	"nutrition-planner/internal/supplement"
	"nutrition-planner/internal/workspace"
)

func TestPreviewSwapNeedsAnEligibleFreshMethodForALockedDependent(t *testing.T) {
	f := newPickupFixture(t)
	recipes := recipe.NewService(recipe.NewSQLiteRepository(f.db, schedule.System()))
	stovetop, err := recipes.Create(f.ctx, recipe.CreateInput{WorkspaceID: f.workspaceID, Name: "Stovetop bowl",
		Methods: []recipe.Method{{ID: "stovetop", Name: "Cook", PreparationMode: "cooking", RequiredAppliances: []string{"stove"}}},
	})
	require.NoError(t, err)
	const monday, tuesday = "2026-10-05", "2026-10-06"
	for _, tc := range []struct {
		name string
		meal recipe.Recipe
		code connect.Code
	}{
		{name: "missing required appliance", meal: stovetop, code: connect.CodeFailedPrecondition},
		{name: "ready to eat", meal: f.recipe},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := internal.Occurrence{Date: monday, SlotName: "dinner", RecipeID: tc.meal.ID, RecipeRevision: tc.meal.Revision, RecipeName: tc.meal.Name, Quantity: "2"}
			lunch := source
			lunch.Date, lunch.SlotName, lunch.Locked = tuesday, "lunch", true
			lunch.LeftoverSourceDate, lunch.LeftoverSourceSlot = monday, "dinner"
			raw, err := json.Marshal(internal.Draft{Occurrences: []internal.Occurrence{source, lunch}})
			require.NoError(t, err)
			f.revision, err = f.plans.Apply(f.ctx, f.workspaceID, f.revision, string(raw))
			require.NoError(t, err)
			replacement, err := recipes.Create(f.ctx, recipe.CreateInput{WorkspaceID: f.workspaceID, Name: "Toast"})
			require.NoError(t, err)
			reply, err := f.client.PreviewSwap(f.ctx, connect.NewRequest(&v1.PreviewSwapRequest{
				WorkspaceId: f.workspaceID, ExpectedRevision: f.revision, Date: monday, SlotName: "dinner", ReplacementRecipeId: replacement.ID,
			}))
			if tc.code != 0 {
				require.Equal(t, tc.code, connect.CodeOf(err), "%v", err)
				require.ErrorContains(t, err, "cannot be verified for fresh cooking")
				return
			}
			require.NoError(t, err)
			var preview internal.SwapPreview
			require.NoError(t, json.Unmarshal([]byte(reply.Msg.PreviewJson), &preview))
			require.Len(t, preview.LeftoverChanges, 1)
			require.True(t, preview.LeftoverChanges[0].Locked && preview.LeftoverChanges[0].FreshCooking)
			lunch.LeftoverSourceDate, lunch.LeftoverSourceSlot = "", ""
			require.Equal(t, lunch, draftOccurrenceForTest(preview.Draft, tuesday, "lunch"))
		})
	}
}

func TestReviewedDependentSwapAndUndoFencePreserveUnrelatedPlan(t *testing.T) {
	ctx := context.Background()
	clock := schedule.NewFake(time.Date(2026, 11, 30, 16, 0, 0, 0, time.UTC))
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	for _, schema := range []string{
		workspace.Schema(), recipe.Schema(), internal.Schema(), profile.Schema(), shopping.Schema(), cooking.Schema(),
		inventory.Schema(), cost.Schema(), feedback.Schema(), nutrition.Schema(), catalog.Schema(), routine.Schema(), supplement.Schema(),
	} {
		_, err := db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	w, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Scoped meal choices", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)
	other, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Other plan", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	item := func(name, ingredient string) recipe.Recipe {
		t.Helper()
		saved, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: w.ID, Name: name, CanonicalYield: "2", ServingUnit: "serving",
			Ingredients: []recipe.Ingredient{{ID: ingredient, Name: ingredient, Amount: "400", Unit: "g"}},
			Methods:     []recipe.Method{{ID: "serve", Name: "Serve", PreparationMode: eligibility.PreparationReadyToEat}},
		})
		require.NoError(t, err)
		return saved
	}
	const monday, tuesday, wednesday = "2026-11-30", "2026-12-01", "2026-12-02"
	leftovers, dinner, lunch, extra := item("Sesame tofu", "tofu"), item("Lemon salmon", "salmon"), item("Chickpea salad", "chickpea"), item("Oats", "oats")
	meal := func(date, slot string, item recipe.Recipe) internal.Occurrence {
		return internal.Occurrence{Date: date, SlotName: slot, Mode: "flexible", RecipeID: item.ID, RecipeRevision: item.Revision,
			RecipeName: item.Name, Quantity: "2", HouseholdQuantity: "2"}
	}
	source, consumer := meal(monday, "dinner", leftovers), meal(tuesday, "lunch", leftovers)
	consumer.LeftoverSourceDate, consumer.LeftoverSourceSlot = monday, "dinner"
	locked := meal(tuesday, "dinner", extra)
	locked.Locked = true
	plans := internal.NewSQLiteRepository(db, clock)
	stock := inventory.NewSQLiteRepository(db)
	shoppingRepo := shopping.NewSQLiteRepository(db, clock)
	h := NewConnectHandler(workspaces, recipes, profile.NewService(profile.NewSQLiteRepository(db, clock)), plans, shoppingRepo,
		feedback.NewSQLiteRepository(db, clock), nil, shopping.Evidence{Inventory: stock, Costs: cost.NewSQLiteRepository(db), Now: clock.Now})
	h.planFacts, h.coverage = db, nutrition.NewSQLiteCoverageService(db, clock, recipes)
	marshal := func(draft internal.Draft) string {
		t.Helper()
		raw, err := json.Marshal(draft)
		require.NoError(t, err)
		return string(raw)
	}
	base, err := plans.Apply(ctx, w.ID, 0, marshal(internal.Draft{Occurrences: []internal.Occurrence{source, consumer, locked}}))
	require.NoError(t, err)
	_, original, err := plans.Get(ctx, w.ID)
	require.NoError(t, err)
	_, routes := planningconnect.NewPlanningServiceHandler(h)
	server := httptest.NewServer(routes)
	t.Cleanup(server.Close)
	client := planningconnect.NewPlanningServiceClient(server.Client(), server.URL)

	choice := &v1.DependentSwapChoice{Date: tuesday, SlotName: "lunch", ReplacementRecipeId: lunch.ID, ReplacementRecipeRevision: lunch.Revision}
	request := &v1.PreviewSwapRequest{WorkspaceId: w.ID, ExpectedRevision: base, Date: monday, SlotName: "dinner", ReplacementRecipeId: dinner.ID,
		DependentChoices: []*v1.DependentSwapChoice{choice}}
	preview := func() internal.SwapPreview {
		t.Helper()
		reply, err := client.PreviewSwap(ctx, connect.NewRequest(request))
		require.NoError(t, err)
		require.Equal(t, []string{monday, tuesday}, reply.Msg.AffectedDates)
		var result internal.SwapPreview
		require.NoError(t, json.Unmarshal([]byte(reply.Msg.PreviewJson), &result))
		return result
	}
	apply := func(draft internal.Draft) (*connect.Response[v1.ApplyPlanResponse], error) {
		t.Helper()
		return client.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{WorkspaceId: w.ID, ExpectedRevision: request.ExpectedRevision, DraftJson: marshal(draft)}))
	}
	undoPreview := func(id string) (*connect.Response[v1.PreviewPlanUndoResponse], error) {
		t.Helper()
		return client.PreviewPlanUndo(ctx, connect.NewRequest(&v1.PreviewPlanUndoRequest{WorkspaceId: w.ID, UndoId: id}))
	}
	undo := func(id, token string) (*connect.Response[v1.UndoPlanSwapResponse], error) {
		t.Helper()
		return client.UndoPlanSwap(ctx, connect.NewRequest(&v1.UndoPlanSwapRequest{WorkspaceId: w.ID, UndoId: id, ReviewToken: token}))
	}

	choice.ReplacementRecipeRevision++
	_, err = client.PreviewSwap(ctx, connect.NewRequest(request))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	choice.ReplacementRecipeRevision = lunch.Revision
	prior := preview()
	require.Equal(t, "replacement", prior.LeftoverChanges[0].Disposition)
	require.Equal(t, "2", draftOccurrenceForTest(prior.Draft, tuesday, "lunch").Quantity)
	require.NoError(t, stock.Append(ctx, w.ID, inventory.Event{ID: "later-tofu", Kind: inventory.Assertion, ItemID: "tofu", Amount: decimalx.KnownInt(100), Unit: "g"}))
	_, err = apply(prior.Draft)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	_, unchanged, err := plans.Get(ctx, w.ID)
	require.NoError(t, err)
	require.JSONEq(t, original, unchanged)

	current := preview()
	result, err := apply(current.Draft)
	require.NoError(t, err)
	require.NotEmpty(t, result.Msg.UndoId)
	replayed, err := apply(current.Draft)
	require.NoError(t, err)
	require.Equal(t, result.Msg.UndoId, replayed.Msg.UndoId)
	week, err := client.GetPlan(ctx, connect.NewRequest(&v1.GetPlanRequest{WorkspaceId: w.ID, FromDate: monday, ToDate: wednesday}))
	require.NoError(t, err)
	require.Equal(t, result.Msg.UndoId, week.Msg.LatestSwapUndo.Id)
	otherReview, err := client.PreviewPlanUndo(ctx, connect.NewRequest(&v1.PreviewPlanUndoRequest{WorkspaceId: other.ID, UndoId: result.Msg.UndoId}))
	require.Nil(t, otherReview)
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	unrelated := meal(wednesday, "breakfast", extra)
	_, err = plans.Apply(ctx, w.ID, result.Msg.Revision, marshal(internal.Draft{Occurrences: []internal.Occurrence{unrelated}}))
	require.NoError(t, err)
	review, err := undoPreview(result.Msg.UndoId)
	require.NoError(t, err)
	undone, err := undo(result.Msg.UndoId, review.Msg.ReviewToken)
	require.NoError(t, err)
	retried, err := undo(result.Msg.UndoId, review.Msg.ReviewToken)
	require.NoError(t, err)
	require.Equal(t, undone.Msg.Revision, retried.Msg.Revision)
	_, saved, err := plans.Get(ctx, w.ID)
	require.NoError(t, err)
	var restored internal.Draft
	require.NoError(t, json.Unmarshal([]byte(saved), &restored))
	require.Equal(t, consumer, draftOccurrenceForTest(restored, tuesday, "lunch"))
	require.Equal(t, locked, draftOccurrenceForTest(restored, tuesday, "dinner"))
	require.Equal(t, unrelated, draftOccurrenceForTest(restored, wednesday, "breakfast"))

	request.ExpectedRevision = undone.Msg.Revision
	request.DependentChoices = []*v1.DependentSwapChoice{{Date: tuesday, SlotName: "lunch", LeaveUnresolved: true}}
	cleared := preview()
	require.Equal(t, "unresolved", cleared.LeftoverChanges[0].Disposition)
	require.Len(t, cleared.Draft.Unresolved, 1)
	require.Equal(t, "2", cleared.Draft.Unresolved[0].HouseholdQuantity)
	require.Empty(t, draftOccurrenceForTest(cleared.Draft, tuesday, "lunch").RecipeID)
	result, err = apply(cleared.Draft)
	require.NoError(t, err)
	review, err = undoPreview(result.Msg.UndoId)
	require.NoError(t, err)
	require.Contains(t, review.Msg.PreviewJson, `"beforeUnresolved":true`)
	require.NoError(t, shoppingRepo.SetChecked(ctx, w.ID, "ingredient:tofu", true))
	_, err = undo(result.Msg.UndoId, review.Msg.ReviewToken)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	revision, _, err := plans.Get(ctx, w.ID)
	require.NoError(t, err)
	require.Equal(t, result.Msg.Revision, revision)
}

func draftOccurrenceForTest(draft internal.Draft, date, slot string) internal.Occurrence {
	for _, item := range draft.Occurrences {
		if item.Date == date && item.SlotName == slot {
			return item
		}
	}
	return internal.Occurrence{}
}
