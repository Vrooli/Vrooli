package shopping

import (
	"context"
	"slices"

	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/planning"
)

type confirmedCookingReader interface {
	ConfirmedCookingSources(context.Context, string) (map[inventory.CookingSource]bool, error)
}

// PurchaseDemand groups planned leftovers under the meal that cooks them,
// then removes only the sources already cooked at the selected recipe pin.
// A measured shortage stays in prepared coverage until a fresh meal is chosen.
func PurchaseDemand(ctx context.Context, workspaceID string, draft planning.Draft, stock inventory.Repository) (planning.Draft, error) {
	demand, err := planning.FreshCookingDemand(draft.Occurrences)
	if err != nil {
		return planning.Draft{}, err
	}
	if reader, ok := stock.(confirmedCookingReader); ok && len(demand) > 0 {
		confirmed, err := reader.ConfirmedCookingSources(ctx, workspaceID)
		if err != nil {
			return planning.Draft{}, err
		}
		demand = slices.DeleteFunc(demand, func(meal planning.Occurrence) bool {
			return confirmed[inventory.CookingSource{Meal: meal.Key(), Recipe: meal.RecipeVersion()}]
		})
	}
	draft.Occurrences = demand
	return draft, nil
}
