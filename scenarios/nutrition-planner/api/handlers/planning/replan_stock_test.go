package planning

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"

	"nutrition-planner/internal/cost"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/money"
	internal "nutrition-planner/internal/planning"
)

func TestSameWindowReplanRetainsCompetingStockReservation(t *testing.T) {
	f := newPickupFixture(t)
	now := time.Now()
	target := now.AddDate(0, 0, 2).Format(time.DateOnly)
	competing := now.AddDate(0, 0, 9).Format(time.DateOnly)
	history := now.AddDate(0, 0, -2).Format(time.DateOnly)
	require.NoError(t, f.stock.Append(f.ctx, f.workspaceID,
		inventory.Event{ID: "top-up", Kind: inventory.Purchase, ItemID: "tofu", Amount: decimalx.KnownInt(20), Unit: "g"}))
	price, err := money.New(200, "USD", 2)
	require.NoError(t, err)
	_, err = cost.NewSQLiteRepository(f.db).Create(f.ctx, cost.Observation{
		WorkspaceID: f.workspaceID, ItemID: "tofu", PackageAmount: decimalx.KnownInt(20), PackageUnit: "g",
		Price: price, ObservedAt: now, Available: true, Source: "synthetic package price",
	})
	require.NoError(t, err)

	generate := func(date, quantity, cap string) *v1.GeneratePlanResponse {
		t.Helper()
		request := &v1.GeneratePlanRequest{WorkspaceId: f.workspaceID, EffortWeight: 1,
			MealSlots: []*v1.MealSlot{{Date: date, SlotName: "dinner", Mode: "fixed", Quantity: quantity}}}
		if cap != "" {
			request.RequiredCheckoutBudget = &v1.CheckoutBudget{Amount: cap, Currency: "USD"}
		}
		res, err := f.client.GeneratePlan(f.ctx, connect.NewRequest(request))
		require.NoError(t, err)
		return res.Msg
	}
	apply := func(draft *v1.GeneratePlanResponse) (*connect.Response[v1.ApplyPlanResponse], error) {
		t.Helper()
		return f.client.ApplyPlan(f.ctx, connect.NewRequest(&v1.ApplyPlanRequest{
			WorkspaceId: f.workspaceID, ExpectedRevision: draft.CurrentRevision, DraftJson: draft.DraftJson,
		}))
	}
	save := func(draft *v1.GeneratePlanResponse) int64 {
		t.Helper()
		response, err := apply(draft)
		require.NoError(t, err)
		return response.Msg.Revision
	}
	assertBudget := func(draft *v1.GeneratePlanResponse, state, amount string) {
		t.Helper()
		var decoded internal.Draft
		require.NoError(t, json.Unmarshal([]byte(draft.DraftJson), &decoded))
		require.Len(t, decoded.Occurrences, 1)
		require.Equal(t, f.recipe.ID, decoded.Occurrences[0].RecipeID)
		require.Equal(t, f.recipe.Revision, decoded.Occurrences[0].RecipeRevision)
		require.NotNil(t, decoded.CheckoutBudget)
		require.Equal(t, state, decoded.CheckoutBudget.Status)
		require.Equal(t, amount, decoded.CheckoutBudget.KnownAmount)
	}
	read := func(revision int64, from, to string) []*v1.ShoppingLine {
		t.Helper()
		res, err := f.client.GetShoppingPreview(f.ctx, connect.NewRequest(&v1.GetShoppingPreviewRequest{
			WorkspaceId: f.workspaceID, ExpectedRevision: revision, FromDate: from, ToDate: to,
		}))
		require.NoError(t, err)
		return res.Msg.Lines
	}
	assertGroceries := func(revision int64, need, stock, available, missing, checkout string) {
		t.Helper()
		lines := read(revision, target, target)
		require.Len(t, lines, 1)
		line := lines[0]
		require.Equal(t, tofuShoppingKey, line.Key)
		require.Equal(t, []string{need, stock, available, missing, checkout},
			[]string{line.Need, line.Stock, line.AvailableStock, line.Missing, line.CheckoutTotal})
		t.Logf("revision %d, target groceries: need %s, on hand %s, scoped availability %q, missing %s, checkout %s",
			revision, line.Need, line.Stock, line.AvailableStock, line.Missing, line.CheckoutTotal)
	}

	save(generate(history, "1", ""))
	baseline := generate(target, "0.25", "0")
	assertBudget(baseline, internal.CheckoutBudgetWithin, "0")
	assertGroceries(save(baseline), "100 g", "120 g", "", "0 g", "0 USD")
	revision := save(generate(competing, "0.1", ""))
	initialEvents, err := f.stock.List(f.ctx, f.workspaceID)
	require.NoError(t, err)
	require.Len(t, initialEvents, 2)

	blocked := generate(target, "0.25", "0")
	assertBudget(blocked, internal.CheckoutBudgetOver, "2")
	_, err = apply(blocked)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	assertGroceries(revision, "100 g", "120 g", "80 g", "20 g", "2 USD")

	for attempt := 0; attempt < 3; attempt++ {
		draft := generate(target, "0.25", "2")
		require.Equal(t, revision, draft.CurrentRevision)
		assertBudget(draft, internal.CheckoutBudgetWithin, "2")
		revision = save(draft)
		require.Equal(t, revision, save(draft), "same request must return its original receipt")
		assertGroceries(revision, "100 g", "120 g", "80 g", "20 g", "2 USD")
		ledger, err := f.stock.List(f.ctx, f.workspaceID)
		require.NoError(t, err)
		require.Equal(t, initialEvents, ledger)
	}
	whole := read(revision, target, competing)
	require.Len(t, whole, 1)
	require.Equal(t, []string{"140 g", "120 g", "20 g"}, []string{whole[0].Need, whole[0].Stock, whole[0].Missing})
	require.Empty(t, whole[0].AvailableStock, "selections within the same window aggregate their demand once")

	// The measured cook used 20 g instead of the estimated 40 g. Its actual
	// debit remains in stock, and its planned demand must stop competing.
	draft := generate(target, "0.25", "2")
	batchID := fmt.Sprintf("cook-session:planned.%s.%x.synthetic", competing, "dinner")
	_, err = f.stock.(inventory.BatchRepository).PrepareBatch(f.ctx, f.workspaceID, "competing-cook", batchID,
		f.recipe.ID, f.recipe.Revision, decimalx.KnownInt(1), "servings",
		[]inventory.Event{{ID: batchID + ":raw:0", Kind: inventory.Preparation, ItemID: "tofu", Amount: decimalx.KnownInt(20), Unit: "g"}})
	require.NoError(t, err)
	_, err = apply(draft)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	require.Empty(t, read(revision, competing, competing))
	assertGroceries(revision, "100 g", "100 g", "", "0 g", "0 USD")
	fresh := generate(target, "0.25", "0")
	assertBudget(fresh, internal.CheckoutBudgetWithin, "0")
	assertGroceries(save(fresh), "100 g", "100 g", "", "0 g", "0 USD")
}
