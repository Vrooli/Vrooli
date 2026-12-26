package shopping

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/planning"
)

func TestPurchaseDemandRequiresConfirmedCookingAtTheExactPlanPin(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	_, err = db.ExecContext(ctx, inventory.Schema())
	require.NoError(t, err)
	stock := inventory.NewSQLiteRepository(db).(inventory.BatchRepository)
	const workspace, otherWorkspace = "workspace-a", "workspace-b"
	const dinner = "64696e6e6572"
	const first = "2026-11-30"
	meal := planning.Occurrence{Date: first, SlotName: "dinner", RecipeID: "tofu", RecipeRevision: 2, Quantity: "2"}
	leftover := meal
	leftover.Date, leftover.SlotName = "2026-12-01", "lunch"
	leftover.LeftoverSourceDate, leftover.LeftoverSourceSlot = first, "dinner"
	draft := planning.Draft{Occurrences: []planning.Occurrence{meal, leftover}}
	checkDemand := func(t *testing.T, workspaceID string, repo inventory.Repository, want string) {
		t.Helper()
		actual, err := PurchaseDemand(ctx, workspaceID, draft, repo)
		require.NoError(t, err)
		if want == "" {
			require.Empty(t, actual.Occurrences)
		} else {
			require.Len(t, actual.Occurrences, 1)
			require.Equal(t, meal.Key(), actual.Occurrences[0].Key())
			require.Equal(t, want, actual.Occurrences[0].PrepQuantity())
		}
		require.Equal(t, []planning.Occurrence{meal, leftover}, draft.Occurrences)
	}
	prepare := func(workspaceID, name, date, slot, recipeID string, revision int64) string {
		t.Helper()
		batchID := "cook-session:planned." + date + "." + slot + "." + name
		_, err := stock.PrepareBatch(ctx, workspaceID, "review:"+name, batchID, recipeID, revision, decimalx.KnownInt(3), "servings", nil)
		require.NoError(t, err)
		return batchID
	}
	checkDemand(t, workspace, nil, "4")
	checkDemand(t, workspace, stock, "4")
	prepare(otherWorkspace, "other-workspace", first, dinner, meal.RecipeID, meal.RecipeRevision)
	prepare(workspace, "other-date", leftover.Date, dinner, meal.RecipeID, meal.RecipeRevision)
	prepare(workspace, "other-slot", first, "6c756e6368", meal.RecipeID, meal.RecipeRevision)
	prepare(workspace, "other-recipe", first, dinner, "oats", meal.RecipeRevision)
	prepare(workspace, "other-revision", first, dinner, meal.RecipeID, 1)
	_, err = stock.PrepareBatch(ctx, workspace, "unlinked", "cook-session:unlinked", meal.RecipeID, meal.RecipeRevision, decimalx.KnownInt(3), "servings", nil)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO inventory_batches
		(workspace_id,batch_id,recipe_id,recipe_revision,yield_amount,available_amount,unit) VALUES(?,?,?,?,?,?,?)`,
		workspace, "cook-session:planned."+first+"."+dinner+".legacy", meal.RecipeID, meal.RecipeRevision, "3", "3", "servings")
	require.NoError(t, err)
	unknown := prepare(workspace, "unknown", first, dinner, meal.RecipeID, meal.RecipeRevision)
	_, err = db.ExecContext(ctx, `UPDATE inventory_batch_preparations SET initial_yield='unknown' WHERE workspace_id=? AND batch_id=?`, workspace, unknown)
	require.NoError(t, err)
	checkDemand(t, workspace, stock, "4")

	confirmed := prepare(workspace, "confirmed", first, dinner, meal.RecipeID, meal.RecipeRevision)
	checkDemand(t, workspace, stock, "")
	consumed, err := stock.ConsumeBatchPortion(ctx, workspace, "served", confirmed, decimalx.KnownInt(3), "servings", meal.RecipeID, false)
	require.NoError(t, err)
	require.Equal(t, "0", consumed.Available.String())
	checkDemand(t, workspace, stock, "")
}
