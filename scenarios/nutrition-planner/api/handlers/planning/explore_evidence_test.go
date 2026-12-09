package planning

import (
	"testing"
	"time"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/recipe"
)

// [REQ:EXPL-002]
func TestKitchenStockReasonRequiresKnownPositiveCompatibleEvidence(t *testing.T) {
	meal := recipe.Recipe{Ingredients: []recipe.Ingredient{{ID: "beans", Name: "Beans", Amount: "100", Unit: "g"}}}
	now := time.Now().UTC()
	known := inventory.ProjectRawStock([]inventory.Event{{ID: "lot", Kind: inventory.Assertion, ItemID: "beans", Amount: decimalx.KnownInt(50), Unit: "g", AmountMode: inventory.AmountExact, CreatedAt: now}}, map[string]bool{"beans": true}, true)
	if reason := kitchenStockReason(meal, known); reason == nil || reason.Code != "uses_kitchen_stock" || reason.Rule != "Beans" {
		t.Fatalf("known positive stock should earn a Kitchen discovery reason: %+v", reason)
	}
	zero := inventory.ProjectRawStock([]inventory.Event{{ID: "lot", Kind: inventory.Assertion, ItemID: "beans", Amount: decimalx.KnownInt(0), Unit: "g", AmountMode: inventory.AmountExact, CreatedAt: now}}, map[string]bool{"beans": true}, true)
	if reason := kitchenStockReason(meal, zero); reason != nil {
		t.Fatalf("zero stock must not earn a use-what-you-have reason: %+v", reason)
	}
	estimated := inventory.ProjectRawStock([]inventory.Event{{ID: "lot", Kind: inventory.Assertion, ItemID: "beans", Amount: decimalx.KnownInt(500), Unit: "g", AmountMode: inventory.AmountEstimated, CreatedAt: now}}, map[string]bool{"beans": true}, true)
	if reason := kitchenStockReason(meal, estimated); reason != nil {
		t.Fatalf("estimated stock must not be represented as a known amount: %+v", reason)
	}
}
