package planning

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

func applyDependentChoices(after *Draft, changes []SwapChange, choices []DependentChoice, affected, direct map[MealSlotKey]bool) ([]SwapChange, error) {
	bySlot := make(map[MealSlotKey]DependentChoice, len(choices))
	for _, choice := range choices {
		key := MealSlotKey{Date: choice.Date, Slot: choice.SlotName}
		if _, err := time.Parse(time.DateOnly, key.Date); err != nil || strings.TrimSpace(key.Slot) == "" {
			return nil, fmt.Errorf("a dependent meal requires a local date and slot name")
		}
		if _, duplicate := bySlot[key]; duplicate {
			return nil, fmt.Errorf("%s %s has more than one dependent meal choice", key.Date, key.Slot)
		}
		if !affected[key] || direct[key] {
			return nil, fmt.Errorf("%s %s is not a dependent leftover affected by this swap", key.Date, key.Slot)
		}
		if choice.LeaveUnresolved {
			if choice.ReplacementID != "" || choice.ReplacementName != "" || choice.ReplacementRevision != 0 {
				return nil, fmt.Errorf("%s %s cannot be unresolved and have a replacement recipe", key.Date, key.Slot)
			}
		} else if strings.TrimSpace(choice.ReplacementID) == "" || strings.TrimSpace(choice.ReplacementName) == "" || choice.ReplacementRevision <= 0 {
			return nil, fmt.Errorf("%s %s requires a pinned replacement recipe", key.Date, key.Slot)
		}
		bySlot[key] = choice
	}
	after.Unresolved = slices.DeleteFunc(slices.Clone(after.Unresolved), func(gap Unresolved) bool {
		_, chosen := bySlot[MealSlotKey{Date: gap.Date, Slot: slotName(gap.SlotName)}]
		return chosen
	})
	retained := after.Occurrences[:0]
	for _, occurrence := range after.Occurrences {
		key := occurrence.Key()
		if !affected[key] {
			retained = append(retained, occurrence)
			continue
		}
		if occurrence.Locked {
			return nil, fmt.Errorf("%s %s is locked and its leftover source cannot be changed", key.Date, key.Slot)
		}
		occurrence.LeftoverSourceDate, occurrence.LeftoverSourceSlot = "", ""
		if choice, chosen := bySlot[key]; chosen {
			changes = append(changes, replaceMeal(&occurrence, choice.ReplacementID, choice.ReplacementName, choice.ReplacementRevision))
			if choice.LeaveUnresolved {
				after.Unresolved = append(after.Unresolved, Unresolved{
					Date: key.Date, SlotName: key.Slot, Quantity: occurrence.Quantity, HouseholdQuantity: occurrence.HouseholdQuantity,
					Code: DependentLeftoverUnresolved, Message: "The planned leftovers are no longer available. Choose a meal for this slot.",
				})
				continue
			}
		}
		retained = append(retained, occurrence)
	}
	after.Occurrences = retained
	return changes, nil
}

// Follow links invalidated by the swap from the directly changed meals. Old
// invalid links outside this scope cannot make a slot eligible for a choice.
func dependentSwapScope(before, after Draft, changes []SwapChange) (affected, direct map[MealSlotKey]bool) {
	after.Occurrences = slices.Clone(after.Occurrences)
	invalid := UnlinkInvalidLeftovers(&after)
	invalidSlots := make(map[MealSlotKey]bool, len(invalid))
	for _, occurrence := range invalid {
		invalidSlots[occurrence.Key()] = true
	}
	beforeBySlot := make(map[MealSlotKey]Occurrence, len(before.Occurrences))
	for _, occurrence := range before.Occurrences {
		beforeBySlot[occurrence.Key()] = occurrence
	}
	consumers := make(map[MealSlotKey][]MealSlotKey)
	for _, occurrence := range before.Occurrences {
		key, sourceKey := occurrence.Key(), occurrence.LeftoverSource()
		source := beforeBySlot[sourceKey]
		if invalidSlots[key] && source.RecipeID != "" && source.RecipeID == occurrence.RecipeID && source.RecipeRevision == occurrence.RecipeRevision {
			consumers[sourceKey] = append(consumers[sourceKey], key)
		}
	}
	affected = make(map[MealSlotKey]bool)
	direct = make(map[MealSlotKey]bool, len(changes))
	pending := make([]MealSlotKey, 0, len(changes))
	for _, change := range changes {
		key := MealSlotKey{Date: change.Date, Slot: slotName(change.SlotName)}
		direct[key] = true
		affected[key] = invalidSlots[key]
		pending = append(pending, key)
	}
	for len(pending) > 0 {
		source := pending[0]
		pending = pending[1:]
		for _, consumer := range consumers[source] {
			if !affected[consumer] {
				affected[consumer] = true
				pending = append(pending, consumer)
			}
		}
	}
	return affected, direct
}
