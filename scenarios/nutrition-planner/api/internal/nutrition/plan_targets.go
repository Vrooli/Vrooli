package nutrition

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sort"
	"strconv"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/nutrients"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/routine"
)

const (
	planTargetBeam            = 24
	PlanChoicesPerSlot        = 20
	PlanTargetReferencePrefix = "nutrition-targets-impact:"
)

type PlanMealChoice struct {
	Meal planning.Occurrence
	Rank float64
}

type PlanDayFit struct {
	Date          string          `json:"date"`
	Status        string          `json:"status"`
	SearchLimited bool            `json:"searchLimited"`
	Targets       []PlanTargetFit `json:"targets"`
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
		limited := false
		for _, key := range keys {
			index, exists := indices[date][key]
			items := choices[index]
			if !exists || len(items) <= 1 || historical || !hasScoredTarget(selected) {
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
			if len(items) > PlanChoicesPerSlot {
				limited = true
				items = items[:PlanChoicesPerSlot]
			}
			menu := make([]targetChoice, 0, len(items))
			for _, item := range items {
				facts, err := read.plannedMeal(item.Meal)
				if err != nil {
					return nil, "", err
				}
				menu = append(menu, targetChoice{item, facts, targetVector(facts, selected)})
			}
			options, optionIndices = append(options, menu), append(optionIndices, index)
		}
		if len(options) != 0 {
			best, narrowed := searchTargetDay(fixed, options, selected)
			limited = limited || narrowed
			for i, choice := range best {
				current := &draft.Occurrences[optionIndices[i]]
				if current.RecipeID != choice.Meal.RecipeID {
					*current = choice.Meal
				}
				fixed = append(fixed, choice.facts...)
			}
		}
		fit := planDayFit(date, fixed, selected, limited)
		if historical {
			fit.Status = "historical"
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

func searchTargetDay(fixed []contributor, options [][]targetChoice, targets []Target) ([]targetChoice, bool) {
	states := []targetSearchState{{vector: targetVector(fixed, targets)}}
	limited := false
	for slot, menu := range options {
		next := make([]targetSearchState, 0, len(states)*len(menu))
		for _, state := range states {
			for _, choice := range menu {
				vector := make([]targetPart, len(targets))
				for i, part := range state.vector {
					added := choice.vector[i]
					known, _ := decimalx.Add(part.known, added.known)
					vector[i] = targetPart{known, part.measured + added.measured, part.gaps + added.gaps}
				}
				rank := rankTargetState(vector, targets, state.rank.objective+choice.Rank, slot == len(options)-1)
				next = append(next, targetSearchState{state.choices, vector, rank})
				next[len(next)-1].choices = append(append([]targetChoice(nil), state.choices...), choice)
			}
		}
		sort.SliceStable(next, func(i, j int) bool { return next[i].rank.less(next[j].rank) })
		if len(next) > planTargetBeam {
			limited = limited || slot < len(options)-1
			next = next[:planTargetBeam]
		}
		states = next
	}
	return states[0].choices, limited
}

func planDayFit(date string, facts []contributor, targets []Target, limited bool) PlanDayFit {
	result := PlanDayFit{Date: date, Status: "within_bounds", SearchLimited: limited}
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
		switch {
		case eval.Status == Fail && target.Enforcement == "required":
			result.Status = "required_conflict"
		case result.Status != "required_conflict" && eval.Status == Unknown:
			result.Status = "incomplete"
		case result.Status == "within_bounds" && eval.Status == Pass && !value.Complete:
			result.Status = "incomplete"
		case result.Status == "within_bounds" && eval.Status == Fail:
			result.Status = "outside_bounds"
		}
	}
	return result
}
