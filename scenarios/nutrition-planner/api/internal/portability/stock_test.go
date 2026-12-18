package portability

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/shopping"
)

// [REQ:PORT-006]
func TestWorkspaceStockRoundTripPreservesBatchesAndReceiptRecovery(t *testing.T) {
	ctx := context.Background()
	db := restoreDB(t)
	clock := schedule.System()
	_, err := db.ExecContext(ctx, `INSERT INTO workspaces(id,name,owner_subject,revision,created_at,updated_at)
		VALUES('source','Source','actor',1,'now','now')`)
	require.NoError(t, err)
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	meal, err := recipes.Create(ctx, recipe.CreateInput{ID: "bean-bowls", WorkspaceID: "source", Name: "Bean bowls"})
	require.NoError(t, err)
	stock := inventory.NewSQLiteRepository(db)
	one, three, five := decimalx.KnownInt(1), decimalx.KnownInt(3), decimalx.KnownInt(5)
	before := inventory.Event{ID: "destination-stock", Kind: inventory.Assertion, ItemID: "rice", Unit: "g", Amount: three}
	require.NoError(t, stock.Append(ctx, "w1", before))
	original, err := readStockSnapshot(ctx, db, "w1")
	require.NoError(t, err)
	evidence := inventory.Event{ID: "fridge-beans", Kind: inventory.Assertion, ItemID: "beans", AmountMode: inventory.AmountQualitative,
		Amount: decimalx.Unknown, Expression: "one unopened jar", Storage: "fridge", LotID: "jar-a",
		BestBeforeDate: "2026-12-05", UseSoon: true, CreatedAt: time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)}
	require.NoError(t, stock.Append(ctx, "source", evidence))
	require.NoError(t, stock.Append(ctx, "source", inventory.Event{ID: "backup-beans", Kind: inventory.Purchase,
		ItemID: "beans", Unit: "g", Amount: decimalx.KnownInt(300)}))

	shoppingRepo := shopping.NewSQLiteRepository(db, clock)
	require.NoError(t, shoppingRepo.ConfirmPurchases(ctx, "source", "trip", []shopping.PurchaseLine{
		{Key: "ingredient:beans", ItemID: "beans", Amount: decimalx.KnownInt(250), Unit: "g", Price: "3.20"},
	}))
	batches := stock.(inventory.BatchRepository)
	raw := []inventory.Event{{ItemID: "beans", Amount: decimalx.KnownInt(120), Unit: "g"}}
	_, err = batches.PrepareBatch(ctx, "source", "make-beans", "bean-batch", meal.ID, meal.Revision, three, "bowl", raw)
	require.NoError(t, err)
	_, err = batches.ConsumeBatchPortion(ctx, "source", "portion", "bean-batch", one, "bowl", meal.ID, false)
	require.NoError(t, err)
	_, err = batches.CorrectBatchYield(ctx, "source", "corrected-yield", "bean-batch", five, "bowl")
	require.NoError(t, err)

	receipts := stock.(inventory.ReceiptRepository)
	pending, err := receipts.StageReceiptProposal(ctx, "source", inventory.ReceiptProposal{SourceID: "market", TransactionID: "receipt-19",
		LineKey: "line-1", ItemID: "apples", Description: "Local apples", Amount: three, Unit: "item"})
	require.NoError(t, err)
	applied, err := receipts.StageReceiptProposal(ctx, "source", inventory.ReceiptProposal{SourceID: "market", TransactionID: "receipt-19",
		LineKey: "line-2", ItemID: "lentils", Amount: five, Unit: "kg"})
	require.NoError(t, err)
	applied, err = receipts.ApplyReceiptProposal(ctx, "source", applied.ID)
	require.NoError(t, err)
	source, err := readStockSnapshot(ctx, db, "source")
	require.NoError(t, err)
	shoppingState, err := shoppingRepo.(shopping.PortableRepository).PersistedState(ctx, "source")
	require.NoError(t, err)

	content, err := Workspace(WorkspaceSnapshot{ID: "source", Recipes: []recipe.Recipe{meal}, Shopping: shoppingState, Stock: source})
	require.NoError(t, err)
	input, err := ImportWorkspace(content)
	require.NoError(t, err)
	for _, kind := range stockRecordKinds {
		require.Contains(t, input.Manifest.RecordKinds, kind)
	}
	require.NotContains(t, input.Manifest.Omissions, "inventory")
	restorer := NewSQLiteRestorer(db, clock)
	result, err := restorer.ApplyWorkspace(ctx, "w1", 3, "import-stock", input)
	require.NoError(t, err)

	stored, err := readStockSnapshot(ctx, db, "w1")
	require.NoError(t, err)
	require.Len(t, stored.Batches, 1)
	pin := stored.Batches[0]
	require.NotEqual(t, meal.ID, pin.RecipeID)
	require.Equal(t, meal.Revision, pin.RecipeRevision)
	require.Equal(t, "bean-batch", pin.ID)
	require.Equal(t, "5", pin.Yield.String())
	require.Equal(t, "4", pin.Available.String())
	require.NotNil(t, pin.Preparation)
	require.Equal(t, "make-beans", pin.Preparation.EventID)
	require.Equal(t, "3", pin.Preparation.InitialYield.String())
	require.Equal(t, []string{"make-beans:beans"}, pin.Preparation.RawEventIDs)
	replayed, err := batches.PrepareBatch(ctx, "w1", "make-beans", pin.ID, pin.RecipeID, pin.RecipeRevision, three, "bowl", raw)
	require.NoError(t, err)
	require.Equal(t, "4", replayed.Available.String())
	_, err = batches.PrepareBatch(ctx, "w1", "make-beans", pin.ID, pin.RecipeID, pin.RecipeRevision, five, "bowl", raw)
	require.ErrorContains(t, err, "different batch details")
	require.Contains(t, stored.Events, evidence)
	want := *source
	want.Batches = append([]inventory.Batch(nil), source.Batches...)
	want.Batches[0].RecipeID = pin.RecipeID
	want.Events = append([]inventory.Event(nil), source.Events...)
	for i := range want.Events {
		if want.Events[i].RecipeID == meal.ID {
			want.Events[i].RecipeID = pin.RecipeID
		}
	}
	require.Equal(t, want, *stored)
	require.Contains(t, stored.Receipts, pending)
	require.Contains(t, stored.Receipts, applied)

	dstRecipes, err := recipes.List(ctx, "w1")
	require.NoError(t, err)
	copiedShopping, err := shoppingRepo.(shopping.PortableRepository).PersistedState(ctx, "w1")
	require.NoError(t, err)
	copyBytes, err := Workspace(WorkspaceSnapshot{ID: "w1", Recipes: dstRecipes, Shopping: copiedShopping, Stock: stored})
	require.NoError(t, err)
	copied, err := ImportWorkspace(copyBytes)
	require.NoError(t, err)
	copyStock, err := stockRecords(copied)
	require.NoError(t, err)
	require.Equal(t, *stored, *copyStock)

	latest, err := shoppingRepo.LatestPurchaseReview(ctx, "w1")
	require.NoError(t, err)
	require.True(t, latest.RecoveryAvailable)
	require.NoError(t, shoppingRepo.RecoverPurchase(ctx, "w1", latest.ID, "", nil, ""))
	require.NoError(t, shoppingRepo.RecoverPurchase(ctx, "w1", latest.ID, "", nil, ""))
	dstEvents, err := stock.List(ctx, "w1")
	require.NoError(t, err)
	require.Len(t, dstEvents, len(source.Events)+1)
	reversals := 0
	for _, event := range dstEvents {
		if event.Kind == inventory.PurchaseReversal {
			reversals++
			require.NotEmpty(t, event.LotID)
			require.Equal(t, "250", event.Amount.String())
		}
	}
	require.Equal(t, 1, reversals)
	reapplied, err := receipts.ApplyReceiptProposal(ctx, "w1", applied.ID)
	require.NoError(t, err)
	require.Equal(t, applied, reapplied)
	stable, err := readStockSnapshot(ctx, db, "source")
	require.NoError(t, err)
	require.Equal(t, *source, *stable)

	_, err = restorer.RecoverRestoreCheckpoint(ctx, "w1", result.CheckpointID, result.WorkspaceRevision, "return-stock")
	require.NoError(t, err)
	recovered, err := readStockSnapshot(ctx, db, "w1")
	require.NoError(t, err)
	require.Equal(t, *original, *recovered)
}

