package inventory

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"nutrition-planner/internal/decimalx"
)

func TestPreparationStockUsesCurrentLotEvidence(t *testing.T) {
	first := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	events := []Event{
		{ID: "tofu-first", LotID: "tofu-lot", ItemID: "tofu", Kind: Assertion, Amount: decimalx.Unknown, AmountMode: AmountQualitative, CreatedAt: first},
		{ID: "tofu-recount", LotID: "tofu-lot", ItemID: "tofu", Kind: Assertion, Amount: decimalx.KnownInt(600), Unit: "g", CreatedAt: first.Add(time.Nanosecond)},
		{ID: "tofu-moved", LotID: "tofu-lot", ItemID: "tofu", Kind: Assertion, Amount: decimalx.KnownInt(600), Unit: "g", CreatedAt: first.Add(2 * time.Nanosecond)},
		{ID: "tofu-buy", LotID: "tofu-buy", ItemID: "tofu", Kind: Purchase, Amount: decimalx.KnownInt(1), Unit: "kg", CreatedAt: first},
		{ID: "tofu-undo", LotID: "tofu-buy", ItemID: "tofu", Kind: PurchaseReversal, Amount: decimalx.KnownInt(1), Unit: "kg", CreatedAt: first.Add(time.Second)},
		{ID: "tofu-waste", ItemID: "tofu", Kind: Waste, Amount: decimalx.KnownInt(100), Unit: "g", CreatedAt: first.Add(2 * time.Second)},
	}
	raw := []Event{
		{ItemID: "tofu", Kind: Preparation, Unit: "g", Amount: decimalx.KnownInt(200)},
		{ItemID: "tofu", Kind: Preparation, Unit: "kg", Amount: invDecimal(t, "0.1")},
	}
	changes, _ := projectPreparationStock(raw, events)
	require.Len(t, changes, 1)
	require.Equal(t, "500", changes[0].Before.String())
	require.Equal(t, "300", changes[0].Used.String())
	require.Equal(t, "200", changes[0].After.String())
}
