package shopping

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
)

func TestPurchaseRecoveryPreservesConsumedStockLaterTripAndChecks(t *testing.T) {
	ctx := context.Background()
	repo, db := recoveryFixture(t)
	stock := inventory.NewSQLiteRepository(db)
	rice := actual("rice", 100, "g")
	beans := actual("beans", 2, "can")
	require.NoError(t, repo.SetChecked(ctx, "w", rice.Key, true))
	require.NoError(t, repo.SetHaveThis(ctx, "w", beans.Key, true))
	require.NoError(t, repo.ConfirmPurchases(ctx, "w", "earlier", []PurchaseLine{rice}))
	require.NoError(t, repo.ConfirmPurchases(ctx, "w", "later", []PurchaseLine{beans}))
	require.NoError(t, stock.Append(ctx, "w", inventory.Event{
		ID: "prep-rice", Kind: inventory.Preparation, ItemID: "rice", Amount: decimalx.KnownInt(80), Unit: "g",
	}))

	require.ErrorIs(t, repo.RecoverPurchase(ctx, "w", "earlier", "", nil, ""), ErrPurchaseStockShortfall)
	events, err := stock.List(ctx, "w")
	require.NoError(t, err)
	require.Len(t, events, 3)

	corrected := actual("rice", 90, "g")
	corrected.Price = "2.50"
	for range 2 {
		require.NoError(t, repo.RecoverPurchase(ctx, "w", "earlier", "corrected-earlier", []PurchaseLine{corrected}, ""))
	}
	require.NoError(t, repo.ConfirmPurchases(ctx, "w", "earlier", []PurchaseLine{rice}), "a delayed confirmation response cannot recreate stock")
	require.ErrorIs(t, repo.RecoverPurchase(ctx, "w", "earlier", "", nil, ""), ErrPurchaseConflict)
	require.ErrorIs(t, repo.RecoverPurchase(ctx, "w", "earlier", "corrected-earlier", []PurchaseLine{rice}, ""), ErrPurchaseConflict)
	review, err := repo.LatestPurchaseReview(ctx, "w")
	require.NoError(t, err)
	require.Equal(t, "later", review.ID, "correcting an earlier trip cannot replace the newest trip")
	require.True(t, review.RecoveryAvailable)
	require.Equal(t, beans.Key, review.Lines[0].Key)
	prior, err := repo.PurchaseReview(ctx, "w", "earlier")
	require.NoError(t, err)
	require.NotEmpty(t, prior.RecoveredAt)
	require.Equal(t, "corrected-earlier", prior.ReplacementReviewID)
	require.False(t, prior.RecoveryAvailable)
	require.Equal(t, "100", prior.Lines[0].Amount.String())

	events, err = stock.List(ctx, "w")
	require.NoError(t, err)
	require.Len(t, events, 5)
	state := inventory.NewState()
	var reversals int
	for _, event := range events {
		state, err = inventory.Apply(state, event)
		require.NoError(t, err)
		if event.Kind == inventory.PurchaseReversal {
			reversals++
			require.Equal(t, purchaseEventID("earlier", rice.Key), event.LotID)
		}
	}
	require.Equal(t, 1, reversals)
	require.Equal(t, "10", state.OnHand["rice"].String())
	require.Equal(t, "2", state.OnHand["beans"].String())

	for range 2 {
		require.NoError(t, repo.RecoverPurchase(ctx, "w", "later", "", nil, ""))
	}
	review, err = repo.LatestPurchaseReview(ctx, "w")
	require.NoError(t, err)
	require.Equal(t, "corrected-earlier", review.ID)
	require.Equal(t, "2.50", review.Lines[0].Price)
	persisted, err := repo.(PortableRepository).PersistedState(ctx, "w")
	require.NoError(t, err)
	require.True(t, persisted.Checks[rice.Key])
	require.True(t, persisted.HaveThis[beans.Key])
	require.Len(t, persisted.Reviews, 3)
	require.Equal(t, "corrected-earlier", persisted.Reviews[1].ReplacementReviewID)
	require.NotEmpty(t, persisted.Reviews[1].RecoveredAt)
	require.NotEmpty(t, persisted.Reviews[2].RecoveredAt)
}

