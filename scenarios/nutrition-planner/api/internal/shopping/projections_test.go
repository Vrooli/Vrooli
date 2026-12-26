package shopping

import (
	"testing"
	"time"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
)

func TestAddedQuantitiesUsesComparablePlannedDemand(t *testing.T) {
	before := []Line{{Key: "rice", Label: "Rice", Amount: decimalx.KnownInt(1), Unit: "kg"}}
	after := []Line{
		{Key: "rice", Label: "Rice", Amount: decimalx.KnownInt(1500), Unit: "g"},
		{Key: "beans", Label: "Beans", Amount: decimalx.KnownInt(2), Unit: "can"},
		{Key: "manual", Label: "Note", Amount: decimalx.KnownInt(1), Unit: "each", Manual: true},
		{Key: "unknown", Label: "Unknown", Amount: decimalx.Unknown, Unit: "g"},
		{Key: "no-unit", Label: "No unit", Amount: decimalx.KnownInt(3)},
	}
	got := AddedQuantities(before, after)
	if len(got) != 2 || got[0].Key != "rice" || got[0].Amount.String() != "500" || got[0].Unit != "g" || got[1].Key != "beans" {
		t.Fatalf("added demand=%+v", got)
	}
	if AddedQuantities([]Line{{Key: "recipe:r1"}}, after) != nil || AddedQuantities(before, []Line{{Key: "recipe:r2"}}) != nil {
		t.Fatal("unresolved recipe demand must keep the complete preview unknown")
	}
	if got := AddedQuantities(before, []Line{{Key: "rice", Amount: decimalx.KnownInt(500), Unit: "g"}}); len(got) != 0 {
		t.Fatalf("decreased demand was reported as added: %+v", got)
	}
}

func TestCheckoutSubtotalKeepsUnknownAndMixedCurrencyLinesVisible(t *testing.T) {
	lines := []Line{
		{Label: "Rice", checkoutAmount: decimalx.KnownInt(4), checkoutCurrency: "USD"},
		{Label: "Beans", checkoutAmount: decimalx.KnownInt(3), checkoutCurrency: "USD"},
		{Label: "Tea", checkoutAmount: decimalx.KnownInt(5), checkoutCurrency: "CAD"},
		{Label: "Unknown", checkoutAmount: decimalx.Unknown},
		{Label: "Invalid", checkoutAmount: decimalx.KnownInt(-1)},
	}
	total, unknown, known := CheckoutSubtotal(lines, "USD")
	if total.String() != "7" || known != 2 || len(unknown) != 3 || unknown[0] != "Tea" || unknown[1] != "Unknown" || unknown[2] != "Invalid" {
		t.Fatalf("subtotal=%s unknown=%v known=%d", total, unknown, known)
	}
}

func TestDemandPreparationsKeepsOnlyMatchingUncookedPinnedSources(t *testing.T) {
	meal := planning.Occurrence{Date: "2026-12-01", SlotName: "dinner", RecipeID: "soup", RecipeRevision: 2, RecipeName: "Old title", Quantity: "4"}
	leftover := planning.Occurrence{Date: "2026-12-02", SlotName: "lunch", RecipeID: "soup", RecipeRevision: 2, Quantity: "2", LeftoverSourceDate: meal.Date, LeftoverSourceSlot: meal.SlotName}
	demandMeal := meal
	demandMeal.RecipeName = "Pinned title"
	stale := meal
	stale.RecipeRevision = 1
	got := DemandPreparations(planning.Draft{Occurrences: []planning.Occurrence{meal, leftover}}, planning.Draft{Occurrences: []planning.Occurrence{demandMeal, leftover, stale}}, []recipe.Recipe{{ID: "soup", Revision: 2, Name: "Current pinned title"}})
	if len(got) != 1 || got[0].Source.RecipeName != "Current pinned title" || got[0].PrepQuantity != "4" || len(got[0].Leftovers) != 1 || got[0].Leftovers[0].Key() != leftover.Key() {
		t.Fatalf("preparations=%+v", got)
	}
}

func TestAcquisitionStockHistoryOmitsAmbiguousBalancesAndNonStockLines(t *testing.T) {
	stamp := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	line := PurchaseLine{Key: "ingredient:rice", ItemID: "rice", Amount: decimalx.KnownInt(500), Unit: "g"}
	review := RecordedReview{ID: "review", CreatedAt: stamp.Format(time.RFC3339Nano), Lines: []PurchaseLine{
		line,
		{Key: "ingredient:omitted", ItemID: "other", Amount: decimalx.KnownInt(1), Unit: "each", Omitted: true},
		{Key: "manual:note", ItemID: "manual", Amount: decimalx.KnownInt(1), Unit: "each"},
		{Key: "purchase-only", ItemID: "other", Amount: decimalx.KnownInt(1), Unit: "each", PurchaseOnly: true},
	}}
	id := purchaseStockEventID(review.ID, line)
	events := []inventory.Event{
		{ID: "earlier", Kind: inventory.Assertion, ItemID: "rice", Amount: decimalx.KnownInt(100), Unit: "g", CreatedAt: stamp.Add(-time.Hour)},
		{ID: id, Kind: inventory.Purchase, ItemID: "rice", Amount: decimalx.KnownInt(500), Unit: "g", CreatedAt: stamp},
	}
	got := AcquisitionStockHistory(review, events)
	if len(got) != 1 || got[line.Key].EventID != id || got[line.Key].Before.String() != "100" || got[line.Key].After.String() != "600" {
		t.Fatalf("acquisition history=%+v", got)
	}
	// An unrelated stock change at the exact receipt timestamp makes historical
	// before/after balances ambiguous, while retaining the receipt identity.
	events = append(events, inventory.Event{ID: "simultaneous", Kind: inventory.Assertion, ItemID: "rice", Amount: decimalx.KnownInt(25), Unit: "g", CreatedAt: stamp})
	got = AcquisitionStockHistory(review, events)
	if got[line.Key].EventID != id || !got[line.Key].Before.IsUnknown() || !got[line.Key].After.IsUnknown() {
		t.Fatalf("ambiguous acquisition history should preserve identity and omit balances: %+v", got)
	}
}
