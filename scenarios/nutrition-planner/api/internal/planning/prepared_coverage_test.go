package planning

import (
	"reflect"
	"slices"
	"testing"

	"nutrition-planner/internal/decimalx"
)

func TestPreparedCoveragePrioritizesSourceAndPoolsOnlyMatchingMeasuredBatches(t *testing.T) {
	source, lunch, dinner := preparedMeals()
	batch1 := preparedBatch("b", source, "2.125", "2.125", "servings")
	batch2 := preparedBatch("a", source, "0.875", "0.875", "portion")
	wrongPin := preparedBatch("wrong-pin", source, "9", "9", "servings")
	wrongPin.Recipe.Revision++
	wrongSlot := preparedBatch("wrong-slot", source, "9", "9", "servings")
	wrongSlot.Source.Slot = "lunch"
	unlinked := preparedBatch("unlinked", source, "9", "9", "servings")
	unlinked.Source = MealSlotKey{}
	meals := []Occurrence{dinner, lunch, source}
	batches := []PreparedBatch{batch1, wrongPin, batch2, batch1, wrongSlot, unlinked}

	covers := ProjectPreparedCoverage(meals, batches, nil)
	if len(covers) != 1 {
		t.Fatalf("coverage = %+v", covers)
	}
	group := covers[0]
	if group.Source != source.Key() || group.Recipe != source.RecipeVersion() || !slices.Equal(group.BatchIDs, []string{"a", "b"}) ||
		group.Unit != "servings" || group.Planned.String() != "4.5" || group.Actual.String() != "3" ||
		group.Available.String() != "3" || group.Shortfall.String() != "1.5" {
		t.Fatalf("group = %+v", group)
	}
	requirePreparedReservation(t, group.Reservations[0], source.Key(), "2", "0", "2", "2", "0", PreparedCovered, false)
	requirePreparedReservation(t, group.Reservations[1], lunch.Key(), "2", "0", "2", "1", "1", PreparedPartial, false)
	requirePreparedReservation(t, group.Reservations[2], dinner.Key(), "0.5", "0", "0.5", "0", "0.5", PreparedShortfall, false)

	slices.Reverse(meals)
	slices.Reverse(batches)
	if reordered := ProjectPreparedCoverage(meals, batches, nil); !reflect.DeepEqual(covers, reordered) {
		t.Fatalf("input order changed allocation: %+v != %+v", covers, reordered)
	}
}

func TestPreparedCoverageUsesCurrentStockAndAttributesOnlyActiveExactIntake(t *testing.T) {
	source, lunch, _ := preparedMeals()
	meals := []Occurrence{source, lunch}
	first := preparedServing("first", "b", source.Key(), "1")
	second := preparedServing("second", "b", source.Key(), "1")
	before := ProjectPreparedCoverage(meals, []PreparedBatch{preparedBatch("b", source, "3", "1", "servings")}, []PreparedPortionEvent{second, first})[0]
	requirePreparedReservation(t, before.Reservations[0], source.Key(), "2", "2", "0", "0", "0", PreparedCovered, true)
	requirePreparedReservation(t, before.Reservations[1], lunch.Key(), "2", "0", "2", "1", "1", PreparedPartial, false)

	undo := preparedServing("undo-second", "b", source.Key(), "1")
	undo.Reverses = second.ID
	otherBatchUndo := preparedServing("wrong-undo", "another-batch", source.Key(), "1")
	otherBatchUndo.Reverses = first.ID
	after := ProjectPreparedCoverage(meals, []PreparedBatch{preparedBatch("b", source, "3", "2", "servings")},
		[]PreparedPortionEvent{undo, otherBatchUndo, second, first, undo})[0]
	requirePreparedReservation(t, after.Reservations[0], source.Key(), "2", "1", "1", "1", "0", PreparedCovered, true)
	requirePreparedReservation(t, after.Reservations[1], lunch.Key(), "2", "0", "2", "1", "1", PreparedPartial, false)

	// An unassigned debit is reflected in the stock snapshot and cannot be
	// attributed to the similarly named planned recipe or meal.
	unassigned := preparedServing("unassigned", "b", MealSlotKey{}, "1")
	withoutAttribution := ProjectPreparedCoverage(meals, []PreparedBatch{preparedBatch("b", source, "3", "2", "servings")}, []PreparedPortionEvent{unassigned})[0]
	requirePreparedReservation(t, withoutAttribution.Reservations[0], source.Key(), "2", "0", "2", "2", "0", PreparedCovered, false)
	requirePreparedReservation(t, withoutAttribution.Reservations[1], lunch.Key(), "2", "0", "2", "0", "2", PreparedShortfall, false)
}

