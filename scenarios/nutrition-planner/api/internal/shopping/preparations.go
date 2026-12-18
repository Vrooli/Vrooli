package shopping

import (
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
)

type Preparation struct {
	Source       planning.Occurrence
	Leftovers    []planning.Occurrence
	PrepQuantity string
}

// DemandPreparations projects the original portions from the exact uncooked
// sources used by grocery demand. Linked meals can serve outside the shopping
// range because their ingredients belong to the source's cooking date.
func DemandPreparations(original, demand planning.Draft, recipes []recipe.Recipe) []Preparation {
	sources := make(map[planning.MealSlotKey]planning.Occurrence)
	leftovers := make(map[planning.MealSlotKey][]planning.Occurrence)
	for _, occurrence := range original.Occurrences {
		if source := occurrence.LeftoverSource(); source != (planning.MealSlotKey{}) {
			leftovers[source] = append(leftovers[source], occurrence)
		} else if occurrence.RecipeID != "" {
			sources[occurrence.Key()] = occurrence
		}
	}
	names := make(map[planning.RecipeVersion]string, len(recipes))
	for _, recipe := range recipes {
		names[planning.RecipeVersion{ID: recipe.ID, Revision: recipe.Revision}] = recipe.Name
	}
	var preparations []Preparation
	for _, meal := range demand.Occurrences {
		source, ok := sources[meal.Key()]
		if !ok || source.RecipeVersion() != meal.RecipeVersion() {
			continue
		}
		if pinnedName := names[meal.RecipeVersion()]; pinnedName != "" {
			source.RecipeName = pinnedName
		}
		preparations = append(preparations, Preparation{Source: source, Leftovers: leftovers[meal.Key()], PrepQuantity: meal.PrepQuantity()})
	}
	return preparations
}
