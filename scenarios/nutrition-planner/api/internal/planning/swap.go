package planning

import (
	"fmt"
	"slices"
	"strings"
)

type SwapRequest struct {
	Date                  string
	SlotName              string
	ReplacementID         string
	ReplacementRevision   int64
	ReplacementName       string
	ReplaceMatchingFuture bool
	UnlockSelected        bool
	DependentChoices      []DependentChoice
}

// DependentChoice either assigns a pinned recipe or leaves an affected leftover slot unresolved.
type DependentChoice struct {
	Date                string
	SlotName            string
	ReplacementID       string
	ReplacementRevision int64
	ReplacementName     string
	LeaveUnresolved     bool
}

const DependentLeftoverUnresolved = "dependent_leftover_unresolved"

type SwapChange struct {
	Date             string `json:"date"`
	SlotName         string `json:"slotName"`
	BeforeID         string `json:"beforeId"`
	BeforeRevision   int64  `json:"beforeRevision"`
	BeforeName       string `json:"beforeName"`
	AfterID          string `json:"afterId"`
	AfterName        string `json:"afterName"`
	BeforeUnresolved bool   `json:"beforeUnresolved,omitempty"`
	AfterUnresolved  bool   `json:"afterUnresolved,omitempty"`
}

type SwapPreview struct {
	Draft                Draft                 `json:"draft"`
	Changes              []SwapChange          `json:"changes"`
	RelatedOccurrences   []RelatedOccurrence   `json:"relatedOccurrences,omitempty"`
	PreparedBatchImpacts []PreparedBatchImpact `json:"preparedBatchImpacts,omitempty"`
	LeftoverChanges      []LeftoverChange      `json:"leftoverChanges,omitempty"`
}

type LeftoverChange struct {
	Meal         PrepSlot `json:"meal"`
	FormerSource PrepSlot `json:"formerSource"`
	FreshCooking bool     `json:"freshCooking"`
	Disposition  string   `json:"disposition,omitempty"`
	Quantity     string   `json:"quantity,omitempty"`
	Locked       bool     `json:"locked,omitempty"`
	Repairable   bool     `json:"repairable"`
}

// RelatedOccurrence identifies a later use of the meal being replaced. It is
// a review dependency only; the planner does not infer or edit a batch/leftover
// relationship from two matching recipe IDs.
type RelatedOccurrence struct {
	Date           string `json:"date"`
	SlotName       string `json:"slotName"`
	RecipeRevision int64  `json:"recipeRevision"`
	RecipeName     string `json:"recipeName"`
	Locked         bool   `json:"locked"`
}

// PreparedBatchImpact reports actual available portions associated with a
// recipe removed by a swap. It is review context only; plans never allocate
// or consume batch portions implicitly.
type PreparedBatchImpact struct {
	BatchID        string `json:"batchId"`
	RecipeID       string `json:"recipeId"`
	RecipeName     string `json:"recipeName"`
	RecipeRevision int64  `json:"recipeRevision"`
	Available      string `json:"available"`
	Unit           string `json:"unit"`
}

const manualSwapReason = "Manually swapped in the selected scope"

// WasSelected recognizes explicit user choices saved by the current and earlier app.
func (o Occurrence) WasSelected() bool {
	if o.RecipeID == "" {
		return false
	}
	if o.UserSelected || o.Reason == manualSwapReason {
		return true
	}
	if o.Mode != "fixed" {
		return false
	}
	// Earlier Explore releases recorded their first eligibility reason on
	// manually filled slots. Keep those choices when opening existing plans.
	for _, prefix := range []string{
		"No setup rules are saved yet;",
		"No excluded food group is declared",
		"Recipe evidence declares this allergen absent",
		"This complete preparation method meets",
		"No conflict was found between",
	} {
		if strings.HasPrefix(o.Reason, prefix) {
			return true
		}
	}
	return false
}

