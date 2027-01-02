package planning

import (
	"strings"
)

const (
	RotationPreferenceRank = -1
	ReportedEffortRank     = 1
	LessOftenRank          = 2
)

type Candidate struct {
	ID                       string
	Name                     string
	Eligible                 bool
	Cost, Effort, Repetition float64
	CostUnknown              bool
	EffortUnknown            bool
	InputRevision            string
	CooldownUntil            string
	NotSuggested             bool
	PreferenceRank           int
	MealSlots                []string
}
type MealSlotPair struct{ SuggestedSlot, TargetSlot string }
type (
	Slot struct {
		Date             string `json:"date"`
		SlotName         string `json:"slotName,omitempty"`
		Mode             string `json:"mode,omitempty"`
		Quantity         string `json:"quantity,omitempty"`
		Locked           bool   `json:"locked"`
		RecipeID         string `json:"recipeId"`
		RetainSelection  bool   `json:"-"`
		RetainedEligible *bool  `json:"-"`
	}
	Occurrence struct {
		Date               string `json:"date"`
		SlotName           string `json:"slotName,omitempty"`
		Mode               string `json:"mode,omitempty"`
		Quantity           string `json:"quantity,omitempty"`
		HouseholdQuantity  string `json:"householdQuantity,omitempty"`
		RecipeID           string `json:"recipeId"`
		RecipeRevision     int64  `json:"recipeRevision,omitempty"`
		RecipeName         string `json:"recipeName"`
		LeftoverSourceDate string `json:"leftoverSourceDate,omitempty"`
		LeftoverSourceSlot string `json:"leftoverSourceSlot,omitempty"`
		Reason             string `json:"reason"`
		Locked             bool   `json:"locked"`
		UserSelected       bool   `json:"userSelected,omitempty"`
	}
	Unresolved struct {
		Date              string   `json:"date"`
		SlotName          string   `json:"slotName,omitempty"`
		Code              string   `json:"code"`
		Message           string   `json:"message"`
		CandidateIDs      []string `json:"candidateIds,omitempty"`
		Quantity          string   `json:"quantity,omitempty"`
		HouseholdQuantity string   `json:"householdQuantity,omitempty"`
	}
	Draft struct {
		Occurrences      []Occurrence          `json:"occurrences"`
		Unresolved       []Unresolved          `json:"unresolved"`
		InputReferences  []string              `json:"inputReferences"`
		RunID            string                `json:"runId"`
		Seed             int64                 `json:"seed"`
		ObjectiveVersion string                `json:"objectiveVersion"`
		Evaluation       PlanEvaluation        `json:"evaluation"`
		CheckoutBudget   *CheckoutBudgetReview `json:"checkoutBudget,omitempty"`
	}
	GenerateInput struct {
		Slots                                      []Slot
		Candidates                                 []Candidate
		Seed                                       int64
		CostWeight, EffortWeight, RepetitionWeight float64
		SlotFrequencies                            map[MealSlotPair]int
		TemporaryPriorities                        map[MealSlotKey]ObjectiveWeights
		InputReferences                            []string
	}
)

// WithoutImpactReferences drops preview receipts which are valid only for the
// transition that was reviewed. Recipe and profile references remain pinned.
func (d Draft) WithoutImpactReferences() Draft {
	d.CheckoutBudget = nil
	references := make([]string, 0, len(d.InputReferences))
	for _, reference := range d.InputReferences {
		kind, _, _ := strings.Cut(reference, ":")
		if !strings.HasSuffix(kind, "-impact") {
			references = append(references, reference)
		}
	}
	d.InputReferences = references
	return d
}
