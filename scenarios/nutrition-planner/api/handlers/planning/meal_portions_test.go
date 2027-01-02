package planning

import (
	"encoding/json"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"

	"nutrition-planner/internal/cooking"
	"nutrition-planner/internal/cost"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/shopping"
	"nutrition-planner/internal/workspace"
)

func TestMealPortionReviewKeepsThePinAndOnlyAppliesReviewedChanges(t *testing.T) {
	f := newPickupFixture(t)
	_, err := f.db.Exec(cooking.Schema())
	require.NoError(t, err)
	clock := schedule.System()
	handler := NewConnectHandler(workspace.NewService(workspace.NewSQLiteRepository(f.db, clock)),
		recipe.NewService(recipe.NewSQLiteRepository(f.db, clock)), nil, f.plans,
		shopping.NewSQLiteRepository(f.db, clock), nil, nil,
		shopping.Evidence{Inventory: f.stock, Costs: cost.NewSQLiteRepository(f.db), Now: clock.Now})
	handler.planFacts = f.db
	day := clock.Now().AddDate(0, 0, 2).Format("2006-01-02")
	nextDay := clock.Now().AddDate(0, 0, 3).Format("2006-01-02")
	dinner := internal.Occurrence{Date: day, SlotName: "dinner", Quantity: "1", HouseholdQuantity: "2",
		RecipeID: f.recipe.ID, RecipeRevision: f.recipe.Revision, RecipeName: f.recipe.Name}
	lunch := dinner
	lunch.SlotName = "lunch"
	lunch.Locked = true
	marshal := func(draft internal.Draft) string {
		t.Helper()
		raw, err := json.Marshal(draft)
		require.NoError(t, err)
		return string(raw)
	}
	revision, err := f.plans.Apply(f.ctx, f.workspaceID, f.revision, marshal(internal.Draft{Occurrences: []internal.Occurrence{dinner, lunch}}))
	require.NoError(t, err)
	request := &v1.PreviewMealPortionsRequest{WorkspaceId: f.workspaceID, ExpectedRevision: revision,
		Meal: &v1.PlanSlotRef{Date: day, SlotName: "lunch"}, RecipeId: f.recipe.ID, RecipeRevision: f.recipe.Revision, MethodId: "roast", Portions: "4"}
	_, err = handler.PreviewMealPortions(f.ctx, connect.NewRequest(request))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.ErrorContains(t, err, "locked")

	request.Meal.SlotName = "dinner"
	reply, err := handler.PreviewMealPortions(f.ctx, connect.NewRequest(request))
	require.NoError(t, err)
	var preview mealPortionPreview
	require.NoError(t, json.Unmarshal([]byte(reply.Msg.PreviewJson), &preview))
	require.Equal(t, dinner, preview.Before)
	after := dinner
	after.HouseholdQuantity = "4"
	require.Equal(t, after, preview.After)
	require.NotEmpty(t, preview.ShoppingChanges)
	stillSaved, _, err := f.plans.Get(f.ctx, f.workspaceID)
	require.NoError(t, err)
	require.Equal(t, revision, stillSaved)

	tampered := preview.Draft
	tampered.Occurrences = append([]internal.Occurrence(nil), tampered.Occurrences...)
	for index, occurrence := range tampered.Occurrences {
		if occurrence.Key() == dinner.Key() {
			tampered.Occurrences[index].HouseholdQuantity = "5"
		}
	}
	_, err = handler.ApplyPlan(f.ctx, connect.NewRequest(&v1.ApplyPlanRequest{WorkspaceId: f.workspaceID, ExpectedRevision: revision, DraftJson: marshal(tampered)}))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	apply := &v1.ApplyPlanRequest{WorkspaceId: f.workspaceID, ExpectedRevision: revision, DraftJson: marshal(preview.Draft)}
	saved, err := handler.ApplyPlan(f.ctx, connect.NewRequest(apply))
	require.NoError(t, err)
	require.Equal(t, revision+1, saved.Msg.Revision)
	require.NotEmpty(t, saved.Msg.UndoId)
	replayed, err := handler.ApplyPlan(f.ctx, connect.NewRequest(apply))
	require.NoError(t, err)
	require.Equal(t, saved.Msg.Revision, replayed.Msg.Revision)
	require.Equal(t, saved.Msg.UndoId, replayed.Msg.UndoId)
	_, raw, err := f.plans.Get(f.ctx, f.workspaceID)
	require.NoError(t, err)
	var persisted internal.Draft
	require.NoError(t, json.Unmarshal([]byte(raw), &persisted))
	require.Equal(t, after, draftOccurrenceForTest(persisted, day, "dinner"))
	require.Equal(t, lunch, draftOccurrenceForTest(persisted, day, "lunch"))

	consumer := dinner
	consumer.Date, consumer.SlotName = nextDay, "lunch"
	consumer.LeftoverSourceDate, consumer.LeftoverSourceSlot = day, "dinner"
	revision, err = f.plans.Apply(f.ctx, f.workspaceID, saved.Msg.Revision, marshal(internal.Draft{Occurrences: []internal.Occurrence{consumer}}))
	require.NoError(t, err)
	request.ExpectedRevision = revision
	_, err = handler.PreviewMealPortions(f.ctx, connect.NewRequest(request))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.ErrorContains(t, err, "shares a batch")
}