func TestPreparedCoverageKeepsUnmeasuredPortionsUnknown(t *testing.T) {
	source, lunch, _ := preparedMeals()
	meals := []Occurrence{source, lunch}
	measured := preparedBatch("servings", source, "2.5", "2.5", "servings")
	mass := preparedBatch("mass", source, "300", "300", "g")
	for _, tc := range []struct {
		name           string
		batches        []PreparedBatch
		sourceReserved string
		sourceState    PreparedCoverageState
		lunchReserved  string
	}{
		{"no measurement", nil, "unknown", PreparedUnknown, "unknown"},
		{"unsupported basis", []PreparedBatch{mass}, "unknown", PreparedUnknown, "unknown"},
		{"compatible subtotal", []PreparedBatch{measured, mass}, "2", PreparedCovered, "0.5"},
		{"conflicting duplicate", []PreparedBatch{measured, preparedBatch(measured.ID, source, "9", "9", "servings")}, "unknown", PreparedUnknown, "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			group := ProjectPreparedCoverage(meals, tc.batches, nil)[0]
			if !group.Actual.IsUnknown() || !group.Available.IsUnknown() || !group.Shortfall.IsUnknown() {
				t.Fatalf("unknown basis must stay unknown: %+v", group)
			}
			if group.Reservations[0].Reserved.String() != tc.sourceReserved || group.Reservations[0].State != tc.sourceState {
				t.Fatalf("source reservation = %+v", group.Reservations[0])
			}
			requirePreparedReservation(t, group.Reservations[1], lunch.Key(), "2", "0", "2", tc.lunchReserved, "unknown", PreparedUnknown, false)
		})
	}
}

func TestPreparedRepairReducesOnlyReviewedMealAndRetainsResidualAfterUndo(t *testing.T) {
	source, lunch, dinner := preparedMeals()
	existingGap := Unresolved{Date: lunch.Date, SlotName: "lunch", Code: "missing_rule", Message: "Review evidence", CandidateIDs: []string{"a", "b"}}
	draft := Draft{Occurrences: []Occurrence{source, lunch, dinner}, Unresolved: []Unresolved{existingGap}, InputReferences: []string{"recipe:soup:4"}}
	stock := []PreparedBatch{preparedBatch("b", source, "3", "3", "servings")}
	group := ProjectPreparedCoverage(draft.Occurrences, stock, nil)[0]
	repaired, err := PreviewPreparedRepair(draft, group, PreparedRepairChoice{Meal: lunch.Key(), Action: PreparedRepairReduce})
	if err != nil {
		t.Fatal(err)
	}
	kept := repaired.Occurrences[1]
	if kept.PrepQuantity() != "1" || kept.Quantity != "1" || kept.LeftoverSource() != source.Key() || kept.RecipeVersion() != lunch.RecipeVersion() ||
		repaired.Occurrences[0] != source || repaired.Occurrences[2] != dinner || draft.Occurrences[1] != lunch ||
		!slices.Equal(repaired.InputReferences, draft.InputReferences) {
		t.Fatalf("resized occurrence = %+v, draft = %+v", kept, repaired)
	}
	if len(repaired.Unresolved) != 2 {
		t.Fatalf("gaps = %+v", repaired.Unresolved)
	}
	gap := repaired.Unresolved[1]
	if !reflect.DeepEqual(repaired.Unresolved[0], existingGap) ||
		gap.Code != PreparedShortfallGap || gap.Quantity != "0.5" || gap.HouseholdQuantity != "1" {
		t.Fatalf("gaps = %+v", repaired.Unresolved)
	}
	first := preparedServing("first", "b", source.Key(), "1")
	second := preparedServing("second", "b", source.Key(), "1")
	undo := preparedServing("undo-second", "b", source.Key(), "1")
	undo.Reverses = second.ID
	next := ProjectPreparedCoverage(repaired.Occurrences, []PreparedBatch{preparedBatch("b", source, "3", "2", "servings")}, []PreparedPortionEvent{first, second, undo})[0]
	requirePreparedReservation(t, next.Reservations[1], lunch.Key(), "1", "0", "1", "1", "0", PreparedCovered, false)
	if repaired.Unresolved[1].HouseholdQuantity != "1" {
		t.Fatalf("stock correction changed the saved repair: %+v", repaired.Unresolved)
	}
}

