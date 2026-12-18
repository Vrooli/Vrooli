package planning

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	"nutrition-planner/internal/cost"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/shopping"
)

type ingredientUnit struct{ id, unit string }

func (h *connectHandler) addAffordableExploreReasons(
	ctx context.Context,
	workspaceID, date, savedPlan string,
	householdServings int32,
	visible []*v1.ExploreRecipeCandidate,
	recipeByIDRevision map[string]recipe.Recipe,
	costs cost.Repository,
	now time.Time,
) error {
	if costs == nil {
		return nil
	}
	week, ok := plannedOccurrencesForWeek(savedPlan, date)
	if !ok || len(week.Occurrences) == 0 {
		return nil
	}
	weekRecipes := make([]recipe.Recipe, 0, len(week.Occurrences))
	plannedIDs := make(map[string]bool, len(week.Occurrences))
	for _, occurrence := range week.Occurrences {
		item, err := h.recipes.GetRevision(ctx, occurrence.RecipeID, workspaceID, occurrence.RecipeRevision)
		if err != nil {
			// A partial ingredient list would produce a misleading reuse claim.
			return nil
		}
		weekRecipes = append(weekRecipes, item)
		plannedIDs[occurrence.RecipeID] = true
	}
	needed := make(map[ingredientUnit]string)
	for _, line := range shopping.Derive(week, weekRecipes, nil) {
		if line.ItemID == "" || line.Unit == "" {
			continue
		}
		needed[ingredientUnit{line.ItemID, line.Unit}] = line.Label
	}
	if len(needed) == 0 {
		return nil
	}
	householdServings = max(1, householdServings)
	portionCount := fmt.Sprint(householdServings)
	type pricedCandidate struct {
		candidate *v1.ExploreRecipeCandidate
		item      recipe.Recipe
		overlaps  []string
	}
	var priced []pricedCandidate
	var requests []shopping.RecipePortion
	for _, candidate := range visible {
		if plannedIDs[candidate.RecipeId] {
			continue
		}
		item, exists := recipeByIDRevision[recipeRevisionKey(candidate.RecipeId, candidate.RecipeRevision)]
		if !exists {
			continue
		}
		lines := shopping.Derive(internal.Draft{Occurrences: []internal.Occurrence{{RecipeID: item.ID, RecipeRevision: item.Revision, Quantity: portionCount}}}, []recipe.Recipe{item}, nil)
		overlapSet := make(map[string]bool)
		for _, line := range lines {
			if label, matches := needed[ingredientUnit{line.ItemID, line.Unit}]; matches {
				overlapSet[label] = true
			}
		}
		if len(overlapSet) == 0 {
			continue
		}
		overlaps := make([]string, 0, len(overlapSet))
		for label := range overlapSet {
			overlaps = append(overlaps, label)
		}
		sort.Strings(overlaps)
		priced = append(priced, pricedCandidate{candidate: candidate, item: item, overlaps: overlaps})
		requests = append(requests, shopping.RecipePortion{Recipe: item, Portions: portionCount})
	}
	if len(requests) == 0 {
		return nil
	}
	evidence, err := shopping.PriceRecipePortions(ctx, workspaceID, requests, costs, now)
	if err != nil {
		return err
	}
	for i, price := range evidence {
		if price.SubtotalMinor.IsUnknown() || len(price.Currencies) != 1 {
			continue
		}
		item := priced[i]
		item.candidate.FitReasons = append(item.candidate.FitReasons, &v1.ExploreFitReason{
			Code: "affordable_addition", Rule: "Current price observations",
			Reference: "price-evidence:" + price.Digest,
			Message:   fmt.Sprintf("Modeled ingredient portion cost for %s household servings: %s. Current compatible price observations cover every recipe ingredient. Reuses planned needs: %s. Checkout total and stock sufficiency are not included.", portionCount, price.AllocatedCost(), joinLabels(item.overlaps)),
		})
	}
	return nil
}

func joinLabels(values []string) string {
	if len(values) == 0 {
		return ""
	}
	result := values[0]
	for _, value := range values[1:] {
		result += ", " + value
	}
	return result
}

func recipeRevisionKey(id string, revision int64) string {
	return fmt.Sprintf("%s\x00%d", id, revision)
}

func plannedOccurrencesForWeek(raw, date string) (internal.Draft, bool) {
	var saved internal.Draft
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		return internal.Draft{}, false
	}
	start, end, ok := targetWeekBounds(date)
	if !ok {
		return internal.Draft{}, false
	}
	week := internal.Draft{}
	for _, occurrence := range saved.Occurrences {
		if occurrence.RecipeID != "" && occurrence.Date >= start && occurrence.Date <= end {
			week.Occurrences = append(week.Occurrences, occurrence)
		}
	}
	return week, true
}

func targetWeekBounds(date string) (string, string, bool) {
	target, err := parseLocalDate(date)
	if err != nil {
		return "", "", false
	}
	startDay := (int(target.Weekday()) + 6) % 7
	return target.AddDate(0, 0, -startDay).Format(time.DateOnly), target.AddDate(0, 0, 6-startDay).Format(time.DateOnly), true
}
