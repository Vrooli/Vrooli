package recipe

import (
	"slices"
	"strings"
)

var recognizedMealSlots = []string{"breakfast", "lunch", "dinner", "snack"}

// MealSlotName recognizes the standard meal slots. User-defined slot names
// do not imply restrictions on a recipe's suggested meal times.
func MealSlotName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if slices.Contains(recognizedMealSlots, name) {
		return name
	}
	return ""
}

// NormalizeMealSlots returns the unique, canonical meal times for a revision.
func NormalizeMealSlots(values []string) ([]string, error) {
	if values == nil {
		return nil, nil
	}
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		slot := MealSlotName(value)
		if slot == "" {
			return nil, ErrInvalid{"meal_slots", "must use breakfast, lunch, dinner, or snack"}
		}
		seen[slot] = true
	}
	out := make([]string, 0, len(seen))
	for _, slot := range recognizedMealSlots {
		if seen[slot] {
			out = append(out, slot)
		}
	}
	return out, nil
}
