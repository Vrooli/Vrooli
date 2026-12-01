package planning

import (
	"testing"

	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
)

func TestWorkloadOverlapsIndependentTasksAndRespectsPhysicalMulticooker(t *testing.T) {
	tasks := []workTask{
		{label: "Pressure cook", active: 2, passive: 12, requires: []string{"pressure_cook"}},
		{label: "Slow cook", active: 2, passive: 10, requires: []string{"slow_cook"}},
		{label: "Chop", active: 3},
		{label: "Finish", active: 1, dependencies: []int{0, 2}},
	}
	device := profile.KitchenDevice{ID: "multicooker-1", Type: "multicooker", Count: 1, Capabilities: []string{"pressure_cook", "slow_cook"}}
	one, active, elapsed := scheduleTasks(tasks, equipmentResources([]profile.KitchenDevice{device}))
	if active != 8 || elapsed != 26 || one[1].Label != "Chop" || one[1].StartMinute != 2 || one[2].StartMinute != 14 {
		t.Fatalf("single unit should serialize its functions and overlap unrelated chopping: active=%d elapsed=%d tasks=%+v", active, elapsed, one)
	}
	device.Count = 2
	_, active, elapsed = scheduleTasks(tasks, equipmentResources([]profile.KitchenDevice{device}))
	if active != 8 || elapsed != 15 {
		t.Fatalf("two units should overlap passive work, got active=%d elapsed=%d", active, elapsed)
	}
}

func TestBatchWorkloadUsesPinnedPortionsAndComparableBaseline(t *testing.T) {
	active, passive, reheat := int32(8), int32(12), int32(3)
	method := recipe.Method{ID: "stove", Batchable: true, ReheatMinutes: &reheat, Steps: []recipe.MethodStep{{ID: "cook", Title: "Cook soup", ActiveMinutes: &active, PassiveMinutes: &passive, Equipment: []string{"stove"}}}}
	recipeKey := RecipeVersion{ID: "soup", Revision: 3}
	recipes := map[RecipeVersion]PrepRecipe{recipeKey: {Recipe: recipe.Recipe{CanonicalYield: "3", ServingUnit: "servings"}, Methods: []recipe.Method{method}}}
	start := Occurrence{Date: "2026-11-30", SlotName: "dinner", RecipeID: "soup", RecipeRevision: 3, RecipeName: "Soup", Quantity: "1"}
	lunch := Occurrence{Date: "2026-12-02", SlotName: "lunch", RecipeID: "soup", RecipeRevision: 3, RecipeName: "Soup", Quantity: "2"}
	draft := Draft{Occurrences: []Occurrence{lunch, start}}
	SuggestLeftovers(&draft, draft.Occurrences, recipes)
	if draft.Occurrences[1].LeftoverSource() != start.Key() {
		t.Fatalf("expected a link to the earlier compatible recipe: %+v", draft.Occurrences)
	}
	prep := BuildPrepWorkload(draft.Occurrences, recipes, nil, start.Date, lunch.Date)
	if prep.ActiveMinutes != 14 || prep.ElapsedMinutes != 26 || prep.SeparateActiveMinutes != 20 || prep.SavingsMinutes != 6 || prep.UnknownMeals != 0 {
		t.Fatalf("unexpected prep estimate: %+v", prep)
	}
	if prep.Days[0].Meals[0].BatchYield != "3" || prep.Days[1].Meals[0].LeftoverFrom.Date != start.Date {
		t.Fatalf("expected both sides of the plan link: %+v", prep.Days)
	}
	demand, err := FreshCookingDemand(draft.Occurrences)
	if err != nil || len(demand) != 1 || demand[0].Date != start.Date || demand[0].Quantity != "1" || demand[0].PrepQuantity() != "3" {
		t.Fatalf("fresh shopping demand=%+v err=%v", demand, err)
	}
	householdStart := start
	householdStart.HouseholdQuantity = "2"
	householdLunch := draft.Occurrences[1]
	householdLunch.HouseholdQuantity = "4"
	householdPlan := []Occurrence{householdStart, householdLunch}
	householdDemand, err := FreshCookingDemand(householdPlan)
	if err != nil || len(householdDemand) != 1 || householdDemand[0].Quantity != "1" || householdDemand[0].PrepQuantity() != "6" {
		t.Fatalf("household demand must keep one personal portion and shop for six at the source: %+v, err=%v", householdDemand, err)
	}
	householdPrep := BuildPrepWorkload(householdPlan, recipes, nil, start.Date, lunch.Date)
	if householdPrep.Days[0].Meals[0].BatchYield != "6" || householdPrep.Days[1].Meals[0].HouseholdPortions != "4" {
		t.Fatalf("household batch must carry both meal snapshots: %+v", householdPrep.Days)
	}
	consumerOnly := BuildPrepWorkload(draft.Occurrences, recipes, nil, lunch.Date, lunch.Date)
	if len(consumerOnly.Days) != 1 || consumerOnly.ActiveMinutes != 3 || consumerOnly.Days[0].Meals[0].LeftoverFrom.Date != start.Date {
		t.Fatalf("dependency crossing date filter was lost: %+v", consumerOnly)
	}
}

