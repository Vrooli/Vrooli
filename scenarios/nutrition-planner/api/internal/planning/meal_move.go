package planning

import (
	"errors"
	"fmt"
	"slices"
)

type MealMove struct {
	Source      MealSlotKey
	Destination MealSlotKey
	Action      string
}

const (
	MoveToOpenSlot = "move"
	SwapMeals      = "swap"
	ReplaceMeal    = "replace"
)

// PreviewMealMove relocates the saved assignments as a unit, including their
// recipe pins and portion counts. Leftover links follow their cooking source.
func PreviewMealMove(saved Draft, move MealMove) (Draft, []MealSlotKey, error) {
	if move.Source == move.Destination {
		return Draft{}, nil, errors.New("choose a different destination")
	}
	before := indexPlanSlots(saved)
	source := before.meals[move.Source]
	destination := before.meals[move.Destination]
	if source.RecipeID == "" || source.RecipeRevision <= 0 {
		return Draft{}, nil, errors.New("the source needs a saved recipe revision")
	}
	if source.Locked || destination.Locked {
		return Draft{}, nil, errors.New("a meal is locked; unlock it before moving meals")
	}
	if len(before.gaps[move.Source])+len(before.gaps[move.Destination]) > 0 {
		return Draft{}, nil, errors.New("resolve the meal warnings before moving these meals")
	}
	occupied := destination.RecipeID != ""
	switch move.Action {
	case MoveToOpenSlot:
		if occupied {
			return Draft{}, nil, errors.New("the destination is occupied; choose to swap meals or replace the destination")
		}
	case SwapMeals:
		if !occupied || destination.RecipeRevision <= 0 {
			return Draft{}, nil, errors.New("swapping requires a saved recipe revision at the destination")
		}
	case ReplaceMeal:
		if !occupied {
			return Draft{}, nil, errors.New("choose Move for an open destination")
		}
	default:
		return Draft{}, nil, errors.New("choose how the meal should move")
	}
	position := func(meal Occurrence, slot MealSlotKey) Occurrence {
		meal.Date, meal.SlotName = slot.Date, slot.Slot
		return meal
	}
	proposed := saved
	proposed.Occurrences = make([]Occurrence, 0, len(saved.Occurrences)+1)
	for _, meal := range saved.Occurrences {
		if meal.Key() == move.Source || meal.Key() == move.Destination {
			continue
		}
		proposed.Occurrences = append(proposed.Occurrences, meal)
	}
	proposed.Occurrences = append(proposed.Occurrences, position(source, move.Destination))
	if move.Action == SwapMeals {
		proposed.Occurrences = append(proposed.Occurrences, position(destination, move.Source))
	} else {
		// Keep the original slot available and represent its date explicitly
		// even when it was the day's only saved meal.
		proposed.Occurrences = append(proposed.Occurrences, position(Occurrence{
			Mode: "open", Quantity: source.Quantity, Reason: "Meal moved to another slot",
		}, move.Source))
	}
	for i, meal := range proposed.Occurrences {
		link := meal.LeftoverSource()
		next := link
		switch link {
		case move.Source:
			next = move.Destination
		case move.Destination:
			if move.Action != SwapMeals {
				return Draft{}, nil, errors.New("the destination supplies leftover meals; swap meals or choose a different destination")
			}
			next = move.Source
		}
		if next != link {
			if meal.Locked {
				return Draft{}, nil, errors.New("the move would change the cooking source of a locked leftover meal")
			}
			proposed.Occurrences[i].LeftoverSourceDate = next.Date
			proposed.Occurrences[i].LeftoverSourceSlot = next.Slot
		}
	}
	canonicalizeDraft(&proposed)
	change, err := describePlanChange(saved, proposed)
	if err != nil {
		return Draft{}, nil, fmt.Errorf("the move cannot preserve the planned leftovers: %w", err)
	}
	if len(change.changed) == 0 {
		return Draft{}, nil, errors.New("these meals already have the same assignments")
	}
	return proposed, slices.Clone(change.changed), nil
}
