package planning

import (
	"context"
	"slices"
	"strings"
	"time"

	"nutrition-planner/internal/nutrition"
	internal "nutrition-planner/internal/planning"
)

func generationTargetChoices(draft internal.Draft, candidates []internal.Candidate, revisions map[string]int64, history map[internal.MealSlotKey]bool, priorities internal.ObjectivePriorities) (map[int][]nutrition.PlanMealChoice, error) {
	eligible := make([]internal.Candidate, 0, len(candidates))
	for _, candidate := range candidates {
		if !candidate.NotSuggested {
			eligible = append(eligible, candidate)
		}
	}
	rankings := make(map[internal.ObjectiveWeights][]internal.ScoredCandidate)
	batches := make(map[internal.MealSlotKey]bool)
	for _, meal := range draft.Occurrences {
		if source := meal.LeftoverSource(); source != (internal.MealSlotKey{}) {
			batches[source] = true
			batches[meal.Key()] = true
		}
	}
	choices := make(map[int][]nutrition.PlanMealChoice)
	for index, meal := range draft.Occurrences {
		if meal.RecipeID == "" || meal.Locked || meal.WasSelected() || batches[meal.Key()] || history[meal.Key()] {
			continue
		}
		weights := priorities.For(meal.Key())
		ranked, ok := rankings[weights]
		if !ok {
			var err error
			ranked, err = internal.RankCandidates(eligible, weights)
			if err != nil {
				return nil, err
			}
			rankings[weights] = ranked
		}
		var original nutrition.PlanMealChoice
		alternatives := make([]nutrition.PlanMealChoice, 0, nutrition.PlanChoicesPerSlot)
		for _, item := range ranked {
			candidate := item.Candidate
			if candidate.ID == meal.RecipeID {
				original = nutrition.PlanMealChoice{Meal: meal, Rank: item.Score}
				continue
			}
			if len(alternatives) == nutrition.PlanChoicesPerSlot {
				continue
			}
			fit := internal.AssessMealSlot(candidate.MealSlots, meal.SlotName)
			if !fit.Allowed || (candidate.CooldownUntil != "" && meal.Date < candidate.CooldownUntil) {
				continue
			}
			next := meal
			next.RecipeID, next.RecipeName, next.RecipeRevision = candidate.ID, candidate.Name, revisions[candidate.ID]
			next.Reason = "Selected after comparing planned-day nutrient targets with the other meals."
			if _, temporary := priorities.Temporary[meal.Key()]; temporary {
				next.Reason += " · Temporary planning priorities"
			}
			if fit.Message != "" {
				next.Reason = fit.Message + " " + next.Reason
			}
			if candidate.PreferenceRank == internal.RotationPreferenceRank {
				next.Reason += " · Saved in your rotation"
			}
			alternatives = append(alternatives, nutrition.PlanMealChoice{Meal: next, Rank: item.Score})
		}
		if original.Meal.RecipeID != "" && len(alternatives) != 0 {
			choices[index] = append([]nutrition.PlanMealChoice{original}, alternatives...)
		}
	}
	return choices, nil
}

type staleNutritionTargets struct{}

func (staleNutritionTargets) Error() string {
	return "Daily nutrition targets, routine meals, or recorded intake changed. Generate a new draft to review the current inputs."
}

type requiredNutritionConflict struct{}

func (requiredNutritionConflict) Error() string {
	return "This generated draft exceeds or falls short of a required daily nutrition bound. Review the affected day and generate a new draft."
}

func (h *connectHandler) validateGeneratedTargetFit(ctx context.Context, workspace string, before, draft internal.Draft) error {
	if h.coverage == nil {
		return nil
	}
	for _, ref := range draft.InputReferences {
		if !strings.HasPrefix(ref, nutrition.PlanTargetReferencePrefix) {
			continue
		}
		today := h.planningLocalDate()
		retained := draft
		retained.Occurrences = slices.Clone(draft.Occurrences)
		retained.Unresolved = slices.Clone(draft.Unresolved)
		if _, err := h.retainGenerationHistory(ctx, workspace, before, &retained, today); err != nil {
			return err
		}
		if !slices.Equal(draft.Occurrences, retained.Occurrences) || len(draft.Unresolved) != len(retained.Unresolved) {
			return staleNutritionTargets{}
		}
		fit, current, err := h.coverage.FitPlan(ctx, workspace, &draft, nil, today)
		if err != nil {
			return err
		}
		if ref != current {
			return staleNutritionTargets{}
		}
		for _, day := range fit {
			if day.Status == "required_conflict" {
				return requiredNutritionConflict{}
			}
		}
		return nil
	}
	return nil
}

func (h *connectHandler) planningLocalDate() string {
	return h.planningNow().Format(time.DateOnly)
}

// A generated draft may replace an entire day. Keep saved meals from previous
// days and meals linked to recorded intake even when the request omits a slot.
func (h *connectHandler) retainGenerationHistory(ctx context.Context, workspace string, saved internal.Draft, draft *internal.Draft, today string) (map[internal.MealSlotKey]bool, error) {
	if h.coverage == nil || len(saved.Occurrences) == 0 {
		return nil, nil
	}
	dates := make(map[string]bool)
	add := func(date string) { dates[date] = true }
	for _, meal := range draft.Occurrences {
		add(meal.Date)
	}
	for _, gap := range draft.Unresolved {
		add(gap.Date)
	}
	from, to := "", ""
	for date := range dates {
		if from == "" || date < from {
			from = date
		}
		if date > to {
			to = date
		}
	}
	if from == "" {
		return nil, nil
	}
	logged, err := h.coverage.MealIntakes.List(ctx, workspace, from, to)
	if err != nil {
		return nil, err
	}
	indices := make(map[internal.MealSlotKey]int, len(draft.Occurrences))
	for i, meal := range draft.Occurrences {
		indices[meal.Key()] = i
	}
	historical := make(map[internal.MealSlotKey]bool)
	eaten, err := h.coverage.PreparedIntakes.ActiveSlots(ctx, workspace, from, to)
	if err != nil {
		return nil, err
	}
	if eaten == nil {
		eaten = map[internal.MealSlotKey]bool{}
	}
	for _, meal := range logged {
		key := internal.Occurrence{Date: meal.Date, SlotName: meal.SlotName}.Key()
		eaten[key] = true
	}
	for _, meal := range saved.Occurrences {
		key := meal.Key()
		if !dates[meal.Date] || (meal.Date >= today && !eaten[key]) {
			continue
		}
		historical[key] = true
		if index, exists := indices[key]; exists {
			draft.Occurrences[index] = meal
		} else {
			draft.Occurrences = append(draft.Occurrences, meal)
		}
	}
	filtered := draft.Unresolved[:0]
	for _, gap := range draft.Unresolved {
		key := internal.Occurrence{Date: gap.Date, SlotName: gap.SlotName}.Key()
		if !historical[key] {
			filtered = append(filtered, gap)
		}
	}
	draft.Unresolved = filtered
	return historical, nil
}