func TestPreparedRepairKeepsPersonalPortionsWhenOnlyHouseholdIsShort(t *testing.T) {
	source, lunch, _ := preparedMeals()
	lunch.Quantity, lunch.HouseholdQuantity = "1", "3"
	draft := Draft{
		Occurrences: []Occurrence{source, lunch},
		Unresolved: []Unresolved{
			{Date: lunch.Date, SlotName: "lunch", Code: PreparedShortfallGap, Message: "Existing explanation",
				Quantity: "0.5", HouseholdQuantity: "0.5", CandidateIDs: []string{"a"}},
		},
	}
	stock := []PreparedBatch{preparedBatch("b", source, "4", "4", "servings")}
	coverage := ProjectPreparedCoverage(draft.Occurrences, stock, nil)[0]
	next, err := PreviewPreparedRepair(draft, coverage, PreparedRepairChoice{Meal: lunch.Key(), Action: PreparedRepairReduce})
	if err != nil {
		t.Fatal(err)
	}
	meal, gap := next.Occurrences[1], next.Unresolved[0]
	if meal.Quantity != "1" || meal.HouseholdQuantity != "2" || gap.Quantity != "0.5" || gap.HouseholdQuantity != "1.5" ||
		gap.Message != "Existing explanation" || !slices.Equal(gap.CandidateIDs, []string{"a"}) || draft.Unresolved[0].HouseholdQuantity != "0.5" {
		t.Fatalf("repair failed to retain quantity semantics and gap metadata: meal=%+v gap=%+v", meal, gap)
	}
	if equalPlanGap(draft.Unresolved[0], gap) {
		t.Fatal("a change in unresolved household quantity must count as a plan change")
	}
}

