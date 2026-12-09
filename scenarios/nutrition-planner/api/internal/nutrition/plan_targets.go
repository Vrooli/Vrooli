package nutrition

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/vrooli/api-core/schedule"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/nutrients"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/routine"
)

const (
	PlanTargetSolverVersion   = "beam-search-v6-focused-portion"
	planTargetBeam            = 256
	planTargetSearchBudget    = 2 * time.Second
	PlanChoicesPerSlot        = 64
	PlanTargetVariantsPerSlot = PlanChoicesPerSlot
	PlanTargetReferencePrefix = "nutrition-targets-impact:"
	searchTimedOut            = "timed_out"
	searchBounded             = "bounded"
	searchInfeasible          = "infeasible"
)

type PlanMealChoice struct {
	Meal          planning.Occurrence
	Rank          float64
	RepeatPenalty float64
}

type PlanDayFit struct {
	Date          string            `json:"date"`
	Status        string            `json:"status"`
	SearchLimited bool              `json:"searchLimited"`
	Search        *PlanTargetSearch `json:"search,omitempty"`
	Targets       []PlanTargetFit   `json:"targets"`
}

type PlanTargetSearch struct {
	SolverVersion string `json:"solverVersion"`
	Outcome       string `json:"outcome"`
	ChoiceLimit   int    `json:"choiceLimit"`
	BeamWidth     int    `json:"beamWidth"`
	Seconds       int    `json:"seconds"`
}

type PlanTargetFit struct {
	CoverageTarget
	NutrientID string   `json:"nutrientId"`
	Unit       string   `json:"unit"`
	Known      string   `json:"known"`
	Complete   bool     `json:"complete"`
	Unresolved []string `json:"unresolved"`
}

