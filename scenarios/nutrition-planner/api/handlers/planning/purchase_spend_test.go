package planning

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/shopping"
)

func TestShoppingSpendUsesScopedActiveReceiptsAfterDemandClears(t *testing.T) {
	f := newPickupFixture(t)
	const date = "2026-10-05"
	moment := time.Date(2026, 10, 6, 3, 59, 0, 0, time.UTC)
	clock := schedule.NewFake(moment)
	repo := shopping.NewSQLiteRepository(f.db, clock)
	record := func(workspace, review, price string) shopping.PurchaseLine {
		t.Helper()
		line := shopping.PurchaseLine{Key: tofuShoppingKey, ItemID: "tofu", Amount: decimalx.KnownInt(100), Unit: "g", Price: price}
		require.NoError(t, repo.ConfirmPurchases(f.ctx, workspace, review, []shopping.PurchaseLine{line}))
		return line
	}
	record(f.workspaceID, "first", "4.20 USD")
	replacement := record(f.workspaceID, "second", "USD 0.10")
	record(f.workspaceID, "legacy-price", "2.00")
	record("other-workspace", "other-workspace", "100.00 USD")
	clock.Advance(time.Minute)
	record(f.workspaceID, "outside-local-day", "10.00 USD")

	read := func(zone, lookup string) *v1.GetShoppingPreviewResponse {
		t.Helper()
		res, err := f.client.GetShoppingPreview(f.ctx, connect.NewRequest(&v1.GetShoppingPreviewRequest{
			WorkspaceId: f.workspaceID, ExpectedRevision: f.revision, FromDate: date, ToDate: date, TimeZone: zone, PurchaseReviewId: lookup,
		}))
		require.NoError(t, err)
		return res.Msg
	}
	initial := read("America/New_York", "")
	require.Equal(t, "4.3 USD", initial.GetActualSpend().GetKnownAmount())
	require.EqualValues(t, 2, initial.GetActualSpend().GetPricedLines())
	require.EqualValues(t, 3, initial.GetActualSpend().GetTotalLines())
	require.Equal(t, "unknown", initial.GetLines()[0].GetActualSpend(), "one receipt for this ingredient has no currency")
	require.Nil(t, read("", "").GetActualSpend(), "older callers use UTC instead of the host time zone")

	require.NoError(t, repo.RecoverPurchase(f.ctx, f.workspaceID, "legacy-price", "", nil, ""))
	require.Equal(t, "4.3 USD", read("America/New_York", "").GetLines()[0].GetActualSpend())
	replacement.Price = "3.00 EUR"
	require.NoError(t, repo.RecoverPurchase(f.ctx, f.workspaceID, "second", "replacement", []shopping.PurchaseLine{replacement}, ""))
	ambiguous := read("America/New_York", "second")
	require.Empty(t, ambiguous.GetActualSpend().GetKnownAmount())
	require.EqualValues(t, 2, ambiguous.GetActualSpend().GetTotalLines())
	require.EqualValues(t, 2, ambiguous.GetActualSpend().GetPricedLines())
	require.Equal(t, "unknown", ambiguous.GetLines()[0].GetActualSpend())
	require.Equal(t, "USD 0.10", ambiguous.GetPurchaseLookup().GetReceipt().GetLines()[0].GetPrice())
	require.Equal(t, "replacement", ambiguous.GetPurchaseLookup().GetReceipt().GetReplacementReviewId())

	require.NoError(t, repo.RecoverPurchase(f.ctx, f.workspaceID, "replacement", "", nil, ""))
	f.applyPlan("")
	final := read("America/New_York", "")
	require.Empty(t, final.GetLines())
	require.Equal(t, "4.2 USD", final.GetActualSpend().GetKnownAmount())
	require.EqualValues(t, 1, final.GetActualSpend().GetTotalLines())
}
