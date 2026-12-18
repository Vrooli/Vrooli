package shopping

import (
	"context"
	"slices"
	"time"

	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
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

func ScopeDemand(draft planning.Draft, fromDate, toDate string) planning.Draft {
	if fromDate != "" {
		draft.Occurrences = slices.DeleteFunc(slices.Clone(draft.Occurrences), func(meal planning.Occurrence) bool {
			return meal.Date < fromDate || meal.Date > toDate
		})
	}
	return draft
}

// ProjectDemand calculates groceries for the requested dates using the effective plan.
// Call PurchaseDemand first so a confirmed cook releases its planned reservation.
func ProjectDemand(ctx context.Context, recipes recipe.Service, workspaceID string, demand planning.Draft, checked map[string]bool, fromDate, toDate string, evidence Evidence) ([]Line, planning.Draft, []recipe.Recipe, error) {
	scoped := ScopeDemand(demand, fromDate, toDate)
	hasEvidence := evidence.Inventory != nil && evidence.Costs != nil && evidence.Now != nil
	var now time.Time
	var competing planning.Draft
	if hasEvidence {
		now = evidence.Now()
		if fromDate != "" && len(scoped.Occurrences) > 0 {
			today := now.Format(time.DateOnly)
			for _, meal := range demand.Occurrences {
				if meal.Date >= today && (meal.Date < fromDate || meal.Date > toDate) {
					competing.Occurrences = append(competing.Occurrences, meal)
				}
			}
		}
	}
	pins := planning.Draft{Occurrences: append(scoped.Occurrences, competing.Occurrences...)}
	items, err := LoadSelectedRecipes(ctx, recipes, workspaceID, pins)
	if err != nil {
		return nil, planning.Draft{}, nil, err
	}
	lines := Derive(scoped, items, checked)
	if len(lines) > 0 && hasEvidence {
		lines, err = Enrich(ctx, workspaceID, lines, Derive(competing, items, nil), evidence.Inventory, evidence.Costs, now)
		if err != nil {
			return nil, planning.Draft{}, nil, err
		}
	}
	return lines, scoped, items, nil
}
