package planning

import (
	"encoding/json"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/shopping"
)

// [REQ:GROC-007]
func TestShoppingPlanChangeMountedRetainsFulfillmentAndManualRows(t *testing.T) {
	f := newPickupFixture(t)
	const riceDay, riceKey, soapKey = "2026-10-06", "ingredient:rice", "manual:dish-soap"
	recipes := recipe.NewService(recipe.NewSQLiteRepository(f.db, schedule.System()))
	rice, err := recipes.Create(f.ctx, recipe.CreateInput{
		WorkspaceID: f.workspaceID, Name: "Rice bowl", CanonicalYield: "1", ServingUnit: "serving",
		Ingredients: []recipe.Ingredient{{ID: "rice", Name: "Rice", Amount: "150", Unit: "g"}},
		Methods: []recipe.Method{{ID: "cook", PreparationMode: "ready_to_eat", Steps: []recipe.MethodStep{
			{ID: "steam-rice", Instruction: "Steam rice", Inputs: []string{"rice"}},
		}}},
	})
	require.NoError(t, err)
	applyRice := func(quantity, reason string) {
		t.Helper()
		raw, err := json.Marshal(internal.Draft{Occurrences: []internal.Occurrence{{
			Date: riceDay, SlotName: "dinner", Mode: "fixed", Quantity: quantity, Reason: reason,
			RecipeID: rice.ID, RecipeRevision: rice.Revision, RecipeName: rice.Name,
		}}})
		require.NoError(t, err)
		saved, err := f.client.ApplyPlan(f.ctx, connect.NewRequest(&v1.ApplyPlanRequest{
			WorkspaceId: f.workspaceID, ExpectedRevision: f.revision, DraftJson: string(raw),
		}))
		require.NoError(t, err)
		f.revision = saved.Msg.Revision
	}
	applyRice("1", "first meal")
	_, err = f.client.SetShoppingChecked(f.ctx, connect.NewRequest(&v1.SetShoppingCheckedRequest{WorkspaceId: f.workspaceID, LineKey: riceKey, Checked: true}))
	require.NoError(t, err)
	staleRevision := f.revision
	pickup, err := f.client.SetShoppingPickup(f.ctx, connect.NewRequest(&v1.SetShoppingPickupRequest{
		WorkspaceId: f.workspaceID, LineKey: riceKey, PickupId: "rice-partial-pickup", Amount: "100", Unit: "g",
	}))
	require.NoError(t, err)
	require.Equal(t, "100", pickup.Msg.GetPickup().GetAmount())
	require.Equal(t, "150", pickup.Msg.GetPickup().GetPlannedNeed())
	require.Equal(t, "g", pickup.Msg.GetPickup().GetPlannedUnit())
	_, err = f.client.AddManualShoppingItem(f.ctx, connect.NewRequest(&v1.AddManualShoppingItemRequest{WorkspaceId: f.workspaceID,
		LineKey: soapKey, Label: "Dish soap", Amount: "1", Unit: "bottle", Aisle: "household"}))
	require.NoError(t, err)
	tofu := f.stage("tofu-pack", "", "400", "g")
	require.NoError(t, f.confirm("tofu-receipt", tofuActual(tofu.Id, tofu.Amount, tofu.Unit)))
	require.NoError(t, f.stock.Append(f.ctx, f.workspaceID, inventory.Event{
		ID: "existing-rice", Kind: inventory.Assertion, ItemID: "rice", Amount: decimalx.KnownInt(150), Unit: "g",
	}))
	applyRice("2", "one more serving")
	applyRice("2", "metadata edit")
	staleDraft, err := json.Marshal(internal.Draft{Occurrences: []internal.Occurrence{{
		Date: riceDay, SlotName: "dinner", Mode: "fixed", Quantity: "3", Reason: "stale proposal",
		RecipeID: rice.ID, RecipeRevision: rice.Revision, RecipeName: rice.Name,
	}}})
	require.NoError(t, err)
	_, err = f.client.ApplyPlan(f.ctx, connect.NewRequest(&v1.ApplyPlanRequest{
		WorkspaceId: f.workspaceID, ExpectedRevision: staleRevision, DraftJson: string(staleDraft),
	}))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err), "a stale shopping-plan proposal must be reviewed against the newer plan")

	read := func(from, to string) *v1.GetShoppingPreviewResponse {
		t.Helper()
		result, err := f.client.GetShoppingPreview(f.ctx, connect.NewRequest(&v1.GetShoppingPreviewRequest{
			WorkspaceId: f.workspaceID, ExpectedRevision: f.revision, FromDate: from, ToDate: to, PurchaseReviewId: "tofu-receipt",
		}))
		require.NoError(t, err)
		return result.Msg
	}
	for range 2 {
		preview := read("2026-10-05", riceDay)
		require.Len(t, preview.DemandChanges, 1)
		require.Equal(t, "ingredient:rice", preview.DemandChanges[0].GetLineKey())
		require.Equal(t, shopping.DemandIncreased, preview.DemandChanges[0].GetKind())
		require.Equal(t, "150", preview.DemandChanges[0].GetBeforeNeed())
		require.Equal(t, "300", preview.DemandChanges[0].GetAfterNeed())
		require.Equal(t, "150", preview.DemandChanges[0].GetChangeAmount())
		require.Equal(t, "g", preview.DemandChanges[0].GetUnit())
		require.Len(t, preview.AddedQuantities, 1)
		added := preview.AddedQuantities[0]
		require.Equal(t, riceKey, added.LineKey)
		require.Equal(t, "150", added.Amount)
		require.Equal(t, "g", added.Unit)
		lines := make(map[string]*v1.ShoppingLine)
		for _, line := range preview.Lines {
			lines[line.Key] = line
		}
		require.True(t, lines[riceKey].GetChecked())
		require.Equal(t, "300 g", lines[riceKey].GetNeed())
		require.Equal(t, "150 g", lines[riceKey].GetMissing())
		require.Equal(t, "rice-partial-pickup", lines[riceKey].GetPickup().GetId())
		require.Equal(t, "100", lines[riceKey].GetPickup().GetAmount())
		require.True(t, lines[riceKey].GetPickupMismatch(), "the retained pickup should be flagged after planned need changes")
		require.Equal(t, "150", lines[riceKey].GetPickup().GetPlannedNeed())
		require.Equal(t, "50 g", lines[riceKey].GetRemainingToPickUp(), "the increased need stays visible after the shopper's picked-up amount is retained")
		require.Equal(t, "400", lines[tofuShoppingKey].GetActualQuantity())
		require.Equal(t, "400", preview.GetPurchaseLookup().GetReceipt().GetLines()[0].Amount)
		require.Equal(t, "Dish soap", lines[soapKey].GetLabel())
		require.True(t, lines[soapKey].GetManual())
	}
	require.Empty(t, read("2026-10-05", "2026-10-05").AddedQuantities)
}