func TestPreparedRepairReplacementUnresolvedAndProtectedSlots(t *testing.T) {
	source, lunch, dinner := preparedMeals()
	draft := Draft{Occurrences: []Occurrence{source, lunch, dinner}}
	stock := []PreparedBatch{preparedBatch("b", source, "3", "3", "servings")}
	coverage := ProjectPreparedCoverage(draft.Occurrences, stock, nil)[0]
	replacement := RecipeVersion{"stew", 7}
	replace := PreparedRepairChoice{Meal: lunch.Key(), Action: PreparedRepairReplace, Replacement: replacement, ReplacementName: "Stew"}
	unresolve := PreparedRepairChoice{Meal: lunch.Key(), Action: PreparedRepairUnresolved}
	changed, err := PreviewPreparedRepair(draft, coverage, replace)
	if err != nil {
		t.Fatal(err)
	}
	meal := changed.Occurrences[1]
	if meal.RecipeVersion() != replacement || meal.RecipeName != "Stew" || meal.LeftoverSource() != (MealSlotKey{}) ||
		meal.Mode != lunch.Mode || meal.Quantity != lunch.Quantity || meal.HouseholdQuantity != lunch.HouseholdQuantity {
		t.Fatalf("replacement = %+v", meal)
	}
	changed, err = PreviewPreparedRepair(draft, coverage, unresolve)
	if err != nil || !slices.Equal(changed.Occurrences, []Occurrence{source, dinner}) || len(changed.Unresolved) != 1 ||
		changed.Unresolved[0].Quantity != lunch.Quantity || changed.Unresolved[0].HouseholdQuantity != lunch.HouseholdQuantity {
		t.Fatalf("unresolved draft = %+v, err = %v", changed, err)
	}

	locked := draft
	locked.Occurrences = slices.Clone(draft.Occurrences)
	locked.Occurrences[1].Locked = true
	if _, err := PreviewPreparedRepair(locked, coverage, unresolve); err == nil {
		t.Fatal("stale review allowed changing a locked meal")
	}
	recordedStock := []PreparedBatch{preparedBatch("b", source, "3", "2.5", "servings")}
	recordedIntake := []PreparedPortionEvent{preparedServing("lunch", "b", lunch.Key(), "0.5")}
	recorded := ProjectPreparedCoverage(draft.Occurrences, recordedStock, recordedIntake)[0]
	if _, err := PreviewPreparedRepair(draft, recorded, unresolve); err == nil {
		t.Fatal("repair allowed changing a recorded meal")
	}
	if _, err := PreviewPreparedRepair(draft, coverage, PreparedRepairChoice{Meal: dinner.Key(), Action: PreparedRepairReduce}); err == nil {
		t.Fatal("repair reduced a meal to zero portions")
	}
}

func preparedMeals() (source, lunch, dinner Occurrence) {
	source = Occurrence{Date: "2026-11-30", SlotName: "dinner", RecipeID: "soup", RecipeRevision: 4, Quantity: "2"}
	lunch = Occurrence{Date: "2026-12-01", SlotName: "lunch", Mode: "fixed", RecipeID: source.RecipeID, RecipeRevision: source.RecipeRevision,
		Quantity: "1.5", HouseholdQuantity: "2", LeftoverSourceDate: source.Date, LeftoverSourceSlot: source.SlotName}
	dinner = lunch
	dinner.SlotName, dinner.Quantity, dinner.HouseholdQuantity = "dinner", "0.5", ""
	return source, lunch, dinner
}

func preparedBatch(id string, source Occurrence, yield, available, unit string) PreparedBatch {
	return PreparedBatch{ID: id, Source: source.Key(), Recipe: source.RecipeVersion(), Yield: preparedDecimal(yield), Available: preparedDecimal(available), Unit: unit}
}

func preparedServing(id, batch string, meal MealSlotKey, amount string) PreparedPortionEvent {
	return PreparedPortionEvent{ID: id, BatchID: batch, Meal: meal, Amount: preparedDecimal(amount)}
}

func preparedDecimal(amount string) decimalx.Decimal {
	value, err := decimalx.Parse(amount)
	if err != nil {
		panic(err)
	}
	return value
}

func requirePreparedReservation(t *testing.T, reservation PreparedReservation, meal MealSlotKey, requested, consumed, outstanding, reserved, shortfall string, state PreparedCoverageState, recorded bool) {
	t.Helper()
	if reservation.Meal != meal || reservation.Requested.String() != requested || reservation.Consumed.String() != consumed ||
		reservation.Outstanding.String() != outstanding || reservation.Reserved.String() != reserved || reservation.Shortfall.String() != shortfall ||
		reservation.State != state || reservation.Recorded != recorded {
		t.Fatalf("reservation for %+v = %+v, wanted requested=%s consumed=%s outstanding=%s reserved=%s shortfall=%s state=%s recorded=%t",
			meal, reservation, requested, consumed, outstanding, reserved, shortfall, state, recorded)
	}
}
