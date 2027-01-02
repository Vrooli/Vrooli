package inventory

import (
	"context"
	"database/sql"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"nutrition-planner/internal/decimalx"
)

func TestConcurrentPreparationReplaysCanonicalMeasurementsAfterStockChanges(t *testing.T) {
	db, err := sql.Open("sqlite", "file:"+t.TempDir()+"/stock.db?_pragma=busy_timeout(3000)")
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	ctx := context.Background()
	repo := NewSQLiteRepository(db).(BatchRepository)
	raw := []Event{
		{ItemID: "rice", Amount: decimalx.KnownInt(100), Unit: "g"},
		{ItemID: "rice", Amount: decimalx.KnownInt(2), Unit: "cup"},
		{ItemID: "oil", Amount: decimalx.KnownInt(1), Unit: "tbsp"},
	}
	yield := decimalx.KnownInt(3)
	reversed := slices.Clone(raw)
	slices.Reverse(reversed)
	reversed[0].Unit = " tbsp "
	reversed[0].Amount = invDecimal(t, "1.000")
	results := make(chan error, 4)
	for _, requirements := range [][]Event{raw, reversed, raw, reversed} {
		go func() {
			_, err := repo.PrepareBatch(ctx, "workspace", "cook", "batch", "recipe", 1, yield, "serving", requirements)
			results <- err
		}()
	}
	for range cap(results) {
		require.NoError(t, <-results)
	}
	_, err = repo.ConsumeBatchPortion(ctx, "workspace", "lunch", "batch", decimalx.KnownInt(1), "serving", "recipe", false)
	require.NoError(t, err)
	_, err = repo.CorrectBatchYield(ctx, "workspace", "recount", "batch", decimalx.KnownInt(2), "serving")
	require.NoError(t, err)
	replayed, err := repo.PrepareBatch(ctx, "workspace", "cook", "batch", "recipe", 1, yield, "serving", reversed)
	require.NoError(t, err)
	require.Equal(t, "2", replayed.Yield.String())
	require.Equal(t, "1", replayed.Available.String())
	recorded, err := repo.List(ctx, "workspace")
	require.NoError(t, err)
	var movements []string
	for _, event := range recorded {
		if event.Kind == Preparation {
			movements = append(movements, event.ItemID+" "+event.Amount.String()+" "+event.Unit)
		}
	}
	require.ElementsMatch(t, []string{"rice 100 g", "rice 2 cup", "oil 1 tbsp"}, movements)
}

func TestPreparationAllowsYieldOnlyAndPreservesLegacyBatches(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	ctx := context.Background()
	_, err = db.ExecContext(ctx, `INSERT INTO inventory_batches(workspace_id,batch_id,recipe_id,recipe_revision,yield_amount,available_amount,unit) VALUES('w','legacy','recipe',1,'3','2','serving')`)
	require.NoError(t, err)
	repo := NewSQLiteRepository(db).(BatchRepository)
	yield := decimalx.KnownInt(3)
	_, err = repo.PrepareBatch(ctx, "w", "legacy-cook", "legacy", "recipe", 1, yield, "serving", nil)
	require.ErrorContains(t, err, "no matching preparation receipt")
	stock, err := repo.ListBatches(ctx, "w")
	require.NoError(t, err)
	require.Len(t, stock, 1)
	require.Equal(t, "2", stock[0].Available.String())
	for range 2 {
		batch, err := repo.PrepareBatch(ctx, "w", "new-cook", "new", "recipe", 1, yield, "serving", nil)
		require.NoError(t, err)
		require.Equal(t, "3", batch.Available.String())
	}
	events, err := repo.List(ctx, "w")
	require.NoError(t, err)
	require.Empty(t, events)
}