func TestPurchaseRecoveryRollsBackAndCanCorrectUnits(t *testing.T) {
	ctx := context.Background()
	repo, db := recoveryFixture(t)
	stock := inventory.NewSQLiteRepository(db)
	original := actual("rice", 1, "kg")
	replacement := actual("rice", 900, "g")
	require.NoError(t, repo.ConfirmPurchases(ctx, "w", "trip", []PurchaseLine{original}))

	_, err := db.Exec(`CREATE TRIGGER fail_recovery BEFORE INSERT ON shopping_purchase_recoveries BEGIN SELECT RAISE(ABORT,'injected failure'); END;`)
	require.NoError(t, err)
	require.ErrorContains(t, repo.RecoverPurchase(ctx, "w", "trip", "corrected", []PurchaseLine{replacement}, ""), "injected failure")
	events, err := stock.List(ctx, "w")
	require.NoError(t, err)
	require.Len(t, events, 1)
	persisted, err := repo.(PortableRepository).PersistedState(ctx, "w")
	require.NoError(t, err)
	require.Len(t, persisted.Reviews, 1)
	require.Empty(t, persisted.Reviews[0].RecoveredAt)
	_, err = db.Exec(`DROP TRIGGER fail_recovery`)
	require.NoError(t, err)

	require.NoError(t, repo.RecoverPurchase(ctx, "w", "trip", "corrected", []PurchaseLine{replacement}, ""))
	lines, err := Enrich(ctx, "w", []Line{{ItemID: "rice", Amount: decimalx.KnownInt(1000), Unit: "g"}}, nil, stock, testCosts{}, time.Now())
	require.NoError(t, err)
	require.Equal(t, "900 g", lines[0].Stock)
	require.Equal(t, "100 g", lines[0].Missing)
}

func TestImportedReceiptWithoutStockCanBeReadWithoutChangingInventory(t *testing.T) {
	ctx := context.Background()
	repo, db := recoveryFixture(t)
	require.NoError(t, repo.ConfirmPurchases(ctx, "source", "trip", []PurchaseLine{actual("rice", 1, "kg")}))
	_, err := db.Exec(`
		INSERT INTO shopping_purchase_reviews SELECT 'restored',review_id,payload_hash,created_at FROM shopping_purchase_reviews WHERE workspace_id='source';
		INSERT INTO shopping_purchase_review_lines SELECT 'restored',review_id,line_key,item_id,amount,unit,price,omitted FROM shopping_purchase_review_lines WHERE workspace_id='source';
	`)
	require.NoError(t, err)
	review, err := repo.LatestPurchaseReview(ctx, "restored")
	require.NoError(t, err)
	require.False(t, review.RecoveryAvailable)
	require.ErrorIs(t, repo.RecoverPurchase(ctx, "restored", "trip", "", nil, ""), ErrMissingPurchaseStock)
	require.ErrorIs(t, repo.RecoverPurchase(ctx, "restored", "other", "", nil, ""), ErrPurchaseNotFound)
}

// [REQ:GROC-005] Purchase history retains a stock snapshot across pages.
func TestPurchaseHistoryPaginatesReceiptsWithMatchingStockSnapshot(t *testing.T) {
	ctx := context.Background()
	repo, _ := recoveryFixture(t)
	for i := range purchaseReviewHistoryPageSize + 3 {
		reviewID := fmt.Sprintf("trip-%02d", i)
		line := actual("rice", int64(i+1), "g")
		require.NoError(t, repo.ConfirmPurchases(ctx, "w", reviewID, []PurchaseLine{line}))
	}

	first, err := repo.PurchaseHistory(ctx, "w", "")
	require.NoError(t, err)
	require.Len(t, first.Reviews, purchaseReviewHistoryPageSize)
	require.NotEmpty(t, first.NextBeforeReviewID)
	require.Equal(t, first.Reviews[len(first.Reviews)-1].ID, first.NextBeforeReviewID)
	require.Len(t, first.Stock, purchaseReviewHistoryPageSize+3)

	second, err := repo.PurchaseHistory(ctx, "w", first.NextBeforeReviewID)
	require.NoError(t, err)
	require.Len(t, second.Reviews, 3)
	require.Empty(t, second.NextBeforeReviewID)
	require.Len(t, second.Stock, purchaseReviewHistoryPageSize+3)

	seen := make(map[string]bool, purchaseReviewHistoryPageSize+3)
	for _, review := range append(first.Reviews, second.Reviews...) {
		require.False(t, seen[review.ID], "purchase history pages must not repeat receipts")
		seen[review.ID] = true
		require.Len(t, review.Lines, 1)
		require.Equal(t, "rice", review.Lines[0].ItemID)
	}
	require.Len(t, seen, purchaseReviewHistoryPageSize+3)
}

func recoveryFixture(t *testing.T) (Repository, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	_, err = db.Exec(Schema() + "\n" + inventory.Schema())
	require.NoError(t, err)
	return NewSQLiteRepository(db, schedule.System()), db
}

func actual(itemID string, amount int64, unit string) PurchaseLine {
	return PurchaseLine{Key: "ingredient:" + itemID, ItemID: itemID, Unit: unit, Amount: decimalx.KnownInt(amount)}
}
