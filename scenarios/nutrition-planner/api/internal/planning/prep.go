package planning

import (
	"fmt"

	"nutrition-planner/internal/decimalx"
)

// LeftoverWindowDays limits how far a plan offers to carry a prepared meal.
const LeftoverWindowDays = 3

type MealSlotKey struct{ Date, Slot string }

func (o Occurrence) Key() MealSlotKey { return MealSlotKey{o.Date, slotName(o.SlotName)} }

// PrepQuantity is the household portion count for cooking and shopping.
// Earlier plans have a single count that serves both purposes.
func (o Occurrence) PrepQuantity() string {
	if o.HouseholdQuantity != "" {
		return o.HouseholdQuantity
	}
	return o.Quantity
}

// SetHouseholdServings snapshots prep demand for a newly planned meal.
func (o *Occurrence) SetHouseholdServings(servings int32) error {
	if o.RecipeID == "" || servings < 2 {
		return nil
	}
	if o.Quantity == "" {
		o.Quantity = "1"
	}
	personal, err := positivePortions(o.Quantity)
	if err != nil {
		return fmt.Errorf("%s %s: %w", o.Date, o.Key().Slot, err)
	}
	amount, err := decimalx.Mul(personal, decimalx.KnownInt(int64(servings)))
	if err != nil {
		return err
	}
	o.HouseholdQuantity = amount.String()
	return nil
}

func ValidateHouseholdQuantities(occurrences []Occurrence) error {
	for _, meal := range occurrences {
		if meal.HouseholdQuantity == "" {
			continue
		}
		personal, personalErr := positivePortions(meal.Quantity)
		household, householdErr := positivePortions(meal.HouseholdQuantity)
		cmp, cmpErr := decimalx.Compare(household, personal)
		if personalErr != nil || householdErr != nil || cmpErr != nil || cmp < 0 || meal.RecipeID == "" {
			return fmt.Errorf("%s %s: household portions require a recipe and must cover the positive personal portion count", meal.Date, meal.Key().Slot)
		}
	}
	return nil
}

func (o Occurrence) LeftoverSource() MealSlotKey {
	return MealSlotKey{o.LeftoverSourceDate, o.LeftoverSourceSlot}
}

// BatchYields validates planned connections and totals the portions to cook at
// each source. Raw grocery demand belongs to the date on which food is cooked.
func BatchYields(occurrences []Occurrence) (map[MealSlotKey]decimalx.Decimal, error) {
	bySlot := make(map[MealSlotKey]Occurrence, len(occurrences))
	for _, occurrence := range occurrences {
		bySlot[occurrence.Key()] = occurrence
	}
	yields := make(map[MealSlotKey]decimalx.Decimal)
	for _, occurrence := range occurrences {
		key := occurrence.LeftoverSource()
		if key == (MealSlotKey{}) {
			continue
		}
		source, exists := bySlot[key]
		if !exists || key.Slot == "" || !withinLeftoverWindow(key.Date, occurrence.Date) ||
			source.LeftoverSource() != (MealSlotKey{}) || source.RecipeID == "" ||
			source.RecipeID != occurrence.RecipeID || source.RecipeRevision <= 0 || source.RecipeRevision != occurrence.RecipeRevision {
			return nil, fmt.Errorf("%s %s needs a matching fresh-cooked recipe within the previous %d days", occurrence.Date, occurrence.SlotName, LeftoverWindowDays)
		}
		portion, err := positivePortions(occurrence.PrepQuantity())
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", occurrence.Date, occurrence.SlotName, err)
		}
		total, ok := yields[key]
		if !ok {
			total, err = positivePortions(source.PrepQuantity())
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", source.Date, source.SlotName, err)
			}
		}
		yields[key], err = decimalx.Add(total, portion)
		if err != nil {
			return nil, err
		}
	}
	return yields, nil
}

func positivePortions(value string) (decimalx.Decimal, error) {
	amount, err := decimalx.Parse(value)
	if compare, compareErr := decimalx.Compare(amount, decimalx.KnownInt(0)); err != nil || compareErr != nil || compare <= 0 {
		return decimalx.Unknown, fmt.Errorf("a positive portion count is required")
	}
	return amount, nil
}

// MergeOccurrences applies the same whole-day replacement semantics as plan storage.
func MergeOccurrences(before, proposed Draft) []Occurrence {
	touched := make(map[string]bool, len(proposed.Occurrences)+len(proposed.Unresolved))
	for _, occurrence := range proposed.Occurrences {
		touched[occurrence.Date] = true
	}
	for _, unresolved := range proposed.Unresolved {
		touched[unresolved.Date] = true
	}
	out := append([]Occurrence(nil), proposed.Occurrences...)
	for _, occurrence := range before.Occurrences {
		if !touched[occurrence.Date] {
			out = append(out, occurrence)
		}
	}
	return out
}

// FreshCookingDemand moves leftover portions to the earlier source date so
// grocery ranges reflect when the ingredients are needed.
func FreshCookingDemand(occurrences []Occurrence) ([]Occurrence, error) {
	yields, err := BatchYields(occurrences)
	if err != nil {
		return nil, err
	}
	out := make([]Occurrence, 0, len(occurrences))
	for _, meal := range occurrences {
		if meal.LeftoverSource() != (MealSlotKey{}) {
			continue
		}
		if yield, ok := yields[meal.Key()]; ok {
			meal.HouseholdQuantity = yield.String()
		}
		out = append(out, meal)
	}
	return out, nil
}

// UnlinkInvalidLeftovers returns linked meals to fresh cooking when their
// source changes. A caller can describe those changes before saving.
func UnlinkInvalidLeftovers(draft *Draft) []Occurrence {
	bySlot := make(map[MealSlotKey]Occurrence, len(draft.Occurrences))
	for _, meal := range draft.Occurrences {
		bySlot[meal.Key()] = meal
	}
	var changed []Occurrence
	for i := range draft.Occurrences {
		meal := &draft.Occurrences[i]
		key := meal.LeftoverSource()
		if key == (MealSlotKey{}) {
			continue
		}
		source, exists := bySlot[key]
		if exists && source.RecipeID == meal.RecipeID && source.RecipeRevision == meal.RecipeRevision && source.LeftoverSource() == (MealSlotKey{}) {
			continue
		}
		meal.LeftoverSourceDate, meal.LeftoverSourceSlot = "", ""
		changed = append(changed, *meal)
	}
	return changed
}