func TestWorkspaceStockManifestDistinguishesLegacyFromEmpty(t *testing.T) {
	ctx := context.Background()
	db := restoreDB(t)
	clock := schedule.System()
	repo := inventory.NewSQLiteRepository(db)
	require.NoError(t, repo.Append(ctx, "w1", inventory.Event{ID: "local-quantity", Kind: inventory.Assertion, ItemID: "oats",
		Amount: decimalx.KnownInt(400), Unit: "g"}))
	restorer := NewSQLiteRestorer(db, clock)
	apply := func(expected int64, key string, from *StockSnapshot) RestoreResult {
		t.Helper()
		data, err := Workspace(WorkspaceSnapshot{ID: "source", Stock: from})
		require.NoError(t, err)
		envelope, err := ImportWorkspace(data)
		require.NoError(t, err)
		out, err := restorer.ApplyWorkspace(ctx, "w1", expected, key, envelope)
		require.NoError(t, err)
		return out
	}
	legacy := apply(3, "legacy", nil)
	kept, err := repo.List(ctx, "w1")
	require.NoError(t, err)
	require.Len(t, kept, 1)
	empty := apply(legacy.WorkspaceRevision, "clear", &StockSnapshot{})
	cleared, err := repo.List(ctx, "w1")
	require.NoError(t, err)
	require.Empty(t, cleared)
	_, err = restorer.RecoverRestoreCheckpoint(ctx, "w1", empty.CheckpointID, empty.WorkspaceRevision, "recover")
	require.NoError(t, err)
	recovered, err := repo.List(ctx, "w1")
	require.NoError(t, err)
	require.Equal(t, kept, recovered)
}

