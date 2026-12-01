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
	plans, err := PurchaseDemands(ctx, workspaceID, stock, draft)
	if err != nil {
		return planning.Draft{}, err
	}
	return plans[0], nil
}

// PurchaseDemands uses the same cooking evidence on both sides of a plan comparison.
func PurchaseDemands(ctx context.Context, workspaceID string, stock inventory.Repository, plans ...planning.Draft) ([]planning.Draft, error) {
	var confirmed map[inventory.CookingSource]bool
	reader, readConfirmed := stock.(confirmedCookingReader)
	for i, draft := range plans {
		demand, err := planning.FreshCookingDemand(draft.Occurrences)
		if err != nil {
			return nil, err
		}
		if readConfirmed && len(demand) > 0 {
			confirmed, err = reader.ConfirmedCookingSources(ctx, workspaceID)
			if err != nil {
				return nil, err
			}
			readConfirmed = false
		}
		plans[i].Occurrences = slices.DeleteFunc(demand, func(meal planning.Occurrence) bool {
			return confirmed[inventory.CookingSource{Meal: meal.Key(), Recipe: meal.RecipeVersion()}]
		})
	}
	return plans, nil
}
