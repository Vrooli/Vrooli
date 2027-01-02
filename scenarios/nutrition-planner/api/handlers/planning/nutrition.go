package planning

import (
	"context"
	"sort"
	"time"

	"nutrition-planner/internal/nutrition"
	internal "nutrition-planner/internal/planning"
)

type dayNutritionImpact struct {
	Date           string                  `json:"date"`
	Before         nutrition.CoverageSlice `json:"before"`
	After          nutrition.CoverageSlice `json:"after"`
	ExpectedBefore nutrition.CoverageSlice `json:"expectedBefore"`
	ExpectedAfter  nutrition.CoverageSlice `json:"expectedAfter"`
}

func (h *connectHandler) nutritionImpact(ctx context.Context, workspace string, before, proposed internal.Draft) ([]dayNutritionImpact, error) {
	if h.coverage == nil {
		return nil, nil
	}
	after := proposed
	after.Occurrences = internal.MergeOccurrences(before, proposed)
	previous := make(map[internal.MealSlotKey]internal.Occurrence, len(before.Occurrences))
	for _, item := range before.Occurrences {
		previous[item.Key()] = item
	}
	dates := make(map[string]bool)
	for _, item := range after.Occurrences {
		old, existed := previous[item.Key()]
		delete(previous, item.Key())
		if !existed || old.RecipeID != item.RecipeID || old.RecipeRevision != item.RecipeRevision || old.Quantity != item.Quantity {
			dates[item.Date] = true
		}
	}
	for _, removed := range previous {
		dates[removed.Date] = true
	}
	ordered := make([]string, 0, len(dates))
	for date := range dates {
		ordered = append(ordered, date)
	}
	sort.Strings(ordered)
	currentDate := time.Now().Format(nutrition.LocalDateLayout)
	if h.shoppingEvidence.Now != nil {
		currentDate = h.shoppingEvidence.Now().Format(nutrition.LocalDateLayout)
	}
	today, err := parseLocalDate(currentDate)
	if err != nil {
		return nil, err
	}
	var result []dayNutritionImpact
	for _, date := range ordered {
		day, err := parseLocalDate(date)
		if err != nil {
			return nil, err
		}
		a, err := h.coverage.Analyze(ctx, workspace, before, day, day, today)
		if err != nil {
			return nil, err
		}
		b, err := h.coverage.Analyze(ctx, workspace, after, day, day, today)
		if err != nil {
			return nil, err
		}
		result = append(result, dayNutritionImpact{Date: date, Before: a[0].Planned, After: b[0].Planned, ExpectedBefore: a[0].Expected, ExpectedAfter: b[0].Expected})
	}
	return result, nil
}
