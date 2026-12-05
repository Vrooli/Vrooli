package planning

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	planningconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning/planning_v1connect"

	"nutrition-planner/internal/cost"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/shopping"
	"nutrition-planner/internal/workspace"
)

func TestShoppingPickupMountedQuantityAndAtomicClaim(t *testing.T) {
	f := newPickupFixture(t)
	row := f.row()
	require.Equal(t, "800 g", row.Need)
	require.Equal(t, "100 g", row.Stock)
	require.Equal(t, "700 g", row.Missing)
	require.Equal(t, "700", row.PickupAmount)

	first := f.stage("first-pack", "", "0.4", "kg")
	require.Equal(t, "400", first.Amount)
	require.Equal(t, "g", first.Unit)
	require.True(t, first.StockCompatible)
	require.Equal(t, first, f.stage("first-pack", "", "0.4", "kg"))
	_, err := f.client.SetShoppingChecked(f.ctx, connect.NewRequest(&v1.SetShoppingCheckedRequest{WorkspaceId: f.workspaceID, LineKey: tofuShoppingKey, Checked: false}))
	require.NoError(t, err)
	row = f.row()
	require.Equal(t, "first-pack", row.GetPickup().GetId())
	require.Equal(t, "300 g", row.RemainingToPickUp)
	require.Equal(t, "700 g", row.Missing)
	require.Equal(t, "100 g", row.Stock)

	legacy := tofuActual("", "400", "g")
	require.Equal(t, connect.CodeAborted, connect.CodeOf(f.confirm("legacy-duplicate", legacy)))

	_, err = f.db.Exec(`CREATE TRIGGER fail_purchase BEFORE INSERT ON inventory_events
		WHEN NEW.kind='purchase' BEGIN SELECT RAISE(ABORT,'injected purchase failure'); END;`)
	require.NoError(t, err)
	line := tofuActual(first.Id, first.Amount, first.Unit)
	require.Equal(t, connect.CodeInternal, connect.CodeOf(f.confirm("first-trip", line)))
	require.Equal(t, "first-pack", f.row().GetPickup().GetId())
	require.Nil(t, f.preview("first-trip").GetPurchaseLookup().GetReceipt())
	require.Equal(t, "100", f.stockTotal())
	_, err = f.db.Exec("DROP TRIGGER fail_purchase")
	require.NoError(t, err)

	type result struct {
		reviewID string
		err      error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	for _, id := range []string{"first-trip", "competing-trip"} {
		go func() {
			<-start
			results <- result{id, f.confirm(id, line)}
		}()
	}
	close(start)
	winner, loser := <-results, <-results
	if winner.err != nil {
		winner, loser = loser, winner
	}
	require.NoError(t, winner.err)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(loser.err))
	receipt := f.preview(winner.reviewID).GetPurchaseLookup().GetReceipt()
	require.Equal(t, winner.reviewID, receipt.GetReviewId())
	require.Equal(t, "first-pack", receipt.GetLines()[0].GetPickupId())
	require.Empty(t, receipt.GetLines()[0].GetPrice())
	require.Nil(t, f.preview(loser.reviewID).GetPurchaseLookup().GetReceipt())
	require.NoError(t, f.confirm(winner.reviewID, line), "winning payload replays after a lost response")
	require.Equal(t, "500", f.stockTotal())
	require.Nil(t, f.row().GetPickup())
	require.Equal(t, "300 g", f.row().Missing)

	second := f.stage("second-pack", "", "400", "g")
	require.Equal(t, "0 g", f.row().RemainingToPickUp)
	require.NoError(t, f.confirm("second-trip", tofuActual(second.Id, second.Amount, second.Unit)))
	require.Equal(t, "900", f.stockTotal())
	require.Equal(t, "900 g", f.row().Stock)

	require.NoError(t, f.stock.Append(f.ctx, f.workspaceID, inventory.Event{
		ID: "preparation", Kind: inventory.Preparation, ItemID: "tofu", Amount: decimalx.KnownInt(600), Unit: "g",
	}))
	_, err = f.client.RecoverShoppingPurchase(f.ctx, connect.NewRequest(&v1.RecoverShoppingPurchaseRequest{
		WorkspaceId: f.workspaceID, ReviewId: "second-trip",
	}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "cannot reverse a pack whose stock has been used")
	require.Equal(t, "300", f.stockTotal())
	_, err = f.client.RecoverShoppingPurchase(f.ctx, connect.NewRequest(&v1.RecoverShoppingPurchaseRequest{
		WorkspaceId: f.workspaceID, ReviewId: "second-trip", ReplacementReviewId: "corrected-second-trip",
		Lines: []*v1.ShoppingPurchaseActual{tofuActual(second.Id, "200", "g")},
	}))
	require.NoError(t, err)
	require.Equal(t, "100", f.stockTotal())
	original := f.preview("second-trip").GetPurchaseLookup().GetReceipt()
	require.Equal(t, "corrected-second-trip", original.GetReplacementReviewId())
	require.Equal(t, second.Id, original.GetLines()[0].GetPickupId())
}

// [REQ:SYS-006]
func TestOfflineShoppingReplayFencesPlanAndOnlyStagesOnePickup(t *testing.T) {
	f := newPickupFixture(t)
	revision := f.preview("").Revision
	stale := revision - 1
	check := &v1.SetShoppingCheckedRequest{WorkspaceId: f.workspaceID, LineKey: tofuShoppingKey, Checked: true, ExpectedPlanRevision: &stale}
	_, err := f.client.SetShoppingChecked(f.ctx, connect.NewRequest(check))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	require.False(t, f.row().Checked)

	pickup := &v1.SetShoppingPickupRequest{WorkspaceId: f.workspaceID, LineKey: tofuShoppingKey, PickupId: "offline-amount", Amount: "700", Unit: "g", ExpectedPlanRevision: &stale}
	_, err = f.client.SetShoppingPickup(f.ctx, connect.NewRequest(pickup))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	require.Nil(t, f.row().Pickup)

	check.ExpectedPlanRevision = &revision
	for range 2 {
		resp, err := f.client.SetShoppingChecked(f.ctx, connect.NewRequest(check))
		require.NoError(t, err)
		require.True(t, resp.Msg.Checked)
	}
	var count int
	require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM shopping_checks WHERE workspace_id=? AND line_key=?`, f.workspaceID, tofuShoppingKey).Scan(&count))
	require.Equal(t, 1, count)

	pickup.ExpectedPlanRevision = &revision
	first, err := f.client.SetShoppingPickup(f.ctx, connect.NewRequest(pickup))
	require.NoError(t, err)
	pickup.ExpectedPlanRevision = &stale
	retry, err := f.client.SetShoppingPickup(f.ctx, connect.NewRequest(pickup))
	require.NoError(t, err, "an immutable operation already accepted can recover its receipt")
	require.Equal(t, first.Msg.Pickup, retry.Msg.Pickup)
	require.Equal(t, "0 g", f.row().RemainingToPickUp)
	require.Equal(t, "100", f.stockTotal())
}

func TestShoppingPickupMountedPlanChangesAndPurchaseOnly(t *testing.T) {
	f := newPickupFixture(t)
	original := f.stage("older-edit", "", "400", "g")
	_, err := f.client.SetShoppingPickup(f.ctx, connect.NewRequest(&v1.SetShoppingPickupRequest{
		WorkspaceId: f.workspaceID, LineKey: tofuShoppingKey, PickupId: "stale-edit", Amount: "450", Unit: "g",
	}))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))

	f.applyPlan("3")
	require.Equal(t, "1200 g", f.row().Need)
	require.Equal(t, "700 g", f.row().RemainingToPickUp)
	require.Equal(t, original.Id, f.row().GetPickup().GetId())

	badUnit := f.stage("package-edit", original.Id, "1", "package")
	require.False(t, badUnit.StockCompatible)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(f.confirm("stale-review", tofuActual(original.Id, original.Amount, original.Unit))))
	line := tofuActual(badUnit.Id, badUnit.Amount, badUnit.Unit)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(f.confirm("package-review", line)))
	require.Equal(t, badUnit.Id, f.row().GetPickup().GetId())
	require.Equal(t, "100", f.stockTotal())

	f.applyPlan("")
	require.Equal(t, badUnit.Id, f.row().GetPickup().GetId(), "a plan removal preserves the unconfirmed acquisition")
	line.PurchaseOnly = true
	require.NoError(t, f.confirm("package-review", line))
	receipt := f.preview("package-review").GetPurchaseLookup().GetReceipt()
	require.True(t, receipt.GetLines()[0].GetPurchaseOnly())
	require.Equal(t, "Firm tofu", receipt.GetLines()[0].GetLabel())
	require.Equal(t, "100", f.stockTotal())
	require.Empty(t, f.preview("").GetLines())

	_, err = f.client.RecoverShoppingPurchase(f.ctx, connect.NewRequest(&v1.RecoverShoppingPurchaseRequest{
		WorkspaceId: f.workspaceID, ReviewId: "package-review",
	}))
	require.NoError(t, err)
	require.Equal(t, "100", f.stockTotal())
}

func TestShoppingPickupMountedClearDoesNotUndoANewerPickup(t *testing.T) {
	f := newPickupFixture(t)
	f.stage("first", "", "400", "g")
	require.Nil(t, f.stage("clear", "first", "0", ""))
	require.Nil(t, f.stage("clear", "first", "0", ""))
	next := f.stage("second", "", "300", "g")
	_, err := f.client.SetShoppingPickup(f.ctx, connect.NewRequest(&v1.SetShoppingPickupRequest{
		WorkspaceId: f.workspaceID, LineKey: tofuShoppingKey, PickupId: "clear", ExpectedPickupId: "first", Amount: "0",
	}))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	require.Equal(t, next.Id, f.row().GetPickup().GetId())
	require.Equal(t, "100", f.stockTotal())
}

const tofuShoppingKey = "ingredient:tofu"

type pickupFixture struct {
	t           *testing.T
	ctx         context.Context
	db          *sql.DB
	client      planningconnect.PlanningServiceClient
	plans       internal.Repository
	stock       inventory.Repository
	recipe      recipe.Recipe
	workspaceID string
	revision    int64
}

func newPickupFixture(t *testing.T) *pickupFixture {
	t.Helper()
	ctx := context.Background()
	dsn, err := storage.SQLiteDSNAt(filepath.Join(t.TempDir(), "pickup.db"), storage.SQLiteTuning{})
	require.NoError(t, err)
	db, err := sql.Open("sqlite", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(4)
	for _, schema := range []string{workspace.Schema(), recipe.Schema(), internal.Schema(), shopping.Schema(), inventory.Schema(), cost.Schema()} {
		_, err := db.Exec(schema)
		require.NoError(t, err)
	}
	clock := schedule.System()
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	space, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Pickup fixture", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	item, err := recipes.Create(ctx, recipe.CreateInput{
		WorkspaceID: space.ID, Name: "Tofu tray", CanonicalYield: "2", ServingUnit: "servings",
		Ingredients: []recipe.Ingredient{{ID: "tofu", Name: "Firm tofu", Amount: "800", Unit: "g"}},
		Methods: []recipe.Method{{ID: "roast", PreparationMode: "ready_to_eat", Steps: []recipe.MethodStep{
			{ID: "roast-tofu", Instruction: "Roast tofu", Inputs: []string{"tofu"}},
		}}},
	})
	require.NoError(t, err)
	plans := internal.NewSQLiteRepository(db, clock)
	stock := inventory.NewSQLiteRepository(db)
	require.NoError(t, stock.Append(ctx, space.ID, inventory.Event{
		ID: "existing-raw", Kind: inventory.Assertion, ItemID: "tofu", Amount: decimalx.KnownInt(100), Unit: "g",
	}))
	repo := shopping.NewSQLiteRepository(db, clock)
	path, handler := planningconnect.NewPlanningServiceHandler(NewConnectHandler(workspaces, recipes, nil, plans, repo, nil, nil,
		shopping.Evidence{Inventory: stock, Costs: cost.NewSQLiteRepository(db), Now: clock.Now},
	))
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	f := &pickupFixture{
		t: t, ctx: ctx, db: db, client: planningconnect.NewPlanningServiceClient(server.Client(), server.URL),
		plans: plans, stock: stock, recipe: item, workspaceID: space.ID,
	}
	f.applyPlan("2")
	return f
}

func (f *pickupFixture) applyPlan(quantity string) {
	f.t.Helper()
	draft := internal.Draft{Occurrences: []internal.Occurrence{{Date: "2026-10-05", SlotName: "dinner", Mode: "open", Quantity: "1"}}}
	if quantity != "" {
		draft.Occurrences = []internal.Occurrence{{
			Date: "2026-10-05", SlotName: "dinner", Mode: "fixed", Quantity: quantity,
			RecipeID: f.recipe.ID, RecipeRevision: f.recipe.Revision, RecipeName: f.recipe.Name,
		}}
	}
	raw, err := json.Marshal(draft)
	require.NoError(f.t, err)
	f.revision, err = f.plans.Apply(f.ctx, f.workspaceID, f.revision, string(raw))
	require.NoError(f.t, err)
}

func (f *pickupFixture) stage(id, expected, amount, unit string) *v1.ShoppingPickup {
	f.t.Helper()
	response, err := f.client.SetShoppingPickup(f.ctx, connect.NewRequest(&v1.SetShoppingPickupRequest{
		WorkspaceId: f.workspaceID, LineKey: tofuShoppingKey, PickupId: id, ExpectedPickupId: expected, Amount: amount, Unit: unit,
	}))
	require.NoError(f.t, err)
	return response.Msg.GetPickup()
}

func (f *pickupFixture) preview(reviewID string) *v1.GetShoppingPreviewResponse {
	f.t.Helper()
	response, err := f.client.GetShoppingPreview(f.ctx, connect.NewRequest(&v1.GetShoppingPreviewRequest{
		WorkspaceId: f.workspaceID, ExpectedRevision: f.revision, PurchaseReviewId: reviewID,
		FromDate: "2026-10-05", ToDate: "2026-10-05",
	}))
	require.NoError(f.t, err)
	return response.Msg
}

func (f *pickupFixture) row() *v1.ShoppingLine {
	f.t.Helper()
	rows := f.preview("").GetLines()
	require.Len(f.t, rows, 1)
	require.Equal(f.t, tofuShoppingKey, rows[0].GetKey())
	return rows[0]
}

func tofuActual(id, amount, unit string) *v1.ShoppingPurchaseActual {
	return &v1.ShoppingPurchaseActual{LineKey: tofuShoppingKey, ItemId: "tofu", Amount: amount, Unit: unit, PickupId: id}
}

func (f *pickupFixture) confirm(id string, line *v1.ShoppingPurchaseActual) error {
	_, err := f.client.ConfirmShoppingPurchases(f.ctx, connect.NewRequest(&v1.ConfirmShoppingPurchasesRequest{
		WorkspaceId: f.workspaceID, ReviewId: id, Lines: []*v1.ShoppingPurchaseActual{line},
	}))
	return err
}

func (f *pickupFixture) stockTotal() string {
	f.t.Helper()
	events, err := f.stock.List(f.ctx, f.workspaceID)
	require.NoError(f.t, err)
	state := inventory.NewState()
	for _, event := range events {
		state, err = inventory.Apply(state, event)
		require.NoError(f.t, err)
	}
	return state.OnHand["tofu"].String()
}
