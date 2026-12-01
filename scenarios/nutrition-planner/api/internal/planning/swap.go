package planning

import (
	"fmt"
	"strings"
)

type SwapRequest struct {
	Date                  string
	SlotName              string
	ReplacementID         string
	ReplacementRevision   int64
	ReplacementName       string
	ReplaceMatchingFuture bool
}

type SwapChange struct {
	Date           string `json:"date"`
	SlotName       string `json:"slotName"`
	BeforeID       string `json:"beforeId"`
	BeforeRevision int64  `json:"beforeRevision"`
	BeforeName     string `json:"beforeName"`
	AfterID        string `json:"afterId"`
	AfterName      string `json:"afterName"`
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
		if occurrence.Locked {
			return SwapPreview{}, fmt.Errorf("%s is locked and cannot be swapped", occurrence.Date)
		}
		changes = append(changes, SwapChange{Date: occurrence.Date, SlotName: occurrence.SlotName, BeforeID: occurrence.RecipeID, BeforeRevision: occurrence.RecipeRevision, BeforeName: occurrence.RecipeName, AfterID: request.ReplacementID, AfterName: request.ReplacementName})
		occurrence.RecipeID = request.ReplacementID
		occurrence.RecipeRevision = request.ReplacementRevision
		occurrence.RecipeName = request.ReplacementName
		occurrence.Reason = manualSwapReason
		occurrence.UserSelected = true
	}
	if !found {
		return SwapPreview{}, fmt.Errorf("no planned occurrence for %s", request.Date)
	}
	UnlinkInvalidLeftovers(&out)
	leftoverChanges := make([]LeftoverChange, 0)
	for i, before := range draft.Occurrences {
		source := before.LeftoverSource()
		if source == (MealSlotKey{}) || out.Occurrences[i].LeftoverSource() == source {
			continue
		}
		leftoverChanges = append(leftoverChanges, LeftoverChange{
			Meal:         PrepSlot{before.Date, before.Key().Slot},
			FormerSource: PrepSlot{source.Date, source.Slot},
			FreshCooking: out.Occurrences[i].RecipeID == before.RecipeID,
		})
	}
	related := make([]RelatedOccurrence, 0)
	if replacedRecipeID != "" && !request.ReplaceMatchingFuture {
		for _, occurrence := range draft.Occurrences {
			if occurrence.Date <= request.Date || occurrence.RecipeID != replacedRecipeID || occurrence.RecipeID == request.ReplacementID {
				continue
			}
			related = append(related, RelatedOccurrence{Date: occurrence.Date, SlotName: occurrence.SlotName, RecipeRevision: occurrence.RecipeRevision, RecipeName: occurrence.RecipeName, Locked: occurrence.Locked})
		}
	}
	return SwapPreview{Draft: out, Changes: changes, RelatedOccurrences: related, LeftoverChanges: leftoverChanges}, nil
}

func draftOccurrence(draft Draft, date, slotName string) Occurrence {
	for _, occurrence := range draft.Occurrences {
		if occurrence.Date == date && occurrence.SlotName == slotName {
			return occurrence
		}
	}
	return Occurrence{}
}
