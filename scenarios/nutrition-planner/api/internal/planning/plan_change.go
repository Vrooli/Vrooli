package planning

import (
	"cmp"
	"errors"
	"slices"
)

type planChange struct {
	changed  []MealSlotKey
	affected []MealSlotKey
	after    map[MealSlotKey]Occurrence
}

// ChangedUndoScope reports the persisted swap scope, including the sources of
// changed leftover demand. The proposed draft uses ordinary day replacement.
func ChangedUndoScope(before, proposed Draft) ([]MealSlotKey, error) {
	after, err := mergePlanRange(before, proposed)
	if err != nil {
		return nil, err
	}
	change, err := describePlanChange(before, after)
	return change.affected, err
}

func touchedPlanDates(draft Draft) map[string]struct{} {
	touched := make(map[string]struct{}, len(draft.Occurrences)+len(draft.Unresolved))
	for _, occurrence := range draft.Occurrences {
		touched[occurrence.Date] = struct{}{}
	}
	for _, gap := range draft.Unresolved {
		touched[gap.Date] = struct{}{}
	}
	return touched
}

func mergePlanRange(before, proposed Draft) (Draft, error) {
	touched := touchedPlanDates(proposed)
	if len(touched) == 0 {
		return Draft{}, errors.New("plan draft must include an occurrence or an unresolved date")
	}
	after := proposed
	after.Occurrences = MergeOccurrences(before, proposed)
	after.Unresolved = make([]Unresolved, 0, len(proposed.Unresolved)+len(before.Unresolved))
	after.Unresolved = append(after.Unresolved, proposed.Unresolved...)
	for _, gap := range before.Unresolved {
		if _, replaced := touched[gap.Date]; !replaced {
			after.Unresolved = append(after.Unresolved, gap)
		}
	}
	for i := range after.Unresolved {
		after.Unresolved[i].CandidateIDs = slices.Clone(after.Unresolved[i].CandidateIDs)
	}
	canonicalizeDraft(&after)
	return after, nil
}

func describePlanChange(before, after Draft) (planChange, error) {
	if _, err := BatchYields(after.Occurrences); err != nil {
		return planChange{}, err
	}
	prior := indexPlanSlots(before)
	next := indexPlanSlots(after)
	if len(next.meals) != len(after.Occurrences) {
		return planChange{}, errors.New("plan draft contains more than one occurrence for a slot")
	}
	changed := make(map[MealSlotKey]struct{})
	markPlanSlotChanges(prior, next, changed)
	markPlanSlotChanges(next, prior, changed)
	affected := make(map[MealSlotKey]struct{}, len(changed))
	for key := range changed {
		affected[key] = struct{}{}
		left, right := prior.meals[key], next.meals[key]
		from, to := left.LeftoverSource(), right.LeftoverSource()
		if from == to && left.PrepQuantity() == right.PrepQuantity() {
			continue
		}
		for _, source := range []MealSlotKey{from, to} {
			if source != (MealSlotKey{}) {
				affected[source] = struct{}{}
			}
		}
	}
	return planChange{sortedPlanSlots(changed), sortedPlanSlots(affected), next.meals}, nil
}

type indexedPlanSlots struct {
	meals map[MealSlotKey]Occurrence
	gaps  map[MealSlotKey][]Unresolved
}

func indexPlanSlots(draft Draft) indexedPlanSlots {
	index := indexedPlanSlots{make(map[MealSlotKey]Occurrence, len(draft.Occurrences)), make(map[MealSlotKey][]Unresolved)}
	for _, occurrence := range draft.Occurrences {
		index.meals[occurrence.Key()] = occurrence
	}
	for _, gap := range draft.Unresolved {
		key := planGapKey(gap)
		index.gaps[key] = append(index.gaps[key], gap)
	}
	return index
}

func planGapKey(gap Unresolved) MealSlotKey {
	return MealSlotKey{gap.Date, slotName(gap.SlotName)}
}

func markPlanSlotChanges(a, b indexedPlanSlots, changed map[MealSlotKey]struct{}) {
	for key, occurrence := range a.meals {
		if other, ok := b.meals[key]; !ok || occurrence != other {
			changed[key] = struct{}{}
		}
	}
	for key, gaps := range a.gaps {
		if !slices.EqualFunc(gaps, b.gaps[key], equalPlanGap) {
			changed[key] = struct{}{}
		}
	}
}

func equalPlanGap(a, b Unresolved) bool {
	return a.Date == b.Date && a.SlotName == b.SlotName && a.Code == b.Code &&
		a.Message == b.Message && a.Quantity == b.Quantity && a.HouseholdQuantity == b.HouseholdQuantity &&
		slices.Equal(a.CandidateIDs, b.CandidateIDs)
}

func sortedPlanSlots(keys map[MealSlotKey]struct{}) []MealSlotKey {
	slots := make([]MealSlotKey, 0, len(keys))
	for key := range keys {
		slots = append(slots, key)
	}
	slices.SortFunc(slots, func(a, b MealSlotKey) int {
		return cmp.Or(cmp.Compare(a.Date, b.Date), cmp.Compare(a.Slot, b.Slot))
	})
	return slots
}
