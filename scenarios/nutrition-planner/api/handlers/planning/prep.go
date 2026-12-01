package planning

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/eligibility"
	"nutrition-planner/internal/nutrition"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
)

type draftWithPrep struct {
	internal.Draft
	Prep         internal.PrepWorkload  `json:"prep"`
	NutritionFit []nutrition.PlanDayFit `json:"nutritionFit,omitempty"`
}

func prepRecipe(active eligibility.Profile, item recipe.Recipe) internal.PrepRecipe {
	candidate := eligibility.Candidate{Revision: item.Revision, Groups: item.Groups, AllergenEvidence: mapEvidence(item.AllergenEvidence), Methods: eligibilityMethods(item.Methods)}
	decision := eligibility.Evaluate(active, candidate)
	result := internal.PrepRecipe{Recipe: item}
	for _, method := range item.Methods {
		for _, viable := range decision.ViableMethodIDs {
			if method.ID == viable {
				result.Methods = append(result.Methods, method)
				break
			}
		}
	}
	return result
}

func (h *connectHandler) prepRecipes(ctx context.Context, workspaceID string, occurrences []internal.Occurrence, from, to string) (map[internal.RecipeVersion]internal.PrepRecipe, []profile.KitchenDevice, error) {
	items := make(map[internal.RecipeVersion]internal.PrepRecipe)
	if len(occurrences) == 0 {
		return items, nil, nil
	}
	var saved profile.Profile
	if h.profiles != nil {
		var err error
		saved, err = h.profiles.Get(ctx, workspaceID)
		var notFound profile.ErrNotFound
		if err != nil && !errors.As(err, &notFound) {
			return nil, nil, err
		}
	}
	active := eligibilityProfile(saved)
	for _, meal := range occurrences {
		if meal.Date < from || meal.Date > to || meal.RecipeID == "" || meal.RecipeRevision <= 0 {
			continue
		}
		key := meal.RecipeVersion()
		if _, found := items[key]; found {
			continue
		}
		item, err := h.recipes.GetRevision(ctx, key.ID, workspaceID, key.Revision)
		if err != nil {
			return nil, nil, err
		}
		items[key] = prepRecipe(active, item)
	}
	return items, saved.KitchenDevices, nil
}

// validateNewBatches applies current kitchen and capacity requirements only
// to changed links. An older plan stays editable if its kitchen changes.
func (h *connectHandler) validateNewBatches(ctx context.Context, workspaceID string, before, proposed internal.Draft) error {
	merged := internal.MergeOccurrences(before, proposed)
	yields, err := internal.BatchYields(merged)
	if err != nil {
		return err
	}
	if len(yields) == 0 {
		return nil
	}
	previous := make(map[internal.MealSlotKey]internal.Occurrence)
	for _, meal := range before.Occurrences {
		previous[meal.Key()] = meal
	}
	next := make(map[internal.MealSlotKey]internal.Occurrence, len(merged))
	for _, meal := range merged {
		next[meal.Key()] = meal
	}
	changedSources := make(map[internal.MealSlotKey]bool)
	for _, meal := range merged {
		key := meal.LeftoverSource()
		if key == (internal.MealSlotKey{}) {
			continue
		}
		oldMeal, oldSource := previous[meal.Key()], previous[key]
		if oldMeal.LeftoverSource() != key || oldMeal.PrepQuantity() != meal.PrepQuantity() || oldMeal.RecipeVersion() != meal.RecipeVersion() || next[key].PrepQuantity() != oldSource.PrepQuantity() {
			changedSources[key] = true
		}
	}
	if len(changedSources) == 0 {
		return nil
	}
	sources := make([]internal.Occurrence, 0, len(changedSources))
	for _, meal := range merged {
		if changedSources[meal.Key()] {
			sources = append(sources, meal)
		}
	}
	items, _, err := h.prepRecipes(ctx, workspaceID, sources, "", "9999-12-31")
	if err != nil {
		return err
	}
	for _, source := range sources {
		item := items[source.RecipeVersion()]
		capacity, err := decimalx.Parse(item.Recipe.CanonicalYield)
		within, compareErr := decimalx.Compare(yields[source.Key()], capacity)
		if err != nil || compareErr != nil || within > 0 {
			return fmt.Errorf("%s %s exceeds this recipe's documented batch yield", source.Date, source.Key().Slot)
		}
		eligible := false
		for _, method := range item.Methods {
			if method.Batchable && method.ReheatMinutes != nil && *method.ReheatMinutes >= 0 {
				eligible = true
				break
			}
		}
		if !eligible {
			return fmt.Errorf("%s %s has no compatible batch method with a reheating or serving estimate", source.Date, source.Key().Slot)
		}
	}
	return nil
}

