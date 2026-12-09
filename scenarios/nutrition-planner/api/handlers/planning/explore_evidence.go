package planning

import (
	"math"
	"sort"
	"strings"

	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
)

func kitchenStockReason(item recipe.Recipe, stock inventory.RawStock) *v1.ExploreFitReason {
	zero := decimalx.KnownInt(0)
	seen := make(map[string]bool)
	var names []string
	for _, ingredient := range item.Ingredients {
		if ingredient.ID == "" || seen[ingredient.ID] {
			continue
		}
		seen[ingredient.ID] = true
		amount := stock.Amount(ingredient.ID, ingredient.Unit)
		if amount.IsUnknown() {
			continue
		}
		if cmp, err := decimalx.Compare(amount, zero); err == nil && cmp > 0 {
			name := strings.TrimSpace(ingredient.Name)
			if name != "" {
				names = append(names, name)
			}
		}
	}
	if len(names) == 0 {
		return nil
	}
	sort.Strings(names)
	return &v1.ExploreFitReason{
		Code: "uses_kitchen_stock", Rule: strings.Join(names, ", "),
		Reference: "kitchen.exact_positive_stock",
		Message:   "This recipe uses ingredients with a known positive amount recorded in Kitchen; compare recipe quantities with the current stock before cooking.",
	}
}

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
