package inventory

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/planning"
)

func newPreparedPlanBehaviorRepo(t *testing.T, draft *planning.Draft) (*sql.DB, *sqliteRepository) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	for _, schema := range []string{Schema(), planning.Schema()} {
		_, err = db.Exec(schema)
		require.NoError(t, err)
	}
	if draft != nil {
		encoded, err := json.Marshal(draft)
		require.NoError(t, err)
		_, err = planning.NewSQLiteRepository(db, schedule.System()).Apply(context.Background(), "home", 0, string(encoded))
		require.NoError(t, err)
	}
	return db, NewSQLiteRepository(db).(*sqliteRepository)
}

func addPreparedPlanBatch(t *testing.T, db *sql.DB, id, recipe string, revision int64, yield, available string) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO inventory_batches(workspace_id,batch_id,recipe_id,recipe_revision,yield_amount,available_amount,unit) VALUES(?,?,?,?,?,?,?)`,
		"home", id, recipe, revision, yield, available, "servings")
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO inventory_batch_preparations(workspace_id,batch_id,event_id,initial_yield,raw_event_ids) VALUES(?,?,?,?,?)`,
		"home", id, "cook-"+id, yield, "[]")
	require.NoError(t, err)
}

func TestConfirmedCookingSourcesRequiresValidPlannedPreparationReceipt(t *testing.T) {
	ctx := context.Background()
	db, repo := newPreparedPlanBehaviorRepo(t, nil)
	addPreparedPlanBatch(t, db, "cook-session:planned.2026-12-01.64696e6e6572.active", "soup", 2, "3", "1")
	addPreparedPlanBatch(t, db, "legacy-batch", "soup", 2, "3", "3")
	addPreparedPlanBatch(t, db, "cook-session:planned.2026-12-02.6c756e6368.active", "soup", 2, "not-a-number", "3")
	addPreparedPlanBatch(t, db, "cook-session:planned.2026-12-03.627265616b66617374.active", "soup", 2, "0", "0")

	sources, err := repo.ConfirmedCookingSources(ctx, "home")
	require.NoError(t, err)
	require.Equal(t, map[CookingSource]bool{{
		Meal: planning.MealSlotKey{Date: "2026-12-01", Slot: "dinner"}, Recipe: planning.RecipeVersion{ID: "soup", Revision: 2},
	}: true}, sources)

	empty, err := repo.ConfirmedCookingSources(ctx, "other-workspace")
	require.NoError(t, err)
	require.Empty(t, empty)
}

func TestCheckPlannedPortionValidatesServeAndUndoReceipts(t *testing.T) {
	ctx := context.Background()
	meal := planning.Occurrence{Date: "2026-12-01", SlotName: "dinner", RecipeID: "soup", RecipeRevision: 2, Quantity: "2"}
	draft := planning.Draft{Occurrences: []planning.Occurrence{meal}}
	db, repo := newPreparedPlanBehaviorRepo(t, &draft)
	batchID := "cook-session:planned.2026-12-01.64696e6e6572.active"
	addPreparedPlanBatch(t, db, batchID, "soup", 2, "3", "3")

	serveID := "plan-portion:2026-12-01:dinner:serve:1"
	amount := decimalx.KnownInt(1)
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	require.NoError(t, (&sqliteRepository{db: tx}).checkPlannedPortion(ctx, "home", serveID, batchID, amount, "servings", false))
	require.NoError(t, tx.Rollback())

	ordinary := repo.checkPlannedPortion(ctx, "home", "manual-portion", batchID, amount, "servings", false)
	require.NoError(t, ordinary, "ordinary portions do not require a plan reservation")
	require.ErrorContains(t, repo.checkPlannedPortion(ctx, "home", "plan-portion:broken", batchID, amount, "servings", false), "invalid planned portion identity")
	require.ErrorContains(t, repo.checkPlannedPortion(ctx, "home", "plan-portion:2026-12-01:dinner:undo:1", batchID, amount, "servings", false), "invalid planned portion identity")
	require.ErrorContains(t, repo.checkPlannedPortion(ctx, "home", serveID, batchID, amount, "servings", false), "stock transaction")

	original := Event{ID: serveID, Kind: BatchPortion, BatchID: batchID, Amount: amount, Unit: "servings"}
	require.NoError(t, repo.Append(ctx, "home", original))
	undoID := "plan-portion:2026-12-01:dinner:undo:1"
	require.NoError(t, repo.checkPlannedPortion(ctx, "home", undoID, batchID, amount, "servings", true))
	require.ErrorContains(t, repo.checkPlannedPortion(ctx, "home", undoID, "another-batch", amount, "servings", true), "undo must match")
	require.ErrorContains(t, repo.checkPlannedPortion(ctx, "home", "plan-portion:2026-12-01:dinner:undo:2", batchID, amount, "servings", true), "undo must match")
}

func TestCheckPlannedPortionRejectsMissingOrInsufficientCoverage(t *testing.T) {
	ctx := context.Background()
	meal := planning.Occurrence{Date: "2026-12-01", SlotName: "dinner", RecipeID: "soup", RecipeRevision: 2, Quantity: "2"}
	draft := planning.Draft{Occurrences: []planning.Occurrence{meal}}
	db, _ := newPreparedPlanBehaviorRepo(t, &draft)
	batchID := "cook-session:planned.2026-12-01.64696e6e6572.active"
	addPreparedPlanBatch(t, db, batchID, "soup", 2, "1", "1")
	check := func(id, selectedBatch string, amount decimalx.Decimal) error {
		t.Helper()
		tx, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer tx.Rollback()
		return (&sqliteRepository{db: tx}).checkPlannedPortion(ctx, "home", id, selectedBatch, amount, "servings", false)
	}
	serveID := "plan-portion:2026-12-01:dinner:serve:2"
	require.ErrorContains(t, check(serveID, "missing-batch", decimalx.KnownInt(1)), "no longer covers")
	require.ErrorContains(t, check(serveID, batchID, decimalx.KnownInt(1)), "lacks measured coverage")

	// An unplanned or stale plan identity cannot borrow a reservation from another meal.
	otherMealBatch := "cook-session:planned.2026-12-02.64696e6e6572.active"
	addPreparedPlanBatch(t, db, otherMealBatch, "soup", 2, "3", "3")
	require.ErrorContains(t, check("plan-portion:2026-12-02:dinner:serve:3", otherMealBatch, decimalx.KnownInt(1)), "no longer covers")
}