func TestWorkspaceStockRejectsMismatchedBatchWithoutMutatingDestination(t *testing.T) {
	ctx := context.Background()
	db := restoreDB(t)
	repo := inventory.NewSQLiteRepository(db)
	one := decimalx.KnownInt(1)
	require.NoError(t, repo.Append(ctx, "w1", inventory.Event{ID: "local-stock", Kind: inventory.Purchase, ItemID: "oats", Amount: one, Unit: "kg"}))
	batch := inventory.Batch{ID: "batch", RecipeID: "missing-recipe", RecipeRevision: 1, Yield: one, Available: one, Unit: "serving"}
	content, err := Workspace(WorkspaceSnapshot{ID: "source", Stock: &StockSnapshot{Batches: []inventory.Batch{batch}}})
	require.NoError(t, err)
	envelope, err := ImportWorkspace(content)
	if err == nil {
		_, err = NewSQLiteRestorer(db, schedule.System()).ApplyWorkspace(ctx, "w1", 3, "bad-batch", envelope)
	}
	require.ErrorContains(t, err, "missing-recipe")
	unmodified, err := repo.List(ctx, "w1")
	require.NoError(t, err)
	require.Len(t, unmodified, 1)
	require.Equal(t, "local-stock", unmodified[0].ID)
	var revision int64
	require.NoError(t, db.QueryRowContext(ctx, `SELECT revision FROM workspaces WHERE id='w1'`).Scan(&revision))
	require.Equal(t, int64(3), revision)
}

func TestStockRecordValidationRejectsDanglingEventAndCrossWorkspaceIdentity(t *testing.T) {
	envelope := Export{Records: []Record{{Kind: "workspace", ID: "w1"}}}
	snapshot := StockSnapshot{Events: []inventory.Event{{ID: "portion", Kind: inventory.BatchPortion, BatchID: "missing-batch",
		Amount: decimalx.KnownInt(1), Unit: "bowl", CreatedAt: time.Now().UTC()}}}
	require.NoError(t, appendStockRecords(&envelope, "w1", &snapshot))
	require.ErrorContains(t, validateStockRecords(envelope), "missing or mismatched batch")
	envelope.Records[0].ID = "w2"
	require.ErrorContains(t, validateStockRecords(envelope), "different workspace")
}

