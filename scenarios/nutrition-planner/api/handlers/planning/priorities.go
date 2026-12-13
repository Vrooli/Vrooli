package planning

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"time"

	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/shopping"
)

func temporaryWeights(mode *profile.TemporaryPriorities) internal.ObjectiveWeights {
	return internal.ObjectiveWeights{Cost: mode.CostWeight, Effort: mode.EffortWeight, Variety: mode.VarietyWeight}
}

func temporarySlots(mode *profile.TemporaryPriorities, slots []internal.Slot, today string) map[internal.MealSlotKey]internal.ObjectiveWeights {
	if mode == nil {
		return nil
	}
	weights := make(map[internal.MealSlotKey]internal.ObjectiveWeights)
	for _, slot := range slots {
		key := (internal.Occurrence{Date: slot.Date, SlotName: slot.SlotName}).Key()
		if key.Date >= today && mode.Matches(key.Date, key.Slot) {
			weights[key] = temporaryWeights(mode)
		}
	}
	return weights
}

func earliestTemporaryDate(slots map[internal.MealSlotKey]internal.ObjectiveWeights) string {
	var earliest string
	for key := range slots {
		if earliest == "" || key.Date < earliest {
			earliest = key.Date
		}
	}
	return earliest
}

func usesCost(priorities internal.ObjectivePriorities) bool {
	baseline := priorities.Default
	if baseline.Cost > 0 {
		return true
	}
	for _, weights := range priorities.Temporary {
		if weights.Cost > 0 {
			return true
		}
	}
	return false
}

func planningCandidate(prep internal.PrepRecipe) internal.Candidate {
	item := prep.Recipe
	active, known := prep.ActivePrepMinutes()
	// Keep incomplete recipes eligible without presenting them as quick.
	effort := 1.0
	if known {
		effort = math.Min(float64(active)/60, 1)
	}
	return internal.Candidate{
		ID: item.ID, Name: item.Name, Eligible: len(prep.Methods) > 0, MealSlots: item.MealSlots,
		CostUnknown: true, Effort: effort, EffortUnknown: !known,
	}
}

const planningPriceImpact = "planning-prices-impact:"

func (h *connectHandler) rankPortionCosts(ctx context.Context, workspaceID string, recipes []recipe.Recipe, candidates []internal.Candidate, now time.Time) (string, error) {
	if h.shoppingEvidence.Costs == nil {
		return "", nil
	}
	byID := make(map[string]recipe.Recipe, len(recipes))
	for _, item := range recipes {
		byID[item.ID] = item
	}
	indices := make([]int, 0, len(candidates))
	for i, candidate := range candidates {
		if candidate.Eligible {
			indices = append(indices, i)
		}
	}
	sort.Slice(indices, func(i, j int) bool { return candidates[indices[i]].ID < candidates[indices[j]].ID })
	requests := make([]shopping.RecipePortion, 0, len(indices))
	for _, index := range indices {
		requests = append(requests, shopping.RecipePortion{Recipe: byID[candidates[index].ID], Portions: "1"})
	}
	evidence, err := shopping.PriceRecipePortions(ctx, workspaceID, requests, h.shoppingEvidence.Costs, now)
	if err != nil {
		return "", err
	}
	currencies := make(map[shopping.PriceCurrency]bool)
	digests := make([]string, 0, len(evidence))
	for _, price := range evidence {
		for _, currency := range price.Currencies {
			currencies[currency] = true
		}
		digests = append(digests, price.Digest)
	}
	knownCount := 0
	if len(currencies) == 1 {
		for i, price := range evidence {
			if price.SubtotalMinor.IsUnknown() || len(price.Currencies) != 1 {
				continue
			}
			minor, err := strconv.ParseFloat(price.SubtotalMinor.String(), 64)
			if err != nil {
				return "", err
			}
			if minor < 0 {
				continue
			}
			major := minor / math.Pow10(price.Currencies[0].Exponent)
			// A monotonic bounded loss in the one observed currency. Ten major
			// units gives a midpoint without using the current pool as a scale.
			candidate := &candidates[indices[i]]
			candidate.Cost = major / (10 + major)
			candidate.CostUnknown = false
			knownCount++
		}
	}
	if knownCount > 0 {
		for _, index := range indices {
			if candidates[index].CostUnknown {
				candidates[index].Cost = 1
			}
		}
	}
	raw, err := json.Marshal(digests)
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(raw)
	return planningPriceImpact + hex.EncodeToString(hash[:]), nil
}

func (h *connectHandler) planningNow() time.Time {
	if h.shoppingEvidence.Now != nil {
		return h.shoppingEvidence.Now()
	}
	return time.Now()
}

func (h *connectHandler) rankTemporarySuggestions(ctx context.Context, workspaceID, date, slotName string, slotFrequencies map[internal.MealSlotPair]int, savedRaw string, weights internal.ObjectiveWeights, items []recipe.Recipe, candidates []internal.Candidate, response []*v1.ExploreRecipeCandidate) error {
	var saved internal.Draft
	if savedRaw != "" {
		if err := json.Unmarshal([]byte(savedRaw), &saved); err != nil {
			return err
		}
	}
	selected, err := parseLocalDate(date)
	if err != nil {
		return err
	}
	from := selected.AddDate(0, 0, -7).Format(time.DateOnly)
	recent := make(map[string]bool)
	for _, meal := range saved.Occurrences {
		if meal.Date >= from && meal.Date < date {
			recent[meal.RecipeID] = true
		}
	}
	for i := range candidates {
		if recent[candidates[i].ID] {
			candidates[i].Repetition = 1
		}
	}
	if weights.Cost > 0 {
		if _, err := h.rankPortionCosts(ctx, workspaceID, items, candidates, h.planningNow()); err != nil {
			return err
		}
	}
	ranked, err := internal.RankCandidates(candidates, weights)
	if err != nil {
		return err
	}
	for i := range ranked {
		if internal.AssessMealSlot(ranked[i].Candidate.MealSlots, slotName).Code == "meal_slot_mismatch" {
			ranked[i].Score += internal.MealSlotMismatchPenalty(ranked[i].Candidate.MealSlots, slotName, slotFrequencies)
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].Score == ranked[j].Score {
			return ranked[i].Candidate.PreferenceRank < ranked[j].Candidate.PreferenceRank
		}
		return ranked[i].Score < ranked[j].Score
	})
	order := make(map[string]int, len(ranked))
	for i, item := range ranked {
		order[item.Candidate.ID] = i
	}
	for _, suggestion := range response {
		message := "Ranked for this meal using your temporary planning priorities."
		suggestion.FitReasons = append(suggestion.FitReasons, &v1.ExploreFitReason{Code: "temporary_priorities", Rule: "Planning priorities", Reference: "workspace.profile.temporary_priorities", Message: message})
	}
	sort.SliceStable(response, func(i, j int) bool {
		return order[response[i].RecipeId] < order[response[j].RecipeId]
	})
	return nil
}