// FitPlan searches eligible choices supplied by planning. An empty choices map
// evaluates the submitted plan with the same pinned evidence and target policy.
func (s CoverageService) FitPlan(ctx context.Context, workspace string, draft *planning.Draft, choices map[int][]PlanMealChoice, today string) ([]PlanDayFit, string, error) {
	targets, err := s.Targets.List(ctx, workspace)
	if err != nil {
		return nil, "", err
	}
	clock := s.TargetSearchClock
	if clock == nil {
		clock = schedule.System()
	}
	deadline := clock.Now().Add(planTargetSearchBudget)
	stop := func() bool { return ctx.Err() != nil || !clock.Now().Before(deadline) }
	days := make(map[string]map[string]planning.Occurrence)
	indices := make(map[string]map[string]int)
	for i, item := range draft.Occurrences {
		if days[item.Date] == nil {
			days[item.Date] = make(map[string]planning.Occurrence)
			indices[item.Date] = make(map[string]int)
		}
		key := slotKey(item.SlotName)
		days[item.Date][key] = item
		indices[item.Date][key] = i
	}
	for _, item := range draft.Unresolved {
		if days[item.Date] == nil {
			days[item.Date] = make(map[string]planning.Occurrence)
		}
		key := slotKey(item.SlotName)
		if _, found := days[item.Date][key]; !found {
			days[item.Date][key] = planning.Occurrence{Date: item.Date, SlotName: key, Reason: item.Message}
		}
	}
	dates := make([]string, 0, len(days))
	for date := range days {
		dates = append(dates, date)
	}
	sort.Strings(dates)
	usedRecipes := make(map[string]int)

	inputs := sha256.New()
	_, _ = fmt.Fprintln(inputs, "planned-day-v1")
	read := s.read(ctx, workspace)
	var templates []routine.Template
	loadedTemplates := false
	var result []PlanDayFit
	for _, date := range dates {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		selected := dailyTargets(targets, "planned_day", date)
		historical := date < today
		_, _ = fmt.Fprintln(inputs, date, historical)
		if len(selected) == 0 {
			continue
		}
		for _, target := range selected {
			_, _ = fmt.Fprintf(inputs, "%q %d\n", target.ID, target.Revision)
		}
		if !loadedTemplates {
			templates, err = s.Routines.List(ctx, workspace)
			if err != nil {
				return nil, "", err
			}
			loadedTemplates = true
		}
		projected, err := routine.Generate(templates, date, date)
		if err != nil {
			return nil, "", err
		}
		slots := days[date]
		if err := read.completeDaySlots(date, slots, projected); err != nil {
			return nil, "", err
		}
		keys := make([]string, 0, len(slots))
		for key := range slots {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		var fixed []contributor
		var options [][]targetChoice
		var optionIndices []int
		var searchOutcome string
		optimize := !historical && hasScoredTarget(selected)
		fixedRecipeCounts := make(map[string]int)
		for key, item := range slots {
			index, exists := indices[date][key]
			if exists && len(choices[index]) > 1 && optimize {
				continue
			}
			if item.RecipeID != "" && item.LeftoverSource() == (planning.MealSlotKey{}) {
				fixedRecipeCounts[item.RecipeID]++
			}
		}
		for _, key := range keys {
			index, exists := indices[date][key]
			items := choices[index]
			if !exists || len(items) <= 1 || !optimize {
				meal, err := read.plannedMeal(slots[key])
				if err != nil {
					return nil, "", err
				}
				fixed = append(fixed, meal...)
				if !exists {
					item := slots[key]
					_, _ = fmt.Fprintf(inputs, "%q %q %d %q %q\n", key, item.RecipeID, item.RecipeRevision, item.Quantity, item.Reason)
				}
				continue
			}
			if len(items) > PlanTargetVariantsPerSlot {
				searchOutcome = searchBounded
				items = items[:PlanTargetVariantsPerSlot]
			}
			menu := make([]targetChoice, 0, len(items))
			for choiceIndex, item := range items {
				// The generated meal comes first. Always keep its evidence so a
				// timeout can still return a complete draft for review.
				if choiceIndex > 0 && stop() {
					searchOutcome = searchTimedOut
					break
				}
				facts, err := read.plannedMeal(item.Meal)
				if err != nil {
					return nil, "", err
				}
				choice := item
				priorOccurrences := usedRecipes[choice.Meal.RecipeID] + fixedRecipeCounts[choice.Meal.RecipeID]
				if choice.Meal.RecipeID != "" && priorOccurrences > 0 {
					choice.Rank += float64(priorOccurrences) * choice.RepeatPenalty
				}
				menu = append(menu, targetChoice{choice, facts, targetVector(facts, selected)})
			}
			options, optionIndices = append(options, menu), append(optionIndices, index)
		}
		if len(options) != 0 {
			best, outcome := searchTargetDay(fixed, options, selected, stop)
			if outcome == searchTimedOut || searchOutcome == "" {
				searchOutcome = outcome
			}
			for i, choice := range best {
				current := &draft.Occurrences[optionIndices[i]]
				if *current != choice.Meal {
					*current = choice.Meal
				}
				slots[slotKey(current.SlotName)] = *current
				if choice.RepeatPenalty > 0 {
					repeated := usedRecipes[choice.Meal.RecipeID] > 0
					for prior := 0; prior < i; prior++ {
						if best[prior].Meal.RecipeID == choice.Meal.RecipeID {
							repeated = true
							break
						}
					}
					if repeated {
						current.Reason += " · Repetition was penalized by your variety priority"
					}
				}
				fixed = append(fixed, choice.facts...)
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		for _, item := range slots {
			if item.RecipeID != "" && item.LeftoverSource() == (planning.MealSlotKey{}) {
				usedRecipes[item.RecipeID]++
			}
		}
		fit := planDayFit(date, fixed, selected)
		if historical {
			fit.Status = "historical"
		} else if choices != nil {
			if len(options) == 0 && fit.Status == "required_conflict" {
				// Only the fixed plan was eligible for evaluation.
				searchOutcome = searchInfeasible
			}
			fit.SearchLimited = searchOutcome == searchBounded || searchOutcome == searchTimedOut
			if searchOutcome != "" {
				fit.Search = &PlanTargetSearch{PlanTargetSolverVersion, searchOutcome, PlanTargetVariantsPerSlot, planTargetBeam, int(planTargetSearchBudget / time.Second)}
			}
		}
		result = append(result, fit)
	}
	return result, fmt.Sprintf("%s%x", PlanTargetReferencePrefix, inputs.Sum(nil)), nil
}

type targetPart struct {
	known          decimalx.Decimal
	measured, gaps int
}

func targetVector(facts []contributor, targets []Target) []targetPart {
	out := make([]targetPart, len(targets))
	for i, target := range targets {
		definition, registered := nutrients.Lookup(target.NutrientID)
		if !registered {
			out[i] = targetPart{known: decimalx.KnownInt(0)}
			continue
		}
		result, measured, gaps := measureNutrient(facts, target.NutrientID, definition.CanonicalUnit, nil)
		out[i] = targetPart{result.Known, measured, gaps}
	}
	return out
}

func targetUnit(facts []contributor, id string) string {
	if registered, ok := nutrients.Lookup(id); ok {
		return registered.CanonicalUnit
	}
	for _, fact := range facts {
		if value := fact.values[id]; value.unit != "" {
			return value.unit
		}
	}
	return ""
}

func hasScoredTarget(targets []Target) bool {
	for _, target := range targets {
		if target.Enforcement != "informational" {
			return true
		}
	}
	return false
}

type targetChoice struct {
	PlanMealChoice
	facts  []contributor
	vector []targetPart
}

type targetSearchState struct {
	choices []targetChoice
	vector  []targetPart
	rank    targetSearchRank
}

type targetSearchRank struct {
	requiredFails, requiredUnknown        int
	requiredGap, preferredLoss, objective float64
}

func rankTargetState(vector []targetPart, targets []Target, objective float64, finished bool) targetSearchRank {
	out := targetSearchRank{objective: objective}
	for i, part := range vector {
		target := targets[i]
		status := evaluatePlanTarget(part, target).Status
		gap := targetDistance(part, target)
		switch target.Enforcement {
		case "required":
			if status == Fail {
				out.requiredFails++
			}
			if status == Unknown {
				out.requiredUnknown++
			}
			out.requiredGap += gap
		case "preferred":
			out.preferredLoss += gap
			if status == Unknown {
				out.preferredLoss += 1
			}
		}
		// An unfinished lower-bound deficit may be resolved by later slots.
		// Keep it as a progress signal without classifying it as a failure.
		withinUpper, _ := decimalx.Compare(part.known, target.Upper)
		if !finished && target.Enforcement == "required" && status == Fail && withinUpper <= 0 {
			out.requiredFails--
		}
	}
	return out
}

func (a targetSearchRank) less(b targetSearchRank) bool {
	switch {
	case a.requiredFails != b.requiredFails:
		return a.requiredFails < b.requiredFails
	case a.requiredUnknown != b.requiredUnknown:
		return a.requiredUnknown < b.requiredUnknown
	case a.requiredGap != b.requiredGap:
		return a.requiredGap < b.requiredGap
	case a.objective+a.preferredLoss != b.objective+b.preferredLoss:
		return a.objective+a.preferredLoss < b.objective+b.preferredLoss
	default:
		return false
	}
}

func evaluatePlanTarget(part targetPart, target Target) Evaluation {
	if part.measured == 0 {
		return Evaluation{Status: Unknown, Reason: "no compatible evidence is available"}
	}
	return Evaluate(Result{NutrientID: target.NutrientID, Known: part.known, Complete: part.gaps == 0}, target)
}

func targetDistance(part targetPart, target Target) float64 {
	if part.measured == 0 {
		return 1
	}
	for _, bound := range []struct {
		amount decimalx.Decimal
		sign   int
	}{{target.Lower, -1}, {target.Upper, 1}} {
		cmp, err := decimalx.Compare(part.known, bound.amount)
		if err != nil || cmp != bound.sign {
			continue
		}
		diff, _ := decimalx.Sub(part.known, bound.amount)
		baseline := bound.amount
		if !isPositive(baseline) {
			baseline = decimalx.KnownInt(1)
		}
		distance, _ := decimalx.Div(diff, baseline)
		value, _ := strconv.ParseFloat(distance.RoundedString(8), 64)
		if value < 0 {
			value = -value
		}
		return min(1, value)
	}
	return 0
}

func searchTargetDay(fixed []contributor, options [][]targetChoice, targets []Target, stop func() bool) ([]targetChoice, string) {
	initial := targetSearchState{vector: targetVector(fixed, targets)}
	states := []targetSearchState{initial}
	var outcome string
	var best targetSearchState
	timeout := func() ([]targetChoice, string) {
		original := initial
		for _, menu := range options {
			original = extendTargetState(original, menu[0], targets, len(original.choices) == len(options)-1)
		}
		if best.choices == nil || original.rank.less(best.rank) {
			best = original
		}
		return best.choices, searchTimedOut
	}
	for slot, menu := range options {
		finished := slot == len(options)-1
		var next []targetSearchState
		if !finished {
			next = make([]targetSearchState, 0, len(states)*len(menu))
		}
		for _, state := range states {
			for _, choice := range menu {
				if stop() {
					return timeout()
				}
				candidate := extendTargetState(state, choice, targets, finished)
				if finished {
					if best.choices == nil || candidate.rank.less(best.rank) {
						best = candidate
					}
				} else {
					next = append(next, candidate)
				}
			}
		}
		if finished {
			break
		}
		sort.SliceStable(next, func(i, j int) bool { return next[i].rank.less(next[j].rank) })
		if len(next) > planTargetBeam {
			outcome = searchBounded
			next = next[:planTargetBeam]
		}
		states = next
	}
	// Required failures rank first. After exhaustive search, a required
	// failure on the best evaluated combination proves every combination fails.
	if outcome == "" && best.rank.requiredFails > 0 {
		outcome = searchInfeasible
	}
	return best.choices, outcome
}

func extendTargetState(state targetSearchState, choice targetChoice, targets []Target, finished bool) targetSearchState {
	vector := make([]targetPart, len(targets))
	for i, part := range state.vector {
		added := choice.vector[i]
		known, _ := decimalx.Add(part.known, added.known)
		vector[i] = targetPart{known, part.measured + added.measured, part.gaps + added.gaps}
	}
	objective := state.rank.objective + choice.Rank
	if choice.Meal.RecipeID != "" {
		for _, prior := range state.choices {
			if prior.Meal.RecipeID == choice.Meal.RecipeID {
				objective += choice.RepeatPenalty
			}
		}
	}
	rank := rankTargetState(vector, targets, objective, finished)
	return targetSearchState{
		choices: append(append([]targetChoice(nil), state.choices...), choice),
		vector:  vector,
		rank:    rank,
	}
}

func planDayFit(date string, facts []contributor, targets []Target) PlanDayFit {
	result := PlanDayFit{Date: date, Status: "within_bounds"}
	var incomplete, outside, requiredConflict bool
	for _, target := range targets {
		unit := targetUnit(facts, target.NutrientID)
		info := CoverageNutrient{Unresolved: []string{}}
		value, measured, gaps := measureNutrient(facts, target.NutrientID, unit, &info)
		eval := evaluatePlanTarget(targetPart{value.Known, measured, gaps}, target)
		known := "unknown"
		if measured != 0 {
			known = value.Known.RoundedString(6)
		}
		result.Targets = append(result.Targets, PlanTargetFit{
			CoverageTarget: CoverageTarget{target.Lower.String(), target.Upper.String(), eval.Status, eval.Reason, target.Provenance, target.Enforcement},
			NutrientID:     target.NutrientID, Unit: unit, Known: known, Complete: measured > 0 && value.Complete, Unresolved: info.Unresolved,
		})
		incomplete = incomplete || eval.Status == Unknown || !value.Complete
		outside = outside || eval.Status == Fail
		requiredConflict = requiredConflict || (eval.Status == Fail && target.Enforcement == "required")
	}
	switch {
	case requiredConflict:
		result.Status = "required_conflict"
	case incomplete:
		result.Status = "incomplete"
	case outside:
		result.Status = "outside_bounds"
	}
	return result
}
