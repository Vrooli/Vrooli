package planning

import (
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
)

func TestShoppingPurchaseCorrectionPreviewRechecksDependentStock(t *testing.T) {
	f := newPickupFixture(t)
	pickup := f.stage("first-pack", "", "400", "g")
	require.NoError(t, f.confirm("trip", tofuActual(pickup.Id, pickup.Amount, pickup.Unit)))

	prepare := func(id string, amount int64) {
		t.Helper()
		require.NoError(t, f.stock.Append(f.ctx, f.workspaceID, inventory.Event{
			ID: id, Kind: inventory.Preparation, ItemID: "tofu", Amount: decimalx.KnownInt(amount), Unit: "g",
		}))
	}
	prepare("preparation", 350)
	_, err := f.client.PreviewShoppingPurchaseCorrection(f.ctx, connect.NewRequest(&v1.PreviewShoppingPurchaseCorrectionRequest{
		WorkspaceId: f.workspaceID, ReviewId: "trip", Lines: []*v1.ShoppingPurchaseActual{tofuActual("", "1", "package")},
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	require.Equal(t, "150", f.stockTotal())

	preview := func(amount string) *v1.PreviewShoppingPurchaseCorrectionResponse {
		t.Helper()
		response, err := f.client.PreviewShoppingPurchaseCorrection(f.ctx, connect.NewRequest(&v1.PreviewShoppingPurchaseCorrectionRequest{
			WorkspaceId: f.workspaceID, ReviewId: "trip", Lines: []*v1.ShoppingPurchaseActual{tofuActual("", amount, "g")},
		}))
		require.NoError(t, err)
		require.NotEmpty(t, response.Msg.GetRevision())
		require.Len(t, response.Msg.GetStockImpacts(), 1)
		return response.Msg
	}
	apply := func(amount, revision string) error {
		t.Helper()
		_, err := f.client.RecoverShoppingPurchase(f.ctx, connect.NewRequest(&v1.RecoverShoppingPurchaseRequest{
			WorkspaceId: f.workspaceID, ReviewId: "trip", ReplacementReviewId: "corrected",
			Lines: []*v1.ShoppingPurchaseActual{tofuActual("", amount, "g")}, ExpectedPreviewRevision: revision,
		}))
		return err
	}

	blocked := preview("200")
	require.Equal(t, "50", blocked.StockImpacts[0].Shortfall)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(apply("200", blocked.Revision)))
	safe := preview("350")
	require.Equal(t, "Firm tofu", safe.StockImpacts[0].Label)
	require.Equal(t, "150", safe.StockImpacts[0].StockBefore)
	require.Equal(t, "350", safe.StockImpacts[0].RecordedUse)
	require.Equal(t, "100", safe.StockImpacts[0].StockAfter)
	require.Equal(t, "150", f.stockTotal())
	require.Empty(t, f.preview("trip").GetPurchaseLookup().GetReceipt().GetRecoveredAt())
	require.Nil(t, f.preview("corrected").GetPurchaseLookup().GetReceipt())

	prepare("another-preparation", 10)
	err = apply("350", safe.Revision)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.ErrorContains(t, err, "Preview the correction again")
	require.Equal(t, "140", f.stockTotal())
	require.Nil(t, f.preview("corrected").GetPurchaseLookup().GetReceipt())

	fresh := preview("350")
	require.NotEqual(t, safe.Revision, fresh.Revision)
	require.Equal(t, "90", fresh.StockImpacts[0].StockAfter)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(apply("360", fresh.Revision)), "the revision also binds the planned receipt")
	require.NoError(t, apply("350", fresh.Revision))
	require.NoError(t, apply("350", fresh.Revision), "a lost response replays the same transaction")
	require.Equal(t, "90", f.stockTotal())

	original := f.preview("trip").GetPurchaseLookup().GetReceipt()
	require.Equal(t, "400", original.GetLines()[0].GetAmount())
	require.Equal(t, "corrected", original.GetReplacementReviewId())
	corrected := f.preview("corrected").GetPurchaseLookup().GetReceipt()
	require.Equal(t, "350", corrected.GetLines()[0].GetAmount())
}

func TestShoppingPurchaseOnlyCorrectionPreviewKeepsReceiptOnlyMode(t *testing.T) {
	f := newPickupFixture(t)
	_, err := f.client.AddManualShoppingItem(f.ctx, connect.NewRequest(&v1.AddManualShoppingItemRequest{
		WorkspaceId: f.workspaceID, LineKey: "manual:soap", Label: "Dish soap", Amount: "1", Unit: "bottle", Aisle: "household",
	}))
	require.NoError(t, err)
	pickup := f.stage("package", "", "1", "package")
	line := tofuActual(pickup.Id, pickup.Amount, pickup.Unit)
	line.PurchaseOnly = true
	soap := &v1.ShoppingPurchaseActual{LineKey: "manual:soap", ItemId: "manual:soap", Amount: "1", Unit: "bottle"}
	_, err = f.client.ConfirmShoppingPurchases(f.ctx, connect.NewRequest(&v1.ConfirmShoppingPurchasesRequest{
		WorkspaceId: f.workspaceID, ReviewId: "trip", Lines: []*v1.ShoppingPurchaseActual{line, soap},
	}))
	require.NoError(t, err)

	line = tofuActual("", "2", "package")
	preview := &v1.PreviewShoppingPurchaseCorrectionRequest{
		WorkspaceId: f.workspaceID, ReviewId: "trip", Lines: []*v1.ShoppingPurchaseActual{line, soap},
	}
	_, err = f.client.PreviewShoppingPurchaseCorrection(f.ctx, connect.NewRequest(preview))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	line.PurchaseOnly = true
	soap.Amount = "2"
	response, err := f.client.PreviewShoppingPurchaseCorrection(f.ctx, connect.NewRequest(preview))
	require.NoError(t, err)
	require.Empty(t, response.Msg.GetStockImpacts())
	_, err = f.client.RecoverShoppingPurchase(f.ctx, connect.NewRequest(&v1.RecoverShoppingPurchaseRequest{
		WorkspaceId: f.workspaceID, ReviewId: "trip", ReplacementReviewId: "corrected",
		Lines: preview.Lines, ExpectedPreviewRevision: response.Msg.Revision,
	}))
	require.NoError(t, err)
	require.Equal(t, "100", f.stockTotal())
	receipt := f.preview("corrected").GetPurchaseLookup().GetReceipt()
	require.True(t, receipt.GetLines()[0].GetPurchaseOnly())
	require.Equal(t, "2", receipt.GetLines()[0].GetAmount())
	require.Equal(t, "2", receipt.GetLines()[1].GetAmount())
}