// Replanning one range cannot silently discard the source of a locked or
// out-of-range meal. Keep that saved chain until it is explicitly edited.
func retainBatchDependencies(saved internal.Draft, draft *internal.Draft) {
	touched := make(map[string]bool)
	for _, meal := range draft.Occurrences {
		touched[meal.Date] = true
	}
	for _, unresolved := range draft.Unresolved {
		touched[unresolved.Date] = true
	}
	keep := make(map[internal.MealSlotKey]bool)
	for _, meal := range saved.Occurrences {
		source := meal.LeftoverSource()
		if source == (internal.MealSlotKey{}) {
			continue
		}
		if meal.Locked || meal.WasSelected() || !touched[meal.Date] {
			keep[source] = true
			keep[meal.Key()] = true
		}
	}
	for _, previous := range saved.Occurrences {
		if !touched[previous.Date] || !keep[previous.Key()] {
			continue
		}
		replaced := false
		for i, next := range draft.Occurrences {
			if next.Key() == previous.Key() {
				draft.Occurrences[i] = previous
				replaced = true
				break
			}
		}
		if !replaced {
			draft.Occurrences = append(draft.Occurrences, previous)
		}
	}
}

type prepTiming struct {
	ActiveMinutes  int `json:"activeMinutes"`
	ElapsedMinutes int `json:"elapsedMinutes"`
	UnknownMeals   int `json:"unknownMeals"`
}

type prepDayImpact struct {
	Date   string     `json:"date"`
	Before prepTiming `json:"before"`
	After  prepTiming `json:"after"`
}

func (h *connectHandler) prepImpact(ctx context.Context, workspaceID string, before, proposed internal.Draft) ([]prepDayImpact, error) {
	after := internal.MergeOccurrences(before, proposed)
	previous := make(map[internal.MealSlotKey]internal.Occurrence, len(before.Occurrences))
	for _, meal := range before.Occurrences {
		previous[meal.Key()] = meal
	}
	dates := make(map[string]bool)
	add := func(meal internal.Occurrence) {
		if meal.Date != "" {
			dates[meal.Date] = true
		}
		if source := meal.LeftoverSourceDate; source != "" {
			dates[source] = true
		}
	}
	for _, meal := range after {
		old := previous[meal.Key()]
		if old.RecipeVersion() != meal.RecipeVersion() || old.PrepQuantity() != meal.PrepQuantity() || old.LeftoverSource() != meal.LeftoverSource() {
			add(old)
			add(meal)
		}
		delete(previous, meal.Key())
	}
	for _, meal := range previous {
		add(meal)
	}
	if len(dates) == 0 {
		return nil, nil
	}
	var affected []internal.Occurrence
	for _, meals := range [][]internal.Occurrence{before.Occurrences, after} {
		for _, meal := range meals {
			if dates[meal.Date] {
				affected = append(affected, meal)
			}
		}
	}
	recipes, devices, err := h.prepRecipes(ctx, workspaceID, affected, "", "9999-12-31")
	if err != nil {
		return nil, err
	}
	timing := func(meals []internal.Occurrence) map[string]prepTiming {
		result := make(map[string]prepTiming)
		for _, day := range internal.BuildPrepWorkload(meals, recipes, devices, "", "9999-12-31").Days {
			if !dates[day.Date] {
				continue
			}
			value := prepTiming{ActiveMinutes: day.ActiveMinutes, ElapsedMinutes: day.ElapsedMinutes}
			for _, meal := range day.Meals {
				if meal.Unknown != "" {
					value.UnknownMeals++
				}
			}
			result[day.Date] = value
		}
		return result
	}
	old, next := timing(before.Occurrences), timing(after)
	var changes []prepDayImpact
	for date := range dates {
		if old[date] != next[date] {
			changes = append(changes, prepDayImpact{Date: date, Before: old[date], After: next[date]})
		}
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Date < changes[j].Date })
	return changes, nil
}
