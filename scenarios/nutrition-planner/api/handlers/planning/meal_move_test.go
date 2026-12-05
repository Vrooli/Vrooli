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

func TestMealMoveRequiresChoiceAndKeepsSavedAssignmentsUntilApply(t *testing.T) {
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
	source := internal.Occurrence{Date: day, SlotName: "dinner", RecipeID: f.recipe.ID, RecipeRevision: f.recipe.Revision,
		RecipeName: f.recipe.Name, Quantity: "1", HouseholdQuantity: "2"}
	destination := source
	destination.Date, destination.Quantity, destination.HouseholdQuantity = nextDay, "2", "4"
	marshal := func(draft internal.Draft) string {
		t.Helper()
		raw, err := json.Marshal(draft)
		require.NoError(t, err)
		return string(raw)
	}
	revision, err := f.plans.Apply(f.ctx, f.workspaceID, f.revision, marshal(internal.Draft{
		Occurrences: []internal.Occurrence{source, destination},
	}))
	require.NoError(t, err)
	_, original, err := f.plans.Get(f.ctx, f.workspaceID)
	require.NoError(t, err)
	request := &v1.PreviewMealMoveRequest{WorkspaceId: f.workspaceID, ExpectedRevision: revision,
		Source: &v1.PlanSlotRef{Date: day, SlotName: "dinner"}, Destination: &v1.PlanSlotRef{Date: nextDay, SlotName: "dinner"}}
	_, err = handler.PreviewMealMove(f.ctx, connect.NewRequest(request))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	request.Action = v1.MealMoveAction_MEAL_MOVE_ACTION_MOVE
	_, err = handler.PreviewMealMove(f.ctx, connect.NewRequest(request))
	require.ErrorContains(t, err, "destination is occupied")
	request.Action = v1.MealMoveAction_MEAL_MOVE_ACTION_SWAP
	reply, err := handler.PreviewMealMove(f.ctx, connect.NewRequest(request))
	require.NoError(t, err)
	var reviewed mealMovePreview
	require.NoError(t, json.Unmarshal([]byte(reply.Msg.PreviewJson), &reviewed))
	require.Len(t, reviewed.Changed, 2)
	stillSaved, stillOriginal, err := f.plans.Get(f.ctx, f.workspaceID)
	require.NoError(t, err)
	require.Equal(t, revision, stillSaved)
	require.Equal(t, original, stillOriginal)

	admit := &v1.ApplyPlanRequest{WorkspaceId: f.workspaceID, ExpectedRevision: revision, DraftJson: marshal(reviewed.Draft)}
	result, err := handler.ApplyPlan(f.ctx, connect.NewRequest(admit))
	require.NoError(t, err)
	require.Equal(t, revision+1, result.Msg.Revision)
	require.NotEmpty(t, result.Msg.UndoId)
	_, raw, err := f.plans.Get(f.ctx, f.workspaceID)
	require.NoError(t, err)
	var persisted internal.Draft
	require.NoError(t, json.Unmarshal([]byte(raw), &persisted))
	require.Equal(t, destination.HouseholdQuantity, draftOccurrenceForTest(persisted, day, "dinner").HouseholdQuantity)
	require.Equal(t, source.RecipeRevision, draftOccurrenceForTest(persisted, nextDay, "dinner").RecipeRevision)
	require.Equal(t, source.HouseholdQuantity, draftOccurrenceForTest(persisted, nextDay, "dinner").HouseholdQuantity)
	_, err = handler.PreviewMealMove(f.ctx, connect.NewRequest(request))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
}
