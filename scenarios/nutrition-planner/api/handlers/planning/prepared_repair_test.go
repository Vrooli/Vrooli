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

func TestMeasuredPreparationRepairAndServingAreFenced(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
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
	w, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Measured synthetic batch", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	reheat := int32(2)
	saved, err := recipes.Create(ctx, recipe.CreateInput{
		WorkspaceID: w.ID, Name: "Sesame tofu", CanonicalYield: "4", ServingUnit: "serving",
		Ingredients: []recipe.Ingredient{{ID: "tofu", Name: "Tofu", Amount: "800", Unit: "g"}},
		Methods: []recipe.Method{{ID: "serve", Name: "Serve", PreparationMode: eligibility.PreparationReadyToEat, Batchable: true, ReheatMinutes: &reheat,
			Steps: []recipe.MethodStep{{ID: "serve-tofu", Instruction: "Serve the tofu", Inputs: []string{"tofu"}}}}},
	})
	require.NoError(t, err)
	replacement, err := recipes.Create(ctx, recipe.CreateInput{
		WorkspaceID: w.ID, Name: "Citrus chickpeas", CanonicalYield: "2", ServingUnit: "serving",
		Ingredients: []recipe.Ingredient{{ID: "chickpeas", Name: "Chickpeas", Amount: "400", Unit: "g"}},
		Methods: []recipe.Method{{ID: "serve", Name: "Serve", PreparationMode: eligibility.PreparationReadyToEat,
			Steps: []recipe.MethodStep{{ID: "serve-chickpeas", Instruction: "Serve the chickpeas", Inputs: []string{"chickpeas"}}}}},
	})
	require.NoError(t, err)

	const monday, tuesday, wednesday = "2026-11-30", "2026-12-01", "2026-12-02"
	const batchID = "cook-session:planned.2026-11-30.64696e6e6572.synthetic"
	const serveID = "plan-portion:2026-12-01:lunch:serve:0"
	marshal := func(draft internal.Draft) string {
		t.Helper()
		raw, err := json.Marshal(draft)
		require.NoError(t, err)
		return string(raw)
	}
	source := internal.Occurrence{Date: monday, SlotName: "dinner", Mode: "flexible", Quantity: "2",
		HouseholdQuantity: "2", RecipeID: saved.ID, RecipeRevision: saved.Revision, RecipeName: saved.Name}
	lunch := source
	lunch.Date, lunch.SlotName = tuesday, "lunch"
	lunch.LeftoverSourceDate, lunch.LeftoverSourceSlot = monday, "dinner"
	otherDinner := source
	otherDinner.Date = wednesday
	plans := internal.NewSQLiteRepository(db, clock)
	revision, err := plans.Apply(ctx, w.ID, 0, marshal(internal.Draft{Occurrences: []internal.Occurrence{source, lunch, otherDinner}}))
	require.NoError(t, err)
	stock := inventory.NewSQLiteRepository(db).(inventory.BatchRepository)
	require.NoError(t, stock.Append(ctx, w.ID, inventory.Event{ID: "purchase-tofu", Kind: inventory.Purchase, ItemID: "tofu", Amount: decimalx.KnownInt(900), Unit: "g"}))
	h := NewConnectHandler(workspaces, recipes, profile.NewService(profile.NewSQLiteRepository(db, clock)), plans,
		shopping.NewSQLiteRepository(db, clock), feedback.NewSQLiteRepository(db, clock), nil,
		shopping.Evidence{Inventory: stock, Costs: cost.NewSQLiteRepository(db), Now: clock.Now})
	h.planFacts, h.coverage = db, nutrition.NewSQLiteCoverageService(db, clock, recipes)
	_, routes := planningconnect.NewPlanningServiceHandler(h)
	server := httptest.NewServer(routes)
	t.Cleanup(server.Close)
	client := planningconnect.NewPlanningServiceClient(server.Client(), server.URL)
	groceries := func(from, to string) []*v1.ShoppingLine {
		t.Helper()
		res, err := client.GetShoppingPreview(ctx, connect.NewRequest(&v1.GetShoppingPreviewRequest{
			WorkspaceId: w.ID, ExpectedRevision: -1, FromDate: from, ToDate: to,
		}))
		require.NoError(t, err)
		return res.Msg.Lines
	}
	load := func() *v1.PreparedCoverageGroup {
		t.Helper()
		res, err := client.GetPreparedCoverage(ctx, connect.NewRequest(&v1.GetPreparedCoverageRequest{WorkspaceId: w.ID, FromDate: tuesday, ToDate: tuesday}))
		require.NoError(t, err)
		require.Len(t, res.Msg.Groups, 1)
		return res.Msg.Groups[0]
	}
	require.Equal(t, "unknown", load().Actual)
	before := groceries(monday, monday)
	require.Len(t, before, 1)
	require.Equal(t, "800 g", before[0].Need)
	require.Equal(t, "900 g", before[0].Stock)
	require.Empty(t, groceries(tuesday, tuesday))
	raw := []inventory.Event{{ID: batchID + ":raw:0", Kind: inventory.Preparation, ItemID: "tofu", Amount: decimalx.KnownInt(700), Unit: "g"}}
	prepare := func() {
		t.Helper()
		_, err := stock.PrepareBatch(ctx, w.ID, "cook-yield:synthetic", batchID, saved.ID, saved.Revision, decimalx.KnownInt(3), "serving", raw)
		require.NoError(t, err)
	}
	prepare()
	require.Empty(t, groceries(monday, tuesday))
	remaining := groceries(monday, wednesday)
	require.Len(t, remaining, 1)
	require.Equal(t, "400 g", remaining[0].Need)
	require.Equal(t, "200 g", remaining[0].Stock)
	require.Equal(t, "200 g", remaining[0].Missing)
	swapped, err := client.PreviewSwap(ctx, connect.NewRequest(&v1.PreviewSwapRequest{
		WorkspaceId: w.ID, ExpectedRevision: revision, Date: wednesday, SlotName: "dinner", ReplacementRecipeId: replacement.ID,
	}))
	require.NoError(t, err)
	var swap planTransitionImpacts
	require.NoError(t, json.Unmarshal([]byte(swapped.Msg.PreviewJson), &swap))
	require.Len(t, swap.ShoppingChanges, 2)
	require.Equal(t, "ingredient:chickpeas", swap.ShoppingChanges[0].Key)
	require.Equal(t, "ingredient:tofu", swap.ShoppingChanges[1].Key)
	require.Equal(t, "400 g", swap.ShoppingChanges[1].Before.Need)
	require.Nil(t, swap.ShoppingChanges[1].After)
	coverage := load()
	require.Equal(t, []string{batchID}, coverage.BatchIds)
	require.Equal(t, "3", coverage.Actual)
	require.Equal(t, "4", coverage.Planned)
	require.Equal(t, "2", coverage.Reservations[0].Covered)
	require.Equal(t, "1", coverage.Reservations[1].Covered)
	require.Equal(t, "1", coverage.Reservations[1].Shortfall)
	require.True(t, coverage.Reservations[1].CanRepair)
	for _, amount := range []int64{1, 2} {
		_, err := stock.ConsumeBatchPortion(ctx, w.ID, serveID, batchID, decimalx.KnownInt(amount), "serving", saved.ID, false)
		require.ErrorContains(t, err, "lacks measured coverage")
	}
	preview := func(action string) internal.Draft {
		t.Helper()
		request := &v1.PreviewPreparedRepairRequest{
			WorkspaceId: w.ID, ExpectedRevision: revision, Source: coverage.Source, Meal: coverage.Reservations[1].Meal, Action: action,
		}
		if action == "replace" {
			request.ReplacementRecipeId = replacement.ID
			request.ReplacementRecipeRevision = replacement.Revision
		}
		res, err := client.PreviewPreparedRepair(ctx, connect.NewRequest(request))
		require.NoError(t, err)
		var payload struct {
			Draft           internal.Draft
			ShoppingChanges []shopping.Change
		}
		require.NoError(t, json.Unmarshal([]byte(res.Msg.PreviewJson), &payload))
		if action == "replace" {
			require.Len(t, payload.ShoppingChanges, 1)
			added := payload.ShoppingChanges[0]
			require.Nil(t, added.Before)
			require.Equal(t, "ingredient:chickpeas", added.Key)
			require.NotNil(t, added.After)
			require.Equal(t, "400 g", added.After.Need)
			require.Equal(t, "unknown", added.After.Stock)
		} else {
			require.Empty(t, payload.ShoppingChanges)
		}
		return payload.Draft
	}
	apply := func(draft internal.Draft) (*connect.Response[v1.ApplyPlanResponse], error) {
		t.Helper()
		return client.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{
			WorkspaceId: w.ID, ExpectedRevision: revision, DraftJson: marshal(draft),
		}))
	}
	open := preview("unresolved")
	require.Empty(t, draftOccurrenceForTest(open, tuesday, "lunch"))
	require.Len(t, open.Unresolved, 1)
	require.Equal(t, "2", open.Unresolved[0].HouseholdQuantity)
	replaced := draftOccurrenceForTest(preview("replace"), tuesday, "lunch")
	require.Equal(t, replacement.ID, replaced.RecipeID)
	require.Equal(t, "2", replaced.Quantity)
	require.Empty(t, replaced.LeftoverSourceDate)

	stale := preview("reduce")
	_, err = stock.CorrectBatchYield(ctx, w.ID, "correction:1", batchID, decimalx.KnownInt(4), "serving")
	require.NoError(t, err)
	_, err = apply(stale)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err), "%v", err)
	_, err = stock.CorrectBatchYield(ctx, w.ID, "correction:2", batchID, decimalx.KnownInt(3), "serving")
	require.NoError(t, err)

	proposed := preview("reduce")
	require.Equal(t, "1", draftOccurrenceForTest(proposed, tuesday, "lunch").Quantity)
	require.Len(t, proposed.Unresolved, 1)
	require.Equal(t, internal.PreparedShortfallGap, proposed.Unresolved[0].Code)
	require.Equal(t, "1", proposed.Unresolved[0].HouseholdQuantity)
	result, err := apply(proposed)
	require.NoError(t, err)
	require.NotEmpty(t, result.Msg.UndoId)
	review, err := client.PreviewPlanUndo(ctx, connect.NewRequest(&v1.PreviewPlanUndoRequest{WorkspaceId: w.ID, UndoId: result.Msg.UndoId}))
	require.NoError(t, err)
	var undo undoReview
	require.NoError(t, json.Unmarshal([]byte(review.Msg.PreviewJson), &undo))
	require.Len(t, undo.Changes, 1)
	require.Empty(t, undo.ShoppingChanges)
	require.Equal(t, "0", load().Reservations[1].Shortfall)
	served, err := stock.ConsumeBatchPortion(ctx, w.ID, serveID, batchID, decimalx.KnownInt(1), "serving", saved.ID, false)
	require.NoError(t, err)
	require.Equal(t, "2", served.Available.String())
	prepare()
	require.Equal(t, "1", load().Reservations[1].Taken)
	intakes, err := nutrition.NewMealIntakeRepository(db).List(ctx, w.ID, monday, tuesday)
	require.NoError(t, err)
	require.Empty(t, intakes)
	_, err = stock.ConsumeBatchPortion(ctx, w.ID, "plan-portion:2026-12-01:lunch:undo:0", batchID, decimalx.KnownInt(2), "serving", saved.ID, true)
	require.ErrorContains(t, err, "must match the original")
	unserved, err := stock.ConsumeBatchPortion(ctx, w.ID, "plan-portion:2026-12-01:lunch:undo:0", batchID, decimalx.KnownInt(1), "serving", saved.ID, true)
	require.NoError(t, err)
	require.Equal(t, "3", unserved.Available.String())
	events, err := stock.List(ctx, w.ID)
	require.NoError(t, err)
	rawUses := 0
	for _, event := range events {
		if event.Kind == inventory.Preparation {
			rawUses++
			require.Equal(t, "700", event.Amount.String())
		}
	}
	require.Equal(t, 1, rawUses)

	input := inventory.PreparedIntakeInput{OperationID: "record-repaired-lunch", Meal: lunch.Key(),
		Recipe: lunch.RecipeVersion(), PlanRevision: result.Msg.Revision, BatchID: batchID, Quantity: decimalx.KnownInt(1)}
	_, err = h.coverage.RecordPreparedIntake(ctx, w.ID, input)
	require.NoError(t, err)
	_, err = client.PreviewPlanUndo(ctx, connect.NewRequest(&v1.PreviewPlanUndoRequest{WorkspaceId: w.ID, UndoId: result.Msg.UndoId}))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err), "%v", err)
	_, err = client.PreviewSwap(ctx, connect.NewRequest(&v1.PreviewSwapRequest{
		WorkspaceId: w.ID, ExpectedRevision: result.Msg.Revision, Date: tuesday, SlotName: "lunch", ReplacementRecipeId: replacement.ID,
	}))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err), "%v", err)

	_, rawCurrent, err := plans.Get(ctx, w.ID)
	require.NoError(t, err)
	var changed internal.Draft
	require.NoError(t, json.Unmarshal([]byte(rawCurrent), &changed))
	for i := range changed.Occurrences {
		if changed.Occurrences[i].Key() == lunch.Key() {
			changed.Occurrences[i].Quantity = "0.5"
		}
	}
	_, err = client.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{
		WorkspaceId: w.ID, ExpectedRevision: result.Msg.Revision, DraftJson: marshal(changed),
	}))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err), "%v", err)
	_, err = h.coverage.PreparedIntakes.Undo(ctx, w.ID, "undo-repaired-lunch", input.OperationID)
	require.NoError(t, err)
	_, err = client.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{
		WorkspaceId: w.ID, ExpectedRevision: result.Msg.Revision, DraftJson: marshal(changed),
	}))
	require.NoError(t, err)
}
