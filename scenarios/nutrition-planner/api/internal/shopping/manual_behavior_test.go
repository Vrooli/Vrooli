package shopping

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"nutrition-planner/internal/decimalx"
)

func TestManualListMovesFullyPurchasedItemsToHistoryAndUsesDefaultAisles(t *testing.T) {
	ctx := context.Background()
	_, repo := newManualPickupRepo(t)
	item := ManualItem{Key: "manual:tea", Label: "Tea", Amount: "2", Unit: "box", Aisle: DefaultAisle}
	if err := repo.AddManualItem(ctx, "home", item); err != nil {
		t.Fatal(err)
	}
	if err := repo.AddManualItem(ctx, "home", item); err != nil {
		t.Fatalf("replaying the same manual item should be safe: %v", err)
	}
	if err := repo.ConfirmPurchases(ctx, "home", "tea-trip", []PurchaseLine{{
		Key: item.Key, ItemID: item.Key, Amount: decimalx.KnownInt(2), Unit: item.Unit,
	}}); err != nil {
		t.Fatal(err)
	}

	list, err := repo.ManualList(ctx, "home")
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Active) != 0 || len(list.History) != 1 {
		t.Fatalf("fully purchased item should appear only in history: active=%+v history=%+v", list.Active, list.History)
	}
	if got := list.History[0]; got.Key != item.Key || got.Missing != "0 box" || got.ManualFulfilled != "2 box" || got.ManualRemoved {
		t.Fatalf("fully purchased history row=%+v", got)
	}
	if !reflect.DeepEqual(list.Aisles.Order, defaultAisles) {
		t.Fatalf("default aisle order=%v want=%v", list.Aisles.Order, defaultAisles)
	}
}

func TestManualRemovalClearsCheckAndCanBeReversed(t *testing.T) {
	ctx := context.Background()
	_, repo := newManualPickupRepo(t)
	item := ManualItem{Key: "manual:soap", Label: "Dish soap", Amount: "1", Unit: "bottle", Aisle: "household"}
	if err := repo.AddManualItem(ctx, "home", item); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetChecked(ctx, "home", item.Key, true); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetManualItemRemoved(ctx, "home", item.Key, true); err != nil {
		t.Fatal(err)
	}
	checks, err := repo.Checked(ctx, "home")
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := checks[item.Key]; exists {
		t.Fatalf("removed item retained its checklist state: %v", checks)
	}
	if err := repo.SetManualItemRemoved(ctx, "home", "manual:missing", false); !errors.Is(err, ErrShoppingItemMissing) {
		t.Fatalf("missing item removal error=%v", err)
	}
	if err := repo.SetManualItemRemoved(ctx, "home", "manual:bad key", false); !errors.Is(err, ErrInvalidShoppingItem) {
		t.Fatalf("invalid manual key error=%v", err)
	}
	if err := repo.SetManualItemRemoved(ctx, "home", item.Key, false); err != nil {
		t.Fatal(err)
	}
	list, err := repo.ManualList(ctx, "home")
	if err != nil {
		t.Fatal(err)
	}
	if len(list.History) != 0 || len(list.Active) != 1 || list.Active[0].ManualRemoved {
		t.Fatalf("restored item should return to active list: active=%+v history=%+v", list.Active, list.History)
	}
}
