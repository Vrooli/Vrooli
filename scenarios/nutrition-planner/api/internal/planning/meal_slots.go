package planning

import (
	"slices"
	"strings"

	"nutrition-planner/internal/recipe"
)

const defaultSlotMismatchPenalty = 0.1

func SlotMismatchPenalty(frequency int) float64 {
	switch frequency {
	case 1: // Rarely: strong preference, never a restriction.
		return 0.3
	case 3: // Often: retain a small preference for the suggested slot.
		return 0.02
	default: // Sometimes is the default.
		return defaultSlotMismatchPenalty
	}
}

// MealSlotMismatchPenalty applies the strongest applicable directional pair
// preference when a recipe has more than one suggested meal time.
func MealSlotMismatchPenalty(mealSlots []string, target string, frequencies map[MealSlotPair]int) float64 {
	penalty := 0.0
	for _, suggested := range mealSlots {
		if recipe.MealSlotName(suggested) == recipe.MealSlotName(target) {
			continue
		}
		frequency := frequencies[MealSlotPair{SuggestedSlot: suggested, TargetSlot: target}]
		candidate := SlotMismatchPenalty(frequency)
		if penalty == 0 || candidate < penalty {
			penalty = candidate
		}
	}
	if penalty == 0 {
		return SlotMismatchPenalty(2)
	}
	return penalty
}

type MealSlotAssessment struct {
	Code    string
	Message string
}

// AssessMealSlot treats recipe meal slots as ranking suggestions. They never
// make an otherwise eligible recipe unavailable.
func AssessMealSlot(mealSlots []string, slotName string) MealSlotAssessment {
	slot := recipe.MealSlotName(slotName)
	if len(mealSlots) == 0 {
		if slot == "" {
			return MealSlotAssessment{}
		}
		return MealSlotAssessment{"meal_slot_unclassified", "No suggested meal time is set for this recipe."}
	}
	if slices.Contains(mealSlots, slot) {
		return MealSlotAssessment{"meal_slot_match", "Suggested for " + slot + "."}
	}
	label := mealSlotsLabel(mealSlots)
	if slot == "" {
		return MealSlotAssessment{"meal_slots_declared", "Suggested for " + label + "."}
	}
	return MealSlotAssessment{"meal_slot_mismatch", "Usually suggested for " + label + "; still available for " + slot + "."}
}

func mealSlotsLabel(values []string) string {
	if len(values) == 1 {
		return values[0]
	}
	return strings.Join(values[:len(values)-1], ", ") + " and " + values[len(values)-1]
}
