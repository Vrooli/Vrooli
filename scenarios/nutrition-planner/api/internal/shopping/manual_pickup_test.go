package shopping

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"

	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
)

func newManualPickupRepo(t *testing.T) (*sql.DB, *sqliteRepository) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(Schema() + "\n" + inventory.Schema()); err != nil {
		t.Fatal(err)
	}
	return db, NewSQLiteRepository(db, schedule.System()).(*sqliteRepository)
}

func TestManualItemsValidatePersistSortAndTrackPurchasedHistory(t *testing.T) {
	ctx := context.Background()
	_, repo := newManualPickupRepo(t)
	invalid := []ManualItem{
		{Key: "manual:bad key", Label: "Salt", Amount: "1", Unit: "g", Aisle: "pantry"},
		{Key: "manual:blank", Label: " ", Amount: "1", Unit: "g", Aisle: "pantry"},
		{Key: "manual:long", Label: "x", Amount: "1", Unit: "g", Aisle: "pantry"},
		{Key: "manual:zero", Label: "Salt", Amount: "0", Unit: "g", Aisle: "pantry"},
		{Key: "manual:negative", Label: "Salt", Amount: "-1", Unit: "g", Aisle: "pantry"},
		{Key: "manual:aisle", Label: "Salt", Amount: "1", Unit: "g", Aisle: "garage"},
	}
	invalid[2].Label = string(make([]byte, 121))
	for _, item := range invalid {
		if err := repo.AddManualItem(ctx, "home", item); !errors.Is(err, ErrInvalidShoppingItem) {
			t.Errorf("invalid item %+v returned %v", item, err)
		}
	}
	item := ManualItem{Key: "manual:rice", Label: "  Rice cakes ", Amount: "5.0", Unit: " packs ", Aisle: "pantry"}
	if err := repo.AddManualItem(ctx, "home", item); err != nil {
		t.Fatal(err)
	}
	if err := repo.AddManualItem(ctx, "home", ManualItem{Key: item.Key, Label: "Rice crackers", Amount: "5", Unit: "packs", Aisle: "other"}); !errors.Is(err, ErrShoppingItemChanged) {
		t.Fatalf("changed manual item retry error=%v", err)
	}
	if err := repo.AddManualItem(ctx, "home", ManualItem{Key: "manual:soap", Label: "Dish soap", Amount: "1", Unit: "bottle", Aisle: "household"}); err != nil {
		t.Fatal(err)
	}
	order := []string{"household", "produce", "bakery", "meat-seafood", "dairy-eggs", "pantry", "frozen", "other"}
	if err := repo.SetAisles(ctx, "home", order, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetAisles(ctx, "home", nil, "manual:rice", "frozen"); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetAisles(ctx, "home", []string{"pantry"}, "", ""); !errors.Is(err, ErrInvalidShoppingItem) {
		t.Fatalf("partial aisle order error=%v", err)
	}
	if err := repo.SetAisles(ctx, "home", nil, "recipe:one", "pantry"); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetAisles(ctx, "home", nil, "unrecognized", "pantry"); !errors.Is(err, ErrInvalidShoppingItem) {
		t.Fatalf("invalid aisle assignment error=%v", err)
	}
	if err := repo.SetAisles(ctx, "home", nil, "manual:missing", "pantry"); !errors.Is(err, ErrShoppingItemMissing) {
		t.Fatalf("unknown manual aisle assignment error=%v", err)
	}
	if err := repo.ConfirmPurchases(ctx, "home", "manual-trip", []PurchaseLine{{Key: "manual:rice", ItemID: "manual:rice", Amount: decimalx.KnownInt(2), Unit: "packs"}}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetManualItemRemoved(ctx, "home", "manual:soap", true); err != nil {
		t.Fatal(err)
	}
	list, err := repo.ManualList(ctx, "home")
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Active) != 1 || list.Active[0].Key != "manual:rice" || list.Active[0].Missing != "3 packs" || list.Active[0].ManualFulfilled != "2 packs" || list.Active[0].Aisle != "frozen" {
		t.Fatalf("active manual rows=%+v", list.Active)
	}
	if len(list.History) != 1 || list.History[0].Key != "manual:soap" || !list.History[0].ManualRemoved || !reflect.DeepEqual(list.Aisles.Order, order) || list.Aisles.Assignment["recipe:one"] != "pantry" {
		t.Fatalf("manual history/aisles=%+v aisles=%+v", list.History, list.Aisles)
	}
	sorted := append([]Line(nil), list.Active...)
	sorted = append(sorted, Line{Key: "ingredient:beans", Aisle: "produce"}, Line{Key: "ingredient:tofu"})
	sorted = append(sorted, Line{Key: "ingredient:soap", Aisle: "household"})
	list.Aisles.Sort(sorted)
	if sorted[0].Aisle != "household" || sorted[1].Aisle != "produce" || sorted[2].Aisle != "frozen" {
		t.Fatalf("aisle sort order=%+v", sorted)
	}
}

func TestPickupRevisionsNormalizeSupersedeAndClaimOnce(t *testing.T) {
	ctx := context.Background()
	db, repo := newManualPickupRepo(t)
	first, err := repo.SetPickup(ctx, "home", "", Pickup{ID: "pickup-1", Key: "ingredient:rice", Amount: "0.5", Unit: "kg"},
		Line{ItemID: "rice", Label: "Rice", Unit: "g"})
	if err != nil || first == nil || first.Amount != "500" || first.Unit != "g" || !first.StockCompatible {
		t.Fatalf("normalized pickup=%+v err=%v", first, err)
	}
	replay, err := repo.SetPickup(ctx, "home", "", Pickup{ID: "pickup-1", Key: "ingredient:rice", Amount: "500", Unit: "g"},
		Line{ItemID: "rice", Label: "Rice", Unit: "g"})
	if err != nil || replay == nil || replay.ID != first.ID {
		t.Fatalf("pickup replay=%+v err=%v", replay, err)
	}
	if _, err := repo.SetPickup(ctx, "home", "", Pickup{ID: "pickup-wrong", Key: "ingredient:rice", Amount: "1", Unit: "g"},
		Line{ItemID: "rice", Label: "Rice", Unit: "g"}); !errors.Is(err, ErrPickupChanged) {
		t.Fatalf("stale pickup identity error=%v", err)
	}
	second, err := repo.SetPickup(ctx, "home", first.ID, Pickup{ID: "pickup-2", Key: "ingredient:rice", Amount: "100", Unit: "g"},
		Line{ItemID: "rice", Label: "Rice", Unit: "g"})
	if err != nil || second == nil || second.Amount != "100" {
		t.Fatalf("replacement pickup=%+v err=%v", second, err)
	}
	line := Line{Key: second.Key, Label: "Rice", Unit: "g", Missing: "600 g", PickupAmount: "600"}
	line.ApplyPickup(second)
	if !line.Checked || line.RemainingToPickUp != "500 g" {
		t.Fatalf("picked-up amount projection=%+v", line)
	}
	tooMuch := *second
	tooMuch.Amount = "900"
	line.ApplyPickup(&tooMuch)
	if line.RemainingToPickUp != "0 g" {
		t.Fatalf("excess pickup should clamp remaining shortage: %s", line.RemainingToPickUp)
	}
	unsupported, err := repo.SetPickup(ctx, "home", second.ID, Pickup{ID: "pickup-3", Key: second.Key, Amount: "1", Unit: "can"},
		Line{ItemID: "rice", Label: "Rice", Unit: "g"})
	if err != nil || unsupported == nil || unsupported.StockCompatible {
		t.Fatalf("incompatible quantity should remain tracked without stock effects: pickup=%+v err=%v", unsupported, err)
	}
	unsupportedLine := PurchaseLine{Key: second.Key, ItemID: second.ItemID, PickupID: unsupported.ID, Amount: decimalx.KnownInt(1), Unit: "can"}
	if err := repo.ConfirmPurchases(ctx, "home", "unsupported-trip", []PurchaseLine{unsupportedLine}); !errors.Is(err, ErrPickupUnit) {
		t.Fatalf("confirming incompatible stock unit error=%v", err)
	}
	second, err = repo.SetPickup(ctx, "home", unsupported.ID, Pickup{ID: "pickup-4", Key: second.Key, Amount: "100", Unit: "g"},
		Line{ItemID: "rice", Label: "Rice", Unit: "g"})
	if err != nil || second == nil || !second.StockCompatible {
		t.Fatalf("compatible replacement pickup=%+v err=%v", second, err)
	}
	lines := []PurchaseLine{{Key: second.Key, ItemID: second.ItemID, PickupID: second.ID, Amount: decimalx.KnownInt(100), Unit: "g"}}
	if err := repo.ConfirmPurchases(ctx, "home", "pickup-trip", lines); err != nil {
		t.Fatal(err)
	}
	if pending, err := repo.PendingPickups(ctx, "home"); err != nil || len(pending) != 0 {
		t.Fatalf("claimed pickup remained pending: %+v err=%v", pending, err)
	}
	events, err := inventory.NewSQLiteRepository(db).List(ctx, "home")
	if err != nil || len(events) != 1 || events[0].Amount.String() != "100" || events[0].ItemID != "rice" {
		t.Fatalf("pickup stock events=%+v err=%v", events, err)
	}
	if err := repo.ConfirmPurchases(ctx, "home", "other-trip", lines); !errors.Is(err, ErrPickupChanged) {
		t.Fatalf("claimed pickup reuse error=%v", err)
	}
}

func TestPickupFlagsChangedPlannedNeedButNotChangedStockShortage(t *testing.T) {
	ctx := context.Background()
	_, repo := newManualPickupRepo(t)
	pickup, err := repo.SetPickup(ctx, "home", "", Pickup{ID: "rice-pickup", Key: "ingredient:rice", Amount: "100", Unit: "g"},
		Line{ItemID: "rice", Label: "Rice", Unit: "g", Amount: decimalx.KnownInt(150)})
	if err != nil || pickup == nil || pickup.PlannedNeed != "150" || pickup.PlannedUnit != "g" {
		t.Fatalf("pickup should retain the planned need when set: %+v (%v)", pickup, err)
	}

	changedPlan := Line{Key: pickup.Key, Label: "Rice", Unit: "g", Amount: decimalx.KnownInt(300), Need: "300 g", Missing: "300 g", PickupAmount: "300"}
	changedPlan.ApplyPickup(pickup)
	if !changedPlan.PickupMismatch || changedPlan.RemainingToPickUp != "200 g" {
		t.Fatalf("changed plan should retain pickup and expose its current remainder: %+v", changedPlan)
	}

	changedStock := Line{Key: pickup.Key, Label: "Rice", Unit: "g", Amount: decimalx.KnownInt(150), Need: "150 g", Missing: "50 g", PickupAmount: "50"}
	changedStock.ApplyPickup(pickup)
	if changedStock.PickupMismatch {
		t.Fatalf("stock changes alone should not mark the planned need as changed: %+v", changedStock)
	}

	state, err := repo.PersistedState(ctx, "home")
	if err != nil || len(state.Pickups) != 1 || state.Pickups[0].PlannedNeed != "150" || state.Pickups[0].PlannedUnit != "g" {
		t.Fatalf("portable state lost pickup baseline: %+v (%v)", state.Pickups, err)
	}
	tx, err := repo.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := RestorePickups(ctx, tx, "home", state.Pickups); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	restored, err := repo.PendingPickups(ctx, "home")
	if err != nil || len(restored) != 1 || restored[0].PlannedNeed != "150" || restored[0].PlannedUnit != "g" {
		t.Fatalf("pickup baseline did not survive portable restore: %+v (%v)", restored, err)
	}
}

func TestSchemaUpgradeKeepsLegacyPickupWithoutNeedSnapshot(t *testing.T) {
	ctx := context.Background()
	db, repo := newManualPickupRepo(t)
	if _, err := db.ExecContext(ctx, "DROP TABLE shopping_pickup_need_snapshots"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO shopping_pickups(workspace_id,pickup_id,line_key,item_id,label,amount,unit,stock_compatible,status)
		VALUES('home','legacy-pickup','ingredient:rice','rice','Rice','100','g',1,'pending')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, Schema()); err != nil {
		t.Fatalf("reapplying the domain schema should add the baseline table: %v", err)
	}
	pickups, err := repo.PendingPickups(ctx, "home")
	if err != nil || len(pickups) != 1 || pickups[0].ID != "legacy-pickup" || pickups[0].PlannedNeed != "" {
		t.Fatalf("legacy pickup should remain readable without an invented baseline: %+v (%v)", pickups, err)
	}
}

func TestManualRemovalRequiresClearingPendingPickup(t *testing.T) {
	ctx := context.Background()
	_, repo := newManualPickupRepo(t)
	if err := repo.AddManualItem(ctx, "home", ManualItem{Key: "manual:milk", Label: "Milk", Amount: "2", Unit: "bottle", Aisle: "dairy-eggs"}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SetPickup(ctx, "home", "", Pickup{ID: "milk-pickup", Key: "manual:milk", Amount: "1", Unit: "bottle"}, Line{}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetManualItemRemoved(ctx, "home", "manual:milk", true); !errors.Is(err, ErrShoppingItemChanged) {
		t.Fatalf("removing an item with a pending pickup error=%v", err)
	}
	cleared, err := repo.SetPickup(ctx, "home", "milk-pickup", Pickup{ID: "milk-clear", Key: "manual:milk", Amount: "0"}, Line{})
	if err != nil || cleared != nil {
		t.Fatalf("clear pickup result=%+v err=%v", cleared, err)
	}
	if err := repo.SetManualItemRemoved(ctx, "home", "manual:milk", true); err != nil {
		t.Fatal(err)
	}
}
