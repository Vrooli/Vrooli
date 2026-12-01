package planning

import (
	"math"

	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
)

func exploreIngredients(item recipe.Recipe) (names, ids []string) {
	for _, ingredient := range item.Ingredients {
		if ingredient.Name != "" {
			names = append(names, ingredient.Name)
		}
		if ingredient.ID != "" {
			ids = append(ids, ingredient.ID)
		}
	}
	return names, ids
}

func exploreMethodTiming(item recipe.Recipe, method recipe.Method, devices []profile.KitchenDevice) (*int32, *int32) {
	active, elapsed, known := internal.RecipeMethodTiming(item, method, devices)
	if !known || active < 0 || elapsed < 0 || active > math.MaxInt32 || elapsed > math.MaxInt32 {
		return nil, nil
	}
	activeMinutes, elapsedMinutes := int32(active), int32(elapsed)
	return &activeMinutes, &elapsedMinutes
}
