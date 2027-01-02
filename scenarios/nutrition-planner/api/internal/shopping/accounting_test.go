package shopping

import (
	"context"
	"errors"
	"testing"
	"time"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/planning"
)

func TestAcquisitionPricesFollowActiveReceiptsAndExcludeNonStockRows(t *testing.T) {
	ctx := context.Background()
	db, repo := newManualPickupRepo(t)
	line := func(key, item, price string, amount int64) PurchaseLine {
		return PurchaseLine{Key: key, ItemID: item, Amount: decimalx.KnownInt(amount), Unit: "g", Price: price}
	}
	if err := repo.AddManualItem(ctx, "home", ManualItem{Key: "manual:salt", Label: "Salt", Amount: "1", Unit: "g", Aisle: "pantry"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.ConfirmPurchases(ctx, "home", "original", []PurchaseLine{
		line("ingredient:rice", "rice", "2.50 USD", 400),
		line("manual:salt", "manual:salt", "1 USD", 1),
		{Key: "purchase-only:bags", ItemID: "bags", Amount: decimalx.KnownInt(1), Unit: "each", Price: "0.10 USD", PurchaseOnly: true},
		{Key: "ingredient:beans", ItemID: "beans", Unit: "can", Price: "3 USD", Omitted: true},
	}); err != nil {
		t.Fatal(err)
	}
	corrected := line("ingredient:rice", "rice", "3.25 USD", 500)
	correction := []PurchaseLine{
		corrected,
		line("manual:salt", "manual:salt", "1 USD", 1),
		{Key: "purchase-only:bags", ItemID: "bags", Amount: decimalx.KnownInt(1), Unit: "each", Price: "0.10 USD", PurchaseOnly: true},
		{Key: "ingredient:beans", ItemID: "beans", Unit: "can", Price: "3 USD", Omitted: true},
	}
	if err := repo.RecoverPurchase(ctx, "home", "original", "correction", correction, ""); err != nil {
		t.Fatal(err)
	}

	prices, err := AcquisitionPrices(ctx, db, "home")
	if err != nil {
		t.Fatal(err)
	}
	if len(prices) != 1 {
		t.Fatalf("active stock acquisition prices = %#v, want only corrected rice", prices)
	}
	wantID := purchaseStockEventID("correction", corrected)
	got, ok := prices[wantID]
	if !ok || got.ItemID != "rice" || got.Quantity.String() != "500" || got.Unit != "g" || got.Price != "3.25 USD" {
		t.Fatalf("corrected rice acquisition = %+v, present=%v", got, ok)
	}
	other, err := AcquisitionPrices(ctx, db, "another-workspace")
	if err != nil {
		t.Fatal(err)
	} else if len(other) != 0 {
		t.Fatalf("workspace leaked acquisition prices: %#v", other)
	}
}

func TestPurchaseSpendUsesHalfOpenDatesAndPreservesUnknownAndMixedCurrency(t *testing.T) {
	ctx := context.Background()
	db, repo := newManualPickupRepo(t)
	known := func(key, price string) PurchaseLine {
		return PurchaseLine{Key: key, ItemID: key, Amount: decimalx.KnownInt(1), Unit: "each", Price: price}
	}
	if err := repo.ConfirmPurchases(ctx, "home", "before", []PurchaseLine{known("old", "100 USD")}); err != nil {
		t.Fatal(err)
	}
	if err := repo.ConfirmPurchases(ctx, "home", "inside", []PurchaseLine{
		known("rice", "1.20 USD"), known("tea", "4 EUR"),
		known("unknown", "not a price"),
		{Key: "omitted", ItemID: "omitted", Unit: "each", Price: "50 USD", Omitted: true},
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.ConfirmPurchases(ctx, "home", "inside-2", []PurchaseLine{known("rice", "2.30 USD")}); err != nil {
		t.Fatal(err)
	}
	if err := repo.ConfirmPurchases(ctx, "home", "at-until", []PurchaseLine{known("new", "200 USD")}); err != nil {
		t.Fatal(err)
	}
	if err := repo.ConfirmPurchases(ctx, "home", "usd-only", []PurchaseLine{known("known-usd", "2 USD"), known("unknown-usd", "bad")}); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 5, 3, 10, 0, 0, 0, time.UTC)
	for id, stamp := range map[string]time.Time{
		"before": base.Add(-time.Nanosecond), "inside": base, "at-until": base.Add(time.Hour),
		"inside-2": base.Add(time.Minute),
		"usd-only": base.Add(2 * time.Hour),
	} {
		if _, err := db.Exec(`UPDATE shopping_purchase_reviews SET created_at=? WHERE workspace_id='home' AND review_id=?`, stamp.Format(time.RFC3339Nano), id); err != nil {
			t.Fatal(err)
		}
	}
	spend, err := repo.PurchaseSpend(ctx, "home", base, base.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if spend.TotalLines != 4 || spend.PricedLines != 3 || spend.KnownAmount != "" {
		t.Fatalf("mixed/unknown spend = %+v", spend)
	}
	if spend.ByLine["rice"] != "3.5 USD" {
		t.Fatalf("repeated line total = %#v, want exact combined USD amount", spend.ByLine)
	}
	if _, ok := spend.ByLine["unknown"]; ok {
		t.Fatalf("unpriced line was reported as fully priced: %#v", spend.ByLine)
	}
	if _, ok := spend.ByLine["old"]; ok {
		t.Fatalf("receipt before inclusive start was counted: %#v", spend.ByLine)
	}
	if _, ok := spend.ByLine["new"]; ok {
		t.Fatalf("receipt at exclusive end was counted: %#v", spend.ByLine)
	}

	// An unknown line leaves the known subtotal available when the priced lines
	// all use one currency.
	partial, err := repo.PurchaseSpend(ctx, "home", base, base.Add(time.Nanosecond))
	if err != nil {
		t.Fatal(err)
	}
	if partial.KnownAmount != "" { // The included EUR line makes the currency ambiguous.
		t.Fatalf("mixed currency aggregate = %+v", partial)
	}
	usdOnly, err := repo.PurchaseSpend(ctx, "home", base.Add(2*time.Hour), base.Add(3*time.Hour))
	if err != nil || usdOnly.KnownAmount != "2 USD" || usdOnly.PricedLines != 1 || usdOnly.TotalLines != 2 {
		t.Fatalf("single-currency partial subtotal=%+v err=%v", usdOnly, err)
	}
	if _, err := repo.PurchaseSpend(ctx, "home", time.Time{}, time.Time{}); err != nil {
		t.Fatal(err)
	}
}

func TestPickupClearIsIdempotentAndPendingProjectionIsScoped(t *testing.T) {
	ctx := context.Background()
	_, repo := newManualPickupRepo(t)
	if _, err := repo.SetPickup(ctx, "home", "", Pickup{ID: "clear-me", Key: "ingredient:rice", Amount: "2", Unit: "can"},
		Line{ItemID: "rice", Label: "Rice", Unit: "can"}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SetPickup(ctx, "other", "", Pickup{ID: "other-pickup", Key: "ingredient:rice", Amount: "1", Unit: "can"},
		Line{ItemID: "rice", Label: "Rice", Unit: "can"}); err != nil {
		t.Fatal(err)
	}
	cleared, err := repo.SetPickup(ctx, "home", "clear-me", Pickup{ID: "clear-event", Key: "ingredient:rice", Amount: "0"}, Line{})
	if err != nil || cleared != nil {
		t.Fatalf("clear result=%+v err=%v", cleared, err)
	}
	if _, err := repo.SetPickup(ctx, "home", "clear-event", Pickup{ID: "clear-event", Key: "ingredient:rice", Amount: "0"}, Line{}); err != nil {
		t.Fatalf("identical clear retry should be idempotent: %v", err)
	}
	if _, err := repo.SetPickup(ctx, "home", "clear-event", Pickup{ID: "stale", Key: "ingredient:rice", Amount: "1", Unit: "can"}, Line{}); !errors.Is(err, ErrPickupChanged) {
		t.Fatalf("cleared pickup mutation error=%v", err)
	}
	pending, err := repo.PendingPickups(ctx, "home")
	if err != nil || len(pending) != 0 {
		t.Fatalf("cleared pickup remains pending: %+v err=%v", pending, err)
	}
	other, err := repo.PendingPickups(ctx, "other")
	if err != nil || len(other) != 1 || other[0].ID != "other-pickup" {
		t.Fatalf("workspace-scoped pending pickups=%+v err=%v", other, err)
	}
	state, err := repo.PersistedState(ctx, "home")
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Pickups) != 2 {
		t.Fatalf("pickup history did not retain clear transition: %+v", state.Pickups)
	}
	for _, pickup := range state.Pickups {
		if pickup.Status == pickupPending {
			t.Fatalf("clearing pickup left a pending portable record: %+v", state.Pickups)
		}
	}
}

func TestPickupInputRejectsMalformedAndNegativeQuantities(t *testing.T) {
	for _, input := range []Pickup{
		{ID: "", Key: "ingredient:rice", Amount: "1", Unit: "g"},
		{ID: "id", Key: "ingredient:rice", Amount: "-0.1", Unit: "g"},
		{ID: "id", Key: "ingredient:rice", Amount: "many", Unit: "g"},
		{ID: "id", Key: "ingredient:rice", Amount: "1", Unit: ""},
	} {
		if _, err := pickupInput(input); !errors.Is(err, ErrInvalidPurchase) {
			t.Errorf("pickupInput(%+v) error=%v, want invalid purchase", input, err)
		}
	}
}

func TestPickupRevisionFenceRejectsStalePlanAndAcceptsCurrentPlan(t *testing.T) {
	ctx := context.Background()
	db, repo := newManualPickupRepo(t)
	if _, err := db.Exec(planning.Schema()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO plan_state(workspace_id,revision,metadata_json,unresolved_json,updated_at) VALUES('home',4,'{}','[]','now')`); err != nil {
		t.Fatal(err)
	}
	pickup := Pickup{ID: "fenced", Key: "ingredient:rice", Amount: "2", Unit: "can"}
	evidence := Line{ItemID: "rice", Label: "Rice", Unit: "can"}
	if _, err := repo.SetPickupAtRevision(ctx, "home", "", pickup, evidence, 3); !errors.Is(err, ErrChecklistPlanChanged) {
		t.Fatalf("stale plan pickup error=%v", err)
	}
	if pending, err := repo.PendingPickups(ctx, "home"); err != nil || len(pending) != 0 {
		t.Fatalf("stale plan wrote pickup: %+v err=%v", pending, err)
	}
	if _, err := repo.SetPickupAtRevision(ctx, "home", "", pickup, evidence, 4); err != nil {
		t.Fatalf("current plan pickup error=%v", err)
	}
}

func TestPortablePickupValidationAndRestorePreserveOnlyConsistentState(t *testing.T) {
	valid := PersistedState{Pickups: []Pickup{{ID: "pending", Key: "ingredient:rice", ItemID: "rice", Label: "Rice", Amount: "2", Unit: "can", Status: pickupPending}}}
	if err := ValidatePortablePickups(valid); err != nil {
		t.Fatalf("valid pending pickup rejected: %v", err)
	}
	invalid := []PersistedState{
		{Pickups: []Pickup{{ID: "zero", Key: "k", ItemID: "i", Unit: "g", Amount: "0", Status: pickupPending}}},
		{Pickups: []Pickup{{ID: "same", Key: "k", ItemID: "i", Unit: "g", Amount: "1", Status: pickupPending}, {ID: "same", Key: "other", ItemID: "i", Unit: "g", Amount: "1", Status: pickupPending}}},
		{Pickups: []Pickup{{ID: "one", Key: "k", ItemID: "i", Unit: "g", Amount: "1", Status: pickupPending}, {ID: "two", Key: "k", ItemID: "i", Unit: "g", Amount: "1", Status: pickupPending}}},
		{Pickups: []Pickup{{ID: "claimed", Key: "k", ItemID: "i", Unit: "g", Amount: "1", Status: pickupClaimed}}},
		{Pickups: []Pickup{{ID: "negative-need", Key: "k", ItemID: "i", Unit: "g", Amount: "1", PlannedNeed: "-1", PlannedUnit: "g", Status: pickupPending}}},
		{Pickups: []Pickup{{ID: "unitless-need", Key: "k", ItemID: "i", Unit: "g", Amount: "1", PlannedNeed: "100", Status: pickupPending}}},
	}
	for _, state := range invalid {
		if err := ValidatePortablePickups(state); err == nil {
			t.Errorf("inconsistent portable pickup state accepted: %+v", state)
		}
	}

	ctx := context.Background()
	db, repo := newManualPickupRepo(t)
	if _, err := repo.SetPickup(ctx, "home", "", Pickup{ID: "old", Key: "ingredient:old", Amount: "1", Unit: "can"}, Line{ItemID: "old", Label: "Old", Unit: "can"}); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	replacement := Pickup{ID: "restored", Key: "ingredient:rice", ItemID: "rice", Label: "Rice", Amount: "2", Unit: "can", Status: pickupPending}
	if err := RestorePickups(ctx, tx, "home", []Pickup{replacement}); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	pending, err := repo.PendingPickups(ctx, "home")
	if err != nil || len(pending) != 1 || pending[0].ID != "restored" || pending[0].Key != "ingredient:rice" {
		t.Fatalf("restored pending pickups=%+v err=%v", pending, err)
	}
}
