package portability

import (
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
)

func TestNativeWorkspacePreservesPreparedIntakesAndExactReversal(t *testing.T) {
	ctx := t.Context()
	db := restoreDB(t)
	clock := schedule.System()
	_, err := db.ExecContext(ctx, `INSERT INTO workspaces(id,name,owner_subject,revision,created_at,updated_at)
		VALUES('source','Source','actor',1,'now','now')`)
	require.NoError(t, err)
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	meal, err := recipes.Create(ctx, recipe.CreateInput{ID: "tofu", WorkspaceID: "source", Name: "Tofu"})
	require.NoError(t, err)
	date := "2026-11-30"
	pin := planning.RecipeVersion{ID: meal.ID, Revision: meal.Revision}
	slot := planning.MealSlotKey{Date: date, Slot: "dinner"}
	draft := planning.Draft{Occurrences: []planning.Occurrence{{
		Date: slot.Date, SlotName: slot.Slot, Quantity: "2", RecipeID: meal.ID, RecipeRevision: meal.Revision, RecipeName: meal.Name,
	}}}
	raw, err := json.Marshal(draft)
	require.NoError(t, err)
	planRev, err := planning.NewSQLiteRepository(db, clock).Apply(ctx, "source", 0, string(raw))
	require.NoError(t, err)
	const batchID = "cook-session:planned.2026-11-30.64696e6e6572.native"
	stock := inventory.NewSQLiteRepository(db).(inventory.BatchRepository)
	require.NoError(t, stock.Append(ctx, "source", inventory.Event{ID: "purchase", Kind: inventory.Purchase, ItemID: "tofu",
		Amount: decimalx.KnownInt(500), Unit: "g"}))
	_, err = stock.PrepareBatch(ctx, "source", "prepare", batchID, meal.ID, meal.Revision, decimalx.KnownInt(3), "servings",
		[]inventory.Event{{ItemID: "tofu", Amount: decimalx.KnownInt(400), Unit: "g"}})
	require.NoError(t, err)
	intakes := inventory.NewPreparedIntakes(db)
	input := inventory.PreparedIntakeInput{Meal: slot, Recipe: pin, PlanRevision: planRev, BatchID: batchID, Quantity: decimalx.KnownInt(1)}
	noGeneric := func(*sql.Tx) error { return nil }
	for _, id := range []string{"first", "second"} {
		input.OperationID = id
		_, err = intakes.Record(ctx, "source", input, noGeneric)
		require.NoError(t, err)
	}
	undone, err := intakes.Undo(ctx, "source", "undo-second", "second")
	require.NoError(t, err)
	source, err := readStockSnapshot(ctx, db, "source")
	require.NoError(t, err)
	content, err := Workspace(WorkspaceSnapshot{ID: "source", Recipes: []recipe.Recipe{meal}, Stock: source})
	require.NoError(t, err)
	envelope, err := ImportWorkspace(content)
	require.NoError(t, err)
	_, err = NewSQLiteRestorer(db, clock).ApplyWorkspace(ctx, "w1", 3, "import-linked", envelope)
	require.NoError(t, err)
	restored, err := intakes.List(ctx, "w1", date, date)
	require.NoError(t, err)
	require.Len(t, restored, 3)
	require.Equal(t, "first", inventory.PreparedOperationID(restored[0].ID))
	require.NotEqual(t, meal.ID, restored[0].RecipeID)
	require.Equal(t, undone.Intake, restored[2].Intake)
	require.Equal(t, "undo-second", inventory.PreparedOperationID(restored[2].ID))
	require.Equal(t, "second", inventory.PreparedOperationID(restored[2].Intake.CorrectionOf))
	replayed, err := intakes.Undo(ctx, "w1", "undo-second", "second")
	require.NoError(t, err)
	require.Equal(t, restored[2], replayed)
	_, err = intakes.Undo(ctx, "w1", "already-undone", "second")
	require.ErrorIs(t, err, inventory.ErrPreparedIntakeReversed)
	_, err = intakes.Undo(ctx, "w1", "undo-first", "first")
	require.NoError(t, err)
	batches, err := stock.ListBatches(ctx, "w1")
	require.NoError(t, err)
	require.Len(t, batches, 1)
	require.Equal(t, "3", batches[0].Available.String())
	rawBasis, err := intakes.RawBasis(ctx, "w1", batchID)
	require.NoError(t, err)
	require.Len(t, rawBasis, 1)
	require.Equal(t, "400", rawBasis[0].Amount.String())
}
