package planning

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	"github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning/planning_v1connect"
	_ "modernc.org/sqlite"
	"nutrition-planner/internal/inventory"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/shopping"
	"nutrition-planner/internal/workspace"
)

func TestManualGroceryAndFulfillmentSurvivePlanSwap(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	for _, schema := range []string{workspace.Schema(), recipe.Schema(), internal.Schema(), shopping.Schema(), inventory.Schema()} {
		_, err := db.Exec(schema)
		require.NoError(t, err)
	}
	clock := schedule.System()
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	primary, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Main", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)
	second, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Second", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	meal := func(name, ingredient string) recipe.Recipe {
		result, err := recipes.Create(ctx, recipe.CreateInput{
			WorkspaceID: primary.ID, Name: name, CanonicalYield: "1", ServingUnit: "serving",
			Ingredients: []recipe.Ingredient{{ID: ingredient, Name: ingredient, Amount: "100", Unit: "g"}},
			Methods: []recipe.Method{{ID: "cook", PreparationMode: "ready_to_eat",
				Steps: []recipe.MethodStep{{ID: "one", Instruction: "Serve", Inputs: []string{ingredient}}}}},
		})
		require.NoError(t, err)
		return result
	}
	beans, rice := meal("Beans", "beans"), meal("Rice", "rice")
	repository := internal.NewSQLiteRepository(db, clock)
	shoppingRepo := shopping.NewSQLiteRepository(db, clock)
	_, routes := planning_v1connect.NewPlanningServiceHandler(NewConnectHandler(workspaces, recipes, nil, repository, shoppingRepo, nil, nil))
	server := httptest.NewServer(routes)
	t.Cleanup(server.Close)
	client := planning_v1connect.NewPlanningServiceClient(server.Client(), server.URL)

	draft, err := json.Marshal(internal.Draft{Occurrences: []internal.Occurrence{{Date: "2026-11-30", SlotName: "dinner", Mode: "flexible",
		Quantity: "1", RecipeID: beans.ID, RecipeRevision: beans.Revision, RecipeName: beans.Name}}})
	require.NoError(t, err)
	_, err = client.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{WorkspaceId: primary.ID, DraftJson: string(draft)}))
	require.NoError(t, err)

	const soapKey = "manual:soap"
	add := &v1.AddManualShoppingItemRequest{WorkspaceId: primary.ID, LineKey: soapKey, Label: "Dish soap", Amount: "2.0", Unit: "bottle", Aisle: "household"}
	_, err = client.AddManualShoppingItem(ctx, connect.NewRequest(add))
	require.NoError(t, err)
	_, err = client.AddManualShoppingItem(ctx, connect.NewRequest(add))
	require.NoError(t, err)
	order := []string{"household", "produce", "bakery", "meat-seafood", "dairy-eggs", "pantry", "frozen", "other"}
	_, err = client.SetShoppingAisles(ctx, connect.NewRequest(&v1.SetShoppingAislesRequest{WorkspaceId: primary.ID, AisleOrder: order}))
	require.NoError(t, err)
	_, err = client.SetShoppingAisles(ctx, connect.NewRequest(&v1.SetShoppingAislesRequest{WorkspaceId: primary.ID, LineKey: "ingredient:rice", Aisle: "pantry"}))
	require.NoError(t, err)

	first := &v1.ConfirmShoppingPurchasesRequest{WorkspaceId: primary.ID, ReviewId: "first", Lines: []*v1.ShoppingPurchaseActual{
		{LineKey: soapKey, ItemId: soapKey, Amount: "1", Unit: "bottle"},
		{LineKey: "ingredient:beans", ItemId: "beans", Amount: "100", Unit: "g"},
	}}
	_, err = client.ConfirmShoppingPurchases(ctx, connect.NewRequest(first))
	require.NoError(t, err)
	_, err = client.ConfirmShoppingPurchases(ctx, connect.NewRequest(first))
	require.NoError(t, err)

	swap, err := client.PreviewSwap(ctx, connect.NewRequest(&v1.PreviewSwapRequest{WorkspaceId: primary.ID, ExpectedRevision: 1,
		Date: "2026-11-30", SlotName: "dinner", ReplacementRecipeId: rice.ID}))
	require.NoError(t, err)
	var preview struct {
		Draft           json.RawMessage
		ShoppingChanges []shopping.Change
	}
	require.NoError(t, json.Unmarshal([]byte(swap.Msg.PreviewJson), &preview))
	require.Len(t, preview.ShoppingChanges, 2)
	require.NotContains(t, swap.Msg.PreviewJson, soapKey)
	_, err = client.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{WorkspaceId: primary.ID, ExpectedRevision: 1, DraftJson: string(preview.Draft)}))
	require.NoError(t, err)

	lookup := func(workspaceID, purchaseReviewID string) *v1.GetShoppingPreviewResponse {
		result, err := client.GetShoppingPreview(ctx, connect.NewRequest(&v1.GetShoppingPreviewRequest{WorkspaceId: workspaceID, ExpectedRevision: -1,
			FromDate: "2026-11-30", ToDate: "2026-11-30", PurchaseReviewId: purchaseReviewID}))
		require.NoError(t, err)
		return result.Msg
	}
	read := func(workspaceID string) *v1.GetShoppingPreviewResponse { return lookup(workspaceID, "") }
	after := read(primary.ID)
	require.Equal(t, order, after.AisleOrder)
	require.Len(t, after.Lines, 2)
	require.Equal(t, soapKey, after.Lines[0].Key)
	require.Equal(t, "1 bottle", after.Lines[0].ManualFulfilled)
	require.Equal(t, "1 bottle", after.Lines[0].Missing)
	require.Equal(t, "ingredient:rice", after.Lines[1].Key)
	require.Equal(t, "pantry", after.Lines[1].Aisle)
	require.Equal(t, "first", after.LatestPurchaseReview.ReviewId)
	require.Equal(t, "ingredient:beans", after.LatestPurchaseReview.Lines[0].LineKey)
	require.Equal(t, "Dish soap", after.LatestPurchaseReview.Lines[1].Label)
	other := read(second.ID)
	require.Empty(t, other.Lines)
	require.NotEqual(t, order, other.AisleOrder)

	finish := &v1.ConfirmShoppingPurchasesRequest{WorkspaceId: primary.ID, ReviewId: "second", Lines: []*v1.ShoppingPurchaseActual{
		{LineKey: soapKey, ItemId: soapKey, Amount: "1", Unit: "bottle"},
	}}
	_, err = client.ConfirmShoppingPurchases(ctx, connect.NewRequest(finish))
	require.NoError(t, err)
	finished := read(primary.ID)
	require.Len(t, finished.Lines, 1)
	require.Len(t, finished.ManualHistory, 1)
	require.Equal(t, "2 bottle", finished.ManualHistory[0].ManualFulfilled)
	require.True(t, finished.LatestPurchaseReview.RecoveryAvailable)
	previous := lookup(primary.ID, "first")
	require.Equal(t, "second", previous.LatestPurchaseReview.ReviewId)
	require.Equal(t, after.LatestPurchaseReview.Lines, previous.PurchaseLookup.Receipt.Lines)
	require.Empty(t, previous.PurchaseLookup.Receipt.RecoveredAt)
	require.Nil(t, lookup(second.ID, "first").PurchaseLookup.Receipt, "confirmation IDs are workspace-scoped")
	require.Nil(t, lookup(primary.ID, "missing").PurchaseLookup.Receipt)
	require.Nil(t, finished.PurchaseLookup, "ordinary previews do not look up a confirmation")
	_, err = client.ConfirmShoppingPurchases(ctx, connect.NewRequest(&v1.ConfirmShoppingPurchasesRequest{WorkspaceId: primary.ID,
		ReviewId: "stale-third", Lines: finish.Lines}))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))

	_, err = client.RecoverShoppingPurchase(ctx, connect.NewRequest(&v1.RecoverShoppingPurchaseRequest{WorkspaceId: primary.ID, ReviewId: "second"}))
	require.NoError(t, err)
	reopened := read(primary.ID)
	require.Len(t, reopened.Lines, 2)
	require.Equal(t, "1 bottle", reopened.Lines[0].Missing)
	undone := lookup(primary.ID, "second")
	require.Equal(t, "first", undone.LatestPurchaseReview.ReviewId)
	require.Equal(t, finished.LatestPurchaseReview.Lines, undone.PurchaseLookup.Receipt.Lines)
	require.NotEmpty(t, undone.PurchaseLookup.Receipt.RecoveredAt)
	require.Empty(t, undone.PurchaseLookup.Receipt.ReplacementReviewId)
	require.False(t, undone.PurchaseLookup.Receipt.RecoveryAvailable)
	_, err = client.SetManualShoppingItemRemoved(ctx, connect.NewRequest(&v1.SetManualShoppingItemRemovedRequest{WorkspaceId: primary.ID, LineKey: soapKey, Removed: true}))
	require.NoError(t, err)
	removed := read(primary.ID)
	require.Len(t, removed.Lines, 1)
	require.True(t, removed.ManualHistory[0].ManualRemoved)
	require.Equal(t, "Dish soap", removed.LatestPurchaseReview.Lines[1].Label)
	_, err = client.SetManualShoppingItemRemoved(ctx, connect.NewRequest(&v1.SetManualShoppingItemRemovedRequest{WorkspaceId: primary.ID, LineKey: soapKey}))
	require.NoError(t, err)
	require.Equal(t, soapKey, read(primary.ID).Lines[0].Key)

	events, err := inventory.NewSQLiteRepository(db).List(ctx, primary.ID)
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Equal(t, "beans", events[0].ItemID)
	require.Equal(t, "100", events[0].Amount.String())
}
