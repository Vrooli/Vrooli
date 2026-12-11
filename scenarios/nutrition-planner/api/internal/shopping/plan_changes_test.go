package shopping

import (
	"testing"

	"nutrition-planner/internal/decimalx"
)

func TestPlanDemandChangesReportsAddedIncreasedDecreasedAndRemovedRows(t *testing.T) {
	before := []Line{
		{Key: "ingredient:rice", Label: "Rice", Amount: decimalx.KnownInt(150), Unit: "g"},
		{Key: "ingredient:beans", Label: "Beans", Amount: decimalx.KnownInt(2), Unit: "can"},
		{Key: "ingredient:lentils", Label: "Lentils", Amount: decimalx.KnownInt(1), Unit: "can"},
		{Key: "manual:soap", Label: "Soap", Manual: true, Amount: decimalx.KnownInt(1), Unit: "bottle"},
	}
	after := []Line{
		{Key: "ingredient:rice", Label: "Rice", Amount: decimalx.KnownInt(300), Unit: "g"},
		{Key: "ingredient:beans", Label: "Beans", Amount: decimalx.KnownInt(1), Unit: "can"},
		{Key: "ingredient:tofu", Label: "Tofu", Amount: decimalx.KnownInt(200), Unit: "g"},
		{Key: "manual:soap", Label: "Soap", Manual: true, Amount: decimalx.KnownInt(1), Unit: "bottle"},
	}
	got := PlanDemandChanges(before, after)
	if len(got) != 4 {
		t.Fatalf("expected four demand changes, got %+v", got)
	}
	want := []DemandChange{
		{Key: "ingredient:beans", Label: "Beans", Unit: "can", Kind: DemandDecreased, Before: decimalx.KnownInt(2), After: decimalx.KnownInt(1), Amount: decimalx.KnownInt(1)},
		{Key: "ingredient:lentils", Label: "Lentils", Unit: "can", Kind: DemandRemoved, Before: decimalx.KnownInt(1), After: decimalx.KnownInt(0), Amount: decimalx.KnownInt(1)},
		{Key: "ingredient:rice", Label: "Rice", Unit: "g", Kind: DemandIncreased, Before: decimalx.KnownInt(150), After: decimalx.KnownInt(300), Amount: decimalx.KnownInt(150)},
		{Key: "ingredient:tofu", Label: "Tofu", Unit: "g", Kind: DemandAdded, Before: decimalx.KnownInt(0), After: decimalx.KnownInt(200), Amount: decimalx.KnownInt(200)},
	}
	for i := range want {
		if got[i].Key != want[i].Key || got[i].Kind != want[i].Kind || got[i].Before.String() != want[i].Before.String() || got[i].After.String() != want[i].After.String() || got[i].Amount.String() != want[i].Amount.String() {
			t.Fatalf("change %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestPlanDemandChangesSuppressesIncompleteRecipeDemand(t *testing.T) {
	known := []Line{{Key: "ingredient:rice", Label: "Rice", Amount: decimalx.KnownInt(100), Unit: "g"}}
	if got := PlanDemandChanges(append(known, Line{Key: "recipe:unavailable"}), known); got != nil {
		t.Fatalf("incomplete demand must not produce a partial diff: %+v", got)
	}
	if got := PlanDemandChanges([]Line{{Key: "ingredient:rice", Amount: decimalx.Unknown, Unit: "g"}}, known); len(got) != 0 {
		t.Fatalf("unknown demand must not produce an invented change: %+v", got)
	}
}
