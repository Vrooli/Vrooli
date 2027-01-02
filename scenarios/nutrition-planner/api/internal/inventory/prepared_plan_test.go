package inventory

import (
	"testing"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/planning"
)

func TestPreparedPlanningInputsProjectsOnlyValidServingAndIntakeEvents(t *testing.T) {
	batches := []Batch{
		{ID: "cook-session:planned.2026-12-01.64696e6e6572.active", RecipeID: "soup", RecipeRevision: 3, Unit: "serving", Yield: decimalx.KnownInt(4), Available: decimalx.KnownInt(3)},
		{ID: "legacy-batch", RecipeID: "old", RecipeRevision: 1, Unit: "serving", Yield: decimalx.KnownInt(2), Available: decimalx.KnownInt(1)},
		{ID: "cook-session:planned.2026-12-01..active", RecipeID: "bad", RecipeRevision: 1},
	}
	events := []Event{
		{ID: "plan-portion:2026-12-01:dinner:serve:1", Kind: BatchPortion, BatchID: batches[0].ID, Amount: decimalx.KnownInt(1)},
		{ID: "plan-portion:2026-12-01:dinner:undo:1", Kind: PortionUndo, BatchID: batches[0].ID, Amount: decimalx.KnownInt(1)},
		{ID: "plan-portion:2026-12-01:dinner:undo:2", Kind: BatchPortion, BatchID: batches[0].ID, Amount: decimalx.KnownInt(1)}, // mismatched event kind
		{ID: "plan-portion:not-a-date:dinner:serve:1", Kind: BatchPortion, Amount: decimalx.KnownInt(1)},
		{ID: "intake-1", Kind: PreparedEaten, BatchID: batches[0].ID, Amount: decimalx.KnownInt(1), Intake: &PreparedIntake{Date: "2026-12-02", SlotName: "lunch"}},
		{ID: "undo-1", Kind: PreparedUndo, BatchID: batches[0].ID, Amount: decimalx.KnownInt(1), Intake: &PreparedIntake{Date: "2026-12-02", SlotName: "lunch", CorrectionOf: "intake-1"}},
		{ID: "missing-intake", Kind: PreparedEaten, Amount: decimalx.KnownInt(1)},
		{ID: "preparation", Kind: Preparation},
	}
	prepared, portions := PreparedPlanningInputs(batches, events)
	if len(prepared) != 1 || prepared[0].Source != (planning.MealSlotKey{Date: "2026-12-01", Slot: "dinner"}) || prepared[0].Recipe != (planning.RecipeVersion{ID: "soup", Revision: 3}) || prepared[0].Available.String() != "3" {
		t.Fatalf("prepared batches=%+v", prepared)
	}
	if len(portions) != 4 {
		t.Fatalf("projected portions=%+v", portions)
	}
	if portions[0].Meal != (planning.MealSlotKey{Date: "2026-12-01", Slot: "dinner"}) || portions[0].Reverses != "" || portions[1].Reverses != portions[0].ID {
		t.Fatalf("planned portions=%+v", portions[:2])
	}
	if portions[2].Meal != (planning.MealSlotKey{Date: "2026-12-02", Slot: "lunch"}) || portions[2].Reverses != "" || portions[3].Reverses != "intake-1" {
		t.Fatalf("intake portions=%+v", portions[2:])
	}
}

func TestPlannedPortionAndBatchIdentitiesRejectMalformedValues(t *testing.T) {
	for _, id := range []string{"", "plan-portion:2026-12-01:dinner:serve:01", "plan-portion:2026-02-30:dinner:serve:1", "plan-portion:2026-12-01::serve:1", "plan-portion:2026-12-01:dinner:undo:1:extra"} {
		if _, ok := parsePlannedPortion(id); ok {
			t.Errorf("parsePlannedPortion(%q) unexpectedly accepted", id)
		}
	}
	if parsed, ok := parsePlannedPortion("plan-portion:2026-12-01:dinner%20two:undo:9"); !ok || !parsed.Undo || parsed.Meal.Slot != "dinner two" || parsed.OriginalID != "plan-portion:2026-12-01:dinner%20two:serve:9" {
		t.Fatalf("valid planned undo parsed as %+v, %v", parsed, ok)
	}
	if key, ok := plannedBatchSource("cook-session:planned.2026-12-01.64696e6e6572.active"); !ok || key != (planning.MealSlotKey{Date: "2026-12-01", Slot: "dinner"}) {
		t.Fatalf("planned batch source=%+v, %v", key, ok)
	}
	for _, id := range []string{"legacy", "cook-session:planned.bad.64696e6e6572.active", "cook-session:planned.2026-12-01.zz.active", "cook-session:planned.2026-12-01..active"} {
		if _, ok := plannedBatchSource(id); ok {
			t.Errorf("plannedBatchSource(%q) unexpectedly accepted", id)
		}
	}
}
