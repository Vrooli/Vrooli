package planning

import (
	"slices"
	"strings"

	"nutrition-planner/internal/recipe"
)

type MealSlotAssessment struct {
	Allowed bool
	Code    string
	Message string
}

// AssessMealSlot applies editorial meal suitability to suggestions. A recipe
// without a label remains available, as do recipes for a custom slot.
func AssessMealSlot(mealSlots []string, slotName string) MealSlotAssessment {
	slot := recipe.MealSlotName(slotName)
	if len(mealSlots) == 0 {
		if slot == "" {
			return MealSlotAssessment{Allowed: true}
		}
		return MealSlotAssessment{true, "meal_slot_unclassified", "No suggested meal time is set for this recipe."}
	}
	if slices.Contains(mealSlots, slot) {
		return MealSlotAssessment{true, "meal_slot_match", "Suggested for " + slot + "."}
	}
	label := mealSlotsLabel(mealSlots)
	if slot == "" {
		return MealSlotAssessment{true, "meal_slots_declared", "Suggested for " + label + "."}
	}
	return MealSlotAssessment{false, "meal_slot_mismatch", "Suggested for " + label + ", so it is outside these " + slot + " suggestions."}
}

func mealSlotsLabel(values []string) string {
	if len(values) == 1 {
		return values[0]
	}
	return strings.Join(values[:len(values)-1], ", ") + " and " + values[len(values)-1]
}