func TestLeftoversRejectInvalidAndReleaseWhenSourceChanges(t *testing.T) {
	source := Occurrence{Date: "2026-11-30", SlotName: "dinner", RecipeID: "soup", RecipeRevision: 4, Quantity: "1"}
	meal := Occurrence{Date: "2026-12-02", SlotName: "lunch", RecipeID: "soup", RecipeRevision: 4, Quantity: "1", LeftoverSourceDate: source.Date, LeftoverSourceSlot: source.SlotName}
	for _, invalid := range []Occurrence{
		{Date: "2026-12-04", SlotName: meal.SlotName, RecipeID: meal.RecipeID, RecipeRevision: meal.RecipeRevision, Quantity: "1", LeftoverSourceDate: source.Date, LeftoverSourceSlot: source.SlotName},
		{Date: meal.Date, SlotName: meal.SlotName, RecipeID: meal.RecipeID, RecipeRevision: 5, Quantity: "1", LeftoverSourceDate: source.Date, LeftoverSourceSlot: source.SlotName},
		{Date: meal.Date, SlotName: meal.SlotName, RecipeID: meal.RecipeID, RecipeRevision: meal.RecipeRevision, Quantity: "-1", LeftoverSourceDate: source.Date, LeftoverSourceSlot: source.SlotName},
	} {
		if _, err := BatchYields([]Occurrence{source, invalid}); err == nil {
			t.Fatalf("accepted invalid leftover %+v", invalid)
		}
	}
	swap, err := PreviewSwap(Draft{Occurrences: []Occurrence{source, meal}}, SwapRequest{Date: source.Date, SlotName: source.SlotName, ReplacementID: "tofu", ReplacementName: "Tofu", ReplacementRevision: 2})
	if err != nil || len(swap.LeftoverChanges) != 1 || !swap.LeftoverChanges[0].FreshCooking || swap.Draft.Occurrences[1].LeftoverSource() != (MealSlotKey{}) {
		t.Fatalf("source swap needs a reviewable fallback: %+v, %v", swap, err)
	}
}

func TestWorkloadKeepsUntimedMealsUnknown(t *testing.T) {
	meal := Occurrence{Date: "2026-11-30", SlotName: "dinner", RecipeID: "soup", RecipeRevision: 4, Quantity: "1"}
	active := int32(3)
	item := PrepRecipe{Recipe: recipe.Recipe{CanonicalYield: "2"}, Methods: []recipe.Method{{ID: "cook", Steps: []recipe.MethodStep{{ID: "step", ActiveMinutes: &active}}}}}
	work := BuildPrepWorkload([]Occurrence{meal}, map[RecipeVersion]PrepRecipe{meal.RecipeVersion(): item}, nil, meal.Date, meal.Date)
	if work.UnknownMeals != 1 || work.SeparateActiveMinutes != 0 || work.Days[0].Meals[0].Unknown == "" || len(work.Days[0].Tasks) != 0 {
		t.Fatalf("partial timing must surface as missing evidence: %+v", work)
	}
}