func TestWorkspaceRoundTripPreservesPurchasedPreparationCost(t *testing.T) {
	ctx := context.Background()
	db := restoreDB(t)
	clock := schedule.System()
	_, err := db.ExecContext(ctx, `INSERT INTO workspaces(id,name,owner_subject,revision,created_at,updated_at)
		VALUES('source','Source','actor',1,'now','now')`)
	require.NoError(t, err)
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	meal, err := recipes.Create(ctx, recipe.CreateInput{ID: "rice-bowls", WorkspaceID: "source", Name: "Rice bowls"})
	require.NoError(t, err)
	purchases := shopping.NewSQLiteRepository(db, clock)
	require.NoError(t, purchases.ConfirmPurchases(ctx, "source", "paid-trip", []shopping.PurchaseLine{
		{Key: "ingredient:rice", ItemID: "rice", Amount: decimalx.KnownInt(2), Unit: "kg", Price: "USD 9.60"},
	}))
	stock := inventory.NewSQLiteRepositoryWithPrices(db, shopping.AcquisitionPrices)
	reviews := stock.(inventory.PreparationReviewRepository)
	input := inventory.PreparationInput{
		EventID: "prep", BatchID: "batch", RecipeID: meal.ID, RecipeRevision: meal.Revision,
		Yield: decimalx.KnownInt(3), Unit: "servings",
		Requirements: []inventory.Event{{ItemID: "rice", Amount: decimalx.KnownInt(500), Unit: "g"}},
	}
	preview, err := reviews.PreviewBatchPreparation(ctx, "source", input)
	require.NoError(t, err)
	summary, err := preview.Cost.Summary(input.Yield, input.Yield)
	require.NoError(t, err)
	require.Equal(t, inventory.CostSummary{KnownAmount: "2.4 USD", Priced: 1, Total: 1}, summary)
	prepared, err := reviews.ConfirmBatchPreparation(ctx, "source", input, preview.ReviewToken)
	require.NoError(t, err)
	summary, err = prepared.Cost.Summary(decimalx.KnownInt(1), prepared.Yield)
	require.NoError(t, err)
	require.Equal(t, "0.8 USD", summary.KnownAmount)

	// A later price and batch yield correction cannot reprice the batch.
	require.NoError(t, purchases.ConfirmPurchases(ctx, "source", "higher-cost", []shopping.PurchaseLine{
		{Key: "ingredient:rice", ItemID: "rice", Amount: decimalx.KnownInt(2), Unit: "kg", Price: "15 USD"},
	}))
	batches := stock.(inventory.BatchRepository)
	corrected, err := batches.CorrectBatchYield(ctx, "source", "correct", "batch", decimalx.KnownInt(4), "servings")
	require.NoError(t, err)
	summary, err = corrected.Cost.Summary(decimalx.KnownInt(1), corrected.Yield)
	require.NoError(t, err)
	require.Equal(t, "0.6 USD", summary.KnownAmount)

	source, err := readStockSnapshot(ctx, db, "source")
	require.NoError(t, err)
	purchaseState, err := purchases.(shopping.PortableRepository).PersistedState(ctx, "source")
	require.NoError(t, err)
	content, err := Workspace(WorkspaceSnapshot{ID: "source", Recipes: []recipe.Recipe{meal}, Shopping: purchaseState, Stock: source})
	require.NoError(t, err)
	envelope, err := ImportWorkspace(content)
	require.NoError(t, err)
	for _, record := range envelope.Records {
		if record.Kind != stockBatchKind {
			continue
		}
		require.EqualValues(t, 2, record.Revision)
		record.Revision = 1
		require.ErrorContains(t, validateStockRecord(record), "cost must match its record version")
	}
	_, err = NewSQLiteRestorer(db, clock).ApplyWorkspace(ctx, "w1", 3, "import-priced-stock", envelope)
	require.NoError(t, err)
	copied, err := readStockSnapshot(ctx, db, "w1")
	require.NoError(t, err)
	require.Len(t, copied.Batches, 1)
	cost := copied.Batches[0].Cost
	require.Equal(t, source.Batches[0].Cost, cost)
	summary, err = cost.Summary(copied.Batches[0].Yield, copied.Batches[0].Yield)
	require.NoError(t, err)
	require.Equal(t, "2.4 USD", summary.KnownAmount)
	summary, err = cost.Summary(decimalx.KnownInt(1), copied.Batches[0].Yield)
	require.NoError(t, err)
	require.Equal(t, "0.6 USD", summary.KnownAmount)
	copied.Batches[0].Cost.Raw[0].Lots[0].Used = decimalx.KnownInt(1)
	require.ErrorContains(t, validateStockLinks(*copied), "invalid cost coverage")
}
