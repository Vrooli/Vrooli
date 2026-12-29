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

func (h *connectHandler) prepRecipes(ctx context.Context, workspaceID string, occurrences []internal.Occurrence, from, to string) (map[internal.RecipeVersion]internal.PrepRecipe, profile.Snapshot, error) {
	items := make(map[internal.RecipeVersion]internal.PrepRecipe)
	var saved profile.Snapshot
	if len(occurrences) == 0 {
		return items, saved, nil
	}
	saved.Profile = profile.Default(workspaceID)
	if h.profiles != nil {
		snapshot, err := h.profiles.GetSnapshot(ctx, workspaceID)
		var notFound profile.ErrNotFound
		if err == nil {
			saved = snapshot
		} else if !errors.As(err, &notFound) {
			return nil, saved, err
		}
	}
	active := profile.EligibilityProfile(saved.Profile)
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
			return nil, saved, err
		}
		items[key] = prepRecipe(active, item)
	}
	return items, saved, nil
}

// ProjectPreparation keeps the Week view and its print export on the same
// saved-recipe and kitchen projection. Keep the complete occurrence slice
// here so a date range can still explain a linked batch.
func (h *connectHandler) ProjectPreparation(ctx context.Context, workspaceID string, occurrences []internal.Occurrence, from, to string) (internal.PrepWorkload, error) {
	items, saved, err := h.prepRecipes(ctx, workspaceID, occurrences, from, to)
	if err != nil {
		return internal.PrepWorkload{}, err
	}
	return internal.BuildPrepWorkload(occurrences, items, saved.KitchenDevices, from, to), nil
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
	previousYields, _ := internal.BatchYields(before.Occurrences)
	for _, source := range sources {
		amount := yields[source.Key()]
		// A reduction may reconcile actual stock after the kitchen changes.
		if previous[source.Key()].RecipeVersion() == source.RecipeVersion() {
			if comparison, err := decimalx.Compare(amount, previousYields[source.Key()]); err == nil && comparison < 0 {
				continue
			}
		}
		item := items[source.RecipeVersion()]
		if item.BatchMethod(amount) == nil {
			return fmt.Errorf("%s %s has no compatible batch method documented to prepare %s portions in one run and serve them later", source.Date, source.Key().Slot, amount)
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
	recipes, saved, err := h.prepRecipes(ctx, workspaceID, affected, "", "9999-12-31")
	if err != nil {
		return nil, err
	}
	timing := func(meals []internal.Occurrence) map[string]prepTiming {
		result := make(map[string]prepTiming)
		for _, day := range internal.BuildPrepWorkload(meals, recipes, saved.KitchenDevices, "", "9999-12-31").Days {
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
