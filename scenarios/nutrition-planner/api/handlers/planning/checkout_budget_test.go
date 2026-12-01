package planning

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"

	"nutrition-planner/internal/cost"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/money"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/shopping"
	"nutrition-planner/internal/workspace"
)

// [REQ:COST-005]
func TestRequiredCheckoutBudgetFencesPlanApply(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "checkout.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	for _, schema := range []string{workspace.Schema(), recipe.Schema(), internal.Schema(), inventory.Schema(), cost.Schema()} {
		_, err := db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	clock := schedule.NewFake(time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	home, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Budget test", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	_, err = recipes.Create(ctx, recipe.CreateInput{
		WorkspaceID: home.ID, Name: "Rice and beans", CanonicalYield: "1",
		Ingredients: []recipe.Ingredient{{ID: "rice", Name: "Rice", Amount: "90", Unit: "g"}, {ID: "beans", Name: "Beans", Amount: "60", Unit: "g"}},
		Methods: []recipe.Method{{ID: "assemble", Name: "Assemble", PreparationMode: "assembly", Steps: []recipe.MethodStep{
			{ID: "mix", Title: "Mix", Inputs: []string{"rice", "beans"}},
		}}},
	})
	require.NoError(t, err)
	stock, prices := inventory.NewSQLiteRepository(db), cost.NewSQLiteRepository(db)
	recordStock := func(id, item string, amount int64) {
		t.Helper()
		require.NoError(t, stock.Append(ctx, home.ID, inventory.Event{ID: id, ItemID: item, Kind: inventory.Assertion, Amount: decimalx.KnownInt(amount), Unit: "g"}))
	}
	recordPrice := func(item string, amount, minor int64) {
		t.Helper()
		price, err := money.New(minor, "USD", 2)
		require.NoError(t, err)
		_, err = prices.Create(ctx, cost.Observation{WorkspaceID: home.ID, ItemID: item, PackageAmount: decimalx.KnownInt(amount), PackageUnit: "g", Price: price, ObservedAt: clock.Now(), Available: true, Source: "test price"})
		require.NoError(t, err)
	}
	recordStock("rice-in-pantry", "rice", 10)
	recordStock("beans-in-pantry", "beans", 10)
	recordPrice("rice", 100, 299)
	plans := internal.NewSQLiteRepository(db, clock)
	h := NewConnectHandler(workspaces, recipes, nil, plans, nil, nil, nil, shopping.Evidence{Costs: prices, Inventory: stock, Now: clock.Now})
	generate := func(cap string) (internal.Draft, *v1.GeneratePlanResponse) {
		t.Helper()
		result, err := h.GeneratePlan(ctx, connect.NewRequest(&v1.GeneratePlanRequest{
			WorkspaceId: home.ID, Dates: []string{"2026-12-02"}, EffortWeight: 1,
			RequiredCheckoutBudget: &v1.CheckoutBudget{Amount: cap, Currency: "USD"},
		}))
		require.NoError(t, err)
		var draft internal.Draft
		require.NoError(t, json.Unmarshal([]byte(result.Msg.DraftJson), &draft))
		require.Len(t, draft.Occurrences, 1)
		return draft, result.Msg
	}
	apply := func(req *v1.GeneratePlanResponse) (*connect.Response[v1.ApplyPlanResponse], error) {
		return h.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{WorkspaceId: home.ID, ExpectedRevision: req.CurrentRevision, DraftJson: req.DraftJson}))
	}
	incomplete, draft := generate("10")
	require.Equal(t, internal.CheckoutBudgetIncomplete, incomplete.CheckoutBudget.Status)
	require.Equal(t, "2.99", incomplete.CheckoutBudget.KnownAmount)
	require.Equal(t, []string{"Beans"}, incomplete.CheckoutBudget.UnknownItems)
	_, err = apply(draft)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	recordPrice("beans", 40, 155)
	over, draft := generate("6.08")
	require.Equal(t, internal.CheckoutBudgetOver, over.CheckoutBudget.Status)
	require.Equal(t, "6.09", over.CheckoutBudget.KnownAmount)
	_, err = apply(draft)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	within, draft := generate("6.09")
	require.Equal(t, internal.CheckoutBudgetWithin, within.CheckoutBudget.Status)
	recordStock("beans-now-stocked", "beans", 60)
	_, err = apply(draft)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	require.ErrorContains(t, err, "Checkout evidence changed")
	rev, raw, err := plans.Get(ctx, home.ID)
	require.NoError(t, err)
	require.Zero(t, rev)
	require.Empty(t, raw)

	within, draft = generate("6.09")
	require.Equal(t, "2.99", within.CheckoutBudget.KnownAmount)
	applied, err := apply(draft)
	require.NoError(t, err)
	require.EqualValues(t, 1, applied.Msg.Revision)
	require.NotContains(t, applied.Msg.PlanJson, "checkoutBudget")
	_, raw, err = plans.Get(ctx, home.ID)
	require.NoError(t, err)
	require.NotContains(t, raw, "checkoutBudget")
	retry, err := apply(draft)
	require.NoError(t, err)
	require.Equal(t, applied.Msg.Revision, retry.Msg.Revision)
}