func PreviewSwap(draft Draft, request SwapRequest) (SwapPreview, error) {
	if request.Date == "" {
		return SwapPreview{}, fmt.Errorf("date is required")
	}
	if request.SlotName == "" {
		return SwapPreview{}, fmt.Errorf("slot name is required")
	}
	if request.ReplacementID == "" || request.ReplacementName == "" {
		return SwapPreview{}, fmt.Errorf("replacement recipe is required")
	}
	if request.UnlockSelected && request.ReplaceMatchingFuture {
		return SwapPreview{}, fmt.Errorf("unlocking can only replace the selected meal")
	}
	if request.UnlockSelected && len(request.DependentChoices) > 0 {
		return SwapPreview{}, fmt.Errorf("unlocking and resolving dependent meals require separate reviews")
	}
	out := draft
	out.Occurrences = append([]Occurrence(nil), draft.Occurrences...)
	changes := make([]SwapChange, 0, 1)
	found := false
	var replacedRecipeID string
	for i := range out.Occurrences {
		occurrence := &out.Occurrences[i]
		if occurrence.SlotName != request.SlotName || occurrence.Date < request.Date || (!request.ReplaceMatchingFuture && occurrence.Date != request.Date) {
			continue
		}
		if request.ReplaceMatchingFuture && occurrence.Date != request.Date && occurrence.RecipeID != draftOccurrence(draft, request.Date, request.SlotName).RecipeID {
			continue
		}
		if occurrence.Date == request.Date {
			if occurrence.RecipeID == request.ReplacementID && occurrence.RecipeRevision == request.ReplacementRevision {
				return SwapPreview{}, fmt.Errorf("this meal and recipe revision are already planned in the selected slot")
			}
			found = true
			replacedRecipeID = occurrence.RecipeID
		}
		if request.UnlockSelected && !occurrence.Locked {
			return SwapPreview{}, fmt.Errorf("the selected meal is already unlocked")
		}
		if occurrence.Locked && !request.UnlockSelected {
			return SwapPreview{}, fmt.Errorf("%s is locked and cannot be swapped", occurrence.Date)
		}
		changes = append(changes, replaceMeal(occurrence, request.ReplacementID, request.ReplacementName, request.ReplacementRevision))
	}
	if !found {
		return SwapPreview{}, fmt.Errorf("no planned occurrence for %s", request.Date)
	}
	affected, directlyReplaced := dependentSwapScope(draft, out, changes)
	if request.UnlockSelected {
		target := MealSlotKey{Date: request.Date, Slot: request.SlotName}
		if len(changes) != 1 {
			return SwapPreview{}, fmt.Errorf("unlocking requires exactly one selected meal")
		}
		for _, occurrence := range draft.Occurrences {
			if occurrence.LeftoverSource() == target {
				return SwapPreview{}, fmt.Errorf("review dependent leftover meals before unlocking and replacing their source")
			}
		}
		for i := range out.Occurrences {
			meal := &out.Occurrences[i]
			if meal.Key() == target {
				meal.LeftoverSourceDate, meal.LeftoverSourceSlot = "", ""
			}
		}
		out.Unresolved = slices.DeleteFunc(slices.Clone(draft.Unresolved), func(gap Unresolved) bool {
			return gap.Date == target.Date && gap.SlotName == target.Slot &&
				(gap.Code == "locked_recipe_ineligible" || gap.Code == "selected_recipe_ineligible")
		})
	} else if len(request.DependentChoices) == 0 {
		UnlinkInvalidLeftovers(&out)
	} else {
		var err error
		changes, err = applyDependentChoices(&out, changes, request.DependentChoices, affected, directlyReplaced)
		if err != nil {
			return SwapPreview{}, err
		}
	}
	afterBySlot := make(map[MealSlotKey]Occurrence, len(out.Occurrences))
	for _, occurrence := range out.Occurrences {
		afterBySlot[occurrence.Key()] = occurrence
	}
	leftoverChanges := make([]LeftoverChange, 0)
	for _, before := range draft.Occurrences {
		source := before.LeftoverSource()
		after, exists := afterBySlot[before.Key()]
		if source == (MealSlotKey{}) || after.LeftoverSource() == source {
			continue
		}
		change := LeftoverChange{
			Meal:         PrepSlot{before.Date, before.Key().Slot},
			FormerSource: PrepSlot{source.Date, source.Slot},
			FreshCooking: exists && after.RecipeID == before.RecipeID && after.RecipeRevision == before.RecipeRevision,
			Quantity:     before.HouseholdQuantity, Locked: before.Locked,
			Repairable: !request.UnlockSelected && affected[before.Key()] && !directlyReplaced[before.Key()] && !before.Locked,
		}
		if change.Quantity == "" {
			change.Quantity = before.Quantity
		}
		if !exists {
			change.Disposition = "unresolved"
		} else if !change.FreshCooking {
			change.Disposition = "replacement"
		}
		leftoverChanges = append(leftoverChanges, change)
	}
	related := make([]RelatedOccurrence, 0)
	if replacedRecipeID != "" && !request.ReplaceMatchingFuture {
		for _, occurrence := range draft.Occurrences {
			if occurrence.Date <= request.Date || occurrence.RecipeID != replacedRecipeID || occurrence.RecipeID == request.ReplacementID {
				continue
			}
			if after, exists := afterBySlot[occurrence.Key()]; !exists || after.RecipeID != occurrence.RecipeID || after.RecipeRevision != occurrence.RecipeRevision {
				continue
			}
			related = append(related, RelatedOccurrence{Date: occurrence.Date, SlotName: occurrence.SlotName, RecipeRevision: occurrence.RecipeRevision, RecipeName: occurrence.RecipeName, Locked: occurrence.Locked})
		}
	}
	return SwapPreview{Draft: out, Changes: changes, RelatedOccurrences: related, LeftoverChanges: leftoverChanges}, nil
}

func replaceMeal(occurrence *Occurrence, recipeID, recipeName string, revision int64) SwapChange {
	change := SwapChange{
		Date: occurrence.Date, SlotName: occurrence.SlotName,
		BeforeID: occurrence.RecipeID, BeforeRevision: occurrence.RecipeRevision, BeforeName: occurrence.RecipeName,
		AfterID: recipeID, AfterName: recipeName,
	}
	occurrence.RecipeID = recipeID
	occurrence.RecipeRevision = revision
	occurrence.RecipeName = recipeName
	occurrence.Reason = manualSwapReason
	occurrence.UserSelected = true
	occurrence.Locked = false
	return change
}

func draftOccurrence(draft Draft, date, slotName string) Occurrence {
	for _, occurrence := range draft.Occurrences {
		if occurrence.Date == date && occurrence.SlotName == slotName {
			return occurrence
		}
	}
	return Occurrence{}
}