func TestShoppingPreparationsMountKeepsPinnedSourceAndLinkedAllocation(t *testing.T) {
	f := newPickupFixture(t)
	const cookDay, serveDay = "2026-10-05", "2026-10-06"
	methods := f.recipe.Methods
	reheatMinutes := int32(4)
	methods[0].PreparationMode = "assembly"
	methods[0].Batchable, methods[0].MaxBatchServings, methods[0].ReheatMinutes = true, "4", &reheatMinutes
	recipes := recipe.NewService(recipe.NewSQLiteRepository(f.db, schedule.System()))
	batchRecipe, err := recipes.Create(f.ctx, recipe.CreateInput{
		WorkspaceID: f.workspaceID, Name: "Batch tofu", CanonicalYield: "2", ServingUnit: "serving",
		Ingredients: f.recipe.Ingredients, Methods: methods,
	})
	require.NoError(t, err)
	source := internal.Occurrence{Date: cookDay, SlotName: "dinner", Mode: "fixed", Quantity: "2",
		RecipeID: batchRecipe.ID, RecipeRevision: batchRecipe.Revision, RecipeName: "Stale copy of recipe name"}
	leftover := source
	leftover.Date, leftover.SlotName = serveDay, "lunch"
	leftover.LeftoverSourceDate, leftover.LeftoverSourceSlot = cookDay, "dinner"
	other := source
	other.Date, other.SlotName = serveDay, "dinner"
	raw, err := json.Marshal(internal.Draft{Occurrences: []internal.Occurrence{source, leftover, other}})
	require.NoError(t, err)
	saved, err := f.client.ApplyPlan(f.ctx, connect.NewRequest(&v1.ApplyPlanRequest{
		WorkspaceId: f.workspaceID, ExpectedRevision: f.revision, DraftJson: string(raw),
	}))
	require.NoError(t, err)
	updated, err := recipes.Update(f.ctx, recipe.UpdateInput{
		WorkspaceID: f.workspaceID, ID: batchRecipe.ID, ExpectedRevision: batchRecipe.Revision,
		Name: "New recipe revision", CanonicalYield: "2", ServingUnit: "serving", Ingredients: f.recipe.Ingredients, Methods: methods,
	})
	require.NoError(t, err)
	require.Greater(t, updated.Revision, batchRecipe.Revision)
	read := func(date string) *v1.GetShoppingPreviewResponse {
		t.Helper()
		response, err := f.client.GetShoppingPreview(f.ctx, connect.NewRequest(&v1.GetShoppingPreviewRequest{
			WorkspaceId: f.workspaceID, ExpectedRevision: saved.Msg.Revision, FromDate: date, ToDate: date,
		}))
		require.NoError(t, err)
		return response.Msg
	}
	cooking := read(cookDay)
	require.Len(t, cooking.Preparations, 1)
	prep := cooking.Preparations[0]
	require.Equal(t, batchRecipe.Name, prep.RecipeName)
	require.Equal(t, batchRecipe.Revision, prep.RecipeRevision)
	require.Equal(t, "4", prep.PrepQuantity)
	require.Equal(t, cookDay, prep.Source.Date)
	require.Equal(t, "dinner", prep.Source.SlotName)
	require.Equal(t, "2", prep.Source.Quantity)
	require.Len(t, prep.Leftovers, 1)
	require.Equal(t, serveDay, prep.Leftovers[0].Date)
	require.Equal(t, "lunch", prep.Leftovers[0].SlotName)
	require.Equal(t, "2", prep.Leftovers[0].Quantity)
	require.Len(t, cooking.Lines, 1)
	require.Equal(t, "1600 g", cooking.Lines[0].Need)
	serving := read(serveDay)
	require.Len(t, serving.Preparations, 1)
	require.Equal(t, "dinner", serving.Preparations[0].Source.SlotName)
	require.Empty(t, serving.Preparations[0].Leftovers)
	require.Equal(t, "800 g", serving.Lines[0].Need, "linked lunch must not contribute a second purchase demand")

	batches := inventory.NewSQLiteRepository(f.db).(inventory.BatchRepository)
	_, err = batches.PrepareBatch(f.ctx, f.workspaceID, "cooked", "cook-session:planned."+cookDay+".64696e6e6572.session",
		batchRecipe.ID, batchRecipe.Revision, decimalx.KnownInt(4), "servings", nil)
	require.NoError(t, err)
	cooked := read(cookDay)
	require.Empty(t, cooked.Preparations)
	require.Empty(t, cooked.Lines)
}
