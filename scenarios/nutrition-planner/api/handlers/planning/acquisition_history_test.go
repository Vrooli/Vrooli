package planning

import (
	"fmt"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
)

func TestShoppingAcquisitionHistoryKeepsDistinctReceiptsAndStockEvidence(t *testing.T) {
	f := newPickupFixture(t)
	read := func() []*v1.ShoppingAcquisition {
		t.Helper()
		response, err := f.client.ListShoppingAcquisitions(f.ctx, connect.NewRequest(&v1.ListShoppingAcquisitionsRequest{WorkspaceId: f.workspaceID}))
		require.NoError(t, err)
		return response.Msg.Acquisitions
	}
	first := f.stage("pack-one", "", "400", "g")
	require.Empty(t, read(), "an unconfirmed pickup has no receipt")
	firstLine := tofuActual(first.Id, first.Amount, first.Unit)
	require.NoError(t, f.confirm("receipt-one", firstLine))
	require.NoError(t, f.confirm("receipt-one", firstLine))
	history := read()
	require.Len(t, history, 1)
	firstStock := history[0].Stock[0]
	require.Equal(t, []string{"100", "500", "500", "800", "300"}, []string{firstStock.BeforeAmount, firstStock.AfterAmount, firstStock.CurrentAmount, firstStock.PlannedAmount, firstStock.OutstandingAmount})
	second := f.stage("pack-two", "", "400", "g")
	require.NoError(t, f.confirm("receipt-two", tofuActual(second.Id, second.Amount, second.Unit)))
	history = read()
	require.Len(t, history, 2)
	require.Equal(t, "receipt-two", history[0].Receipt.ReviewId)
	require.Equal(t, "receipt-one", history[1].Receipt.ReviewId)
	require.Equal(t, "Firm tofu", history[0].Receipt.Lines[0].Label)
	secondStock := history[0].Stock[0]
	require.Equal(t, []string{"500", "900", "900", "800", "100"}, []string{secondStock.BeforeAmount, secondStock.AfterAmount, secondStock.CurrentAmount, secondStock.PlannedAmount, secondStock.AvailableAfterPrep})
	require.NotEqual(t, history[1].Stock[0].StockEventId, secondStock.StockEventId)
	require.Equal(t, "receipt-one", f.preview("receipt-one").GetPurchaseLookup().GetReceipt().GetReviewId())

	_, err := f.client.RecoverShoppingPurchase(f.ctx, connect.NewRequest(&v1.RecoverShoppingPurchaseRequest{WorkspaceId: f.workspaceID, ReviewId: "receipt-one"}))
	require.NoError(t, err)
	history = read()
	require.Len(t, history, 2)
	require.NotEmpty(t, history[1].Receipt.RecoveredAt)
	require.Empty(t, history[0].Receipt.RecoveredAt)
	require.Equal(t, "500", history[0].Stock[0].CurrentAmount)
	require.Equal(t, "900", history[0].Stock[0].AfterAmount, "the later balance at confirmation remains historical evidence")

	_, err = f.db.Exec(`DELETE FROM inventory_events WHERE workspace_id=? AND event_id=?`, f.workspaceID, secondStock.StockEventId)
	require.NoError(t, err)
	history = read()
	require.Equal(t, "receipt-two", history[0].Receipt.ReviewId)
	require.Empty(t, history[0].Stock[0].StockEventId, "legacy receipt without the original stock link stays reviewable")
	require.Empty(t, history[0].Stock[0].AfterAmount)
}

func TestShoppingAcquisitionHistoryContinuesOlderReceipts(t *testing.T) {
	f := newPickupFixture(t)
	require.NoError(t, f.confirm("receipt-01", tofuActual("", "0.4", "kg")))
	for i := 2; i <= 13; i++ {
		require.NoError(t, f.confirm(fmt.Sprintf("receipt-%02d", i), tofuActual("", "400", "g")))
	}
	read := func(cursor string) *v1.ListShoppingAcquisitionsResponse {
		t.Helper()
		response, err := f.client.ListShoppingAcquisitions(f.ctx, connect.NewRequest(&v1.ListShoppingAcquisitionsRequest{WorkspaceId: f.workspaceID, BeforeReviewId: cursor}))
		require.NoError(t, err)
		return response.Msg
	}
	first := read("")
	require.Len(t, first.Acquisitions, 12)
	require.Equal(t, "receipt-13", first.Acquisitions[0].Receipt.ReviewId)
	require.Equal(t, "receipt-02", first.NextBeforeReviewId)
	older := read(first.NextBeforeReviewId)
	require.Len(t, older.Acquisitions, 1)
	require.Equal(t, "receipt-01", older.Acquisitions[0].Receipt.ReviewId)
	stock := older.Acquisitions[0].Stock[0]
	require.Equal(t, []string{"0.1", "0.5", "5.3", "0.8"}, []string{stock.BeforeAmount, stock.AfterAmount, stock.CurrentAmount, stock.PlannedAmount})
	require.Empty(t, older.NextBeforeReviewId)
}

func TestShoppingAcquisitionHistoryKeepsHistoricalTotalsAfterPreparation(t *testing.T) {
	f := newPickupFixture(t)
	require.NoError(t, f.confirm("receipt-one", tofuActual("", "400", "g")))
	require.NoError(t, f.confirm("receipt-two", tofuActual("", "400", "g")))
	const batchID = "cook-session:planned.2026-10-05.64696e6e6572.fixture"
	_, err := f.stock.(inventory.BatchRepository).PrepareBatch(f.ctx, f.workspaceID, "cook-yield:fixture", batchID, f.recipe.ID, f.recipe.Revision,
		decimalx.KnownInt(3), "serving", []inventory.Event{{ID: batchID + ":raw:0", Kind: inventory.Preparation, ItemID: "tofu", Amount: decimalx.KnownInt(800), Unit: "g"}})
	require.NoError(t, err)
	response, err := f.client.ListShoppingAcquisitions(f.ctx, connect.NewRequest(&v1.ListShoppingAcquisitionsRequest{WorkspaceId: f.workspaceID}))
	require.NoError(t, err)
	require.Len(t, response.Msg.Acquisitions, 2)
	latest := response.Msg.Acquisitions[0].Stock[0]
	require.Equal(t, "900", latest.AfterAmount)
	require.Equal(t, "100", latest.CurrentAmount)
	require.Empty(t, latest.PlannedAmount, "a confirmed preparation no longer adds raw demand")
}
