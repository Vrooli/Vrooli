package planning

import internal "nutrition-planner/internal/planning"

func savedGenerationSelections(saved internal.Draft, slots []internal.Slot) map[internal.MealSlotKey]internal.Occurrence {
	bySlot := make(map[internal.MealSlotKey]internal.Occurrence, len(saved.Occurrences))
	for _, occurrence := range saved.Occurrences {
		bySlot[occurrence.Key()] = occurrence
	}
	retained := make(map[internal.MealSlotKey]internal.Occurrence)
	for i := range slots {
		slot := &slots[i]
		key := internal.Occurrence{Date: slot.Date, SlotName: slot.SlotName}.Key()
		previous, exists := bySlot[key]
		if !exists || previous.RecipeID == "" || slot.Mode == "open" || slot.Mode == "social" {
			continue
		}
		if !previous.Locked && (!previous.WasSelected() || slot.Locked) {
			continue
		}
		if slot.Mode == "" {
			slot.Mode = previous.Mode
		}
		if slot.Quantity == "" {
			slot.Quantity = previous.Quantity
		}
		slot.RecipeID = previous.RecipeID
		slot.Locked = previous.Locked
		slot.RetainSelection = previous.WasSelected()
		retained[key] = previous
	}
	return retained
}
