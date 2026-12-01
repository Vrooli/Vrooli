package planning

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"

	"nutrition-planner/internal/eligibility"
	"nutrition-planner/internal/feedback"
	"nutrition-planner/internal/nutrition"
	"nutrition-planner/internal/planeligibility"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
)

func (h *connectHandler) checkLockedFreshCooking(ctx context.Context, workspaceID string, preview internal.SwapPreview, active eligibility.Profile) error {
	for _, change := range preview.LeftoverChanges {
		if !change.Locked || !change.FreshCooking {
			continue
		}
		index := slices.IndexFunc(preview.Draft.Occurrences, func(meal internal.Occurrence) bool {
			return meal.Date == change.Meal.Date && meal.SlotName == change.Meal.SlotName
		})
		if index < 0 {
			return connect.NewError(connect.CodeInternal, errors.New("locked meal missing from swap preview"))
		}
		meal := preview.Draft.Occurrences[index]
		item, err := h.recipes.GetRevision(ctx, meal.RecipeID, workspaceID, meal.RecipeRevision)
		if err != nil || eligibility.Evaluate(active, planeligibility.CandidateEvidence(item)).Status != eligibility.Eligible {
			return connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("locked meal on %s (%s) cannot be verified for fresh cooking under current rules and equipment", meal.Date, meal.SlotName))
		}
	}
	return nil
}

func (h *connectHandler) resolveDependentChoices(ctx context.Context, workspaceID string, choices []*v1.DependentSwapChoice, active eligibility.Profile, preferences feedback.PreferenceState) ([]internal.DependentChoice, error) {
	resolved := make([]internal.DependentChoice, 0, len(choices))
	for _, input := range choices {
		if input == nil || input.SlotName == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a dependent meal date and slot are required"))
		}
		if _, err := parseLocalDate(input.Date); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		choice := internal.DependentChoice{Date: input.Date, SlotName: input.SlotName, LeaveUnresolved: input.LeaveUnresolved}
		if input.LeaveUnresolved {
			if input.ReplacementRecipeId != "" || input.ReplacementRecipeRevision != 0 {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("choose a replacement or leave this meal unresolved"))
			}
			resolved = append(resolved, choice)
			continue
		}
		if input.ReplacementRecipeId == "" || input.ReplacementRecipeRevision <= 0 {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a pinned replacement is required for the dependent meal"))
		}
		item, err := h.recipes.Get(ctx, input.ReplacementRecipeId, workspaceID)
		if err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("the dependent replacement is unavailable in this workspace"))
		}
		if item.Revision != input.ReplacementRecipeRevision {
			return nil, connect.NewError(connect.CodeAborted, errors.New("the dependent replacement changed; review the latest recipe"))
		}
		candidate := eligibility.Candidate{Revision: item.Revision, Groups: item.Groups, AllergenEvidence: mapEvidence(item.AllergenEvidence), Methods: eligibilityMethods(item.Methods)}
		fit := internal.AssessMealSlot(item.MealSlots, input.SlotName)
		preference := preferences.Recipes[item.ID]
		if eligibility.Evaluate(active, candidate).Status != eligibility.Eligible || !fit.Allowed ||
			preference.Excluded || preference.CoolingOn(input.Date) {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("the dependent replacement does not fit this meal and the active rules"))
		}
		choice.ReplacementID, choice.ReplacementRevision, choice.ReplacementName = item.ID, item.Revision, item.Name
		resolved = append(resolved, choice)
	}
	return resolved, nil
}

func newRequiredSwapConflict(changes []dayNutritionImpact) bool {
	type targetKey struct{ nutrient, lower, upper string }
	requiredFailures := func(slice nutrition.CoverageSlice) map[targetKey]bool {
		failures := make(map[targetKey]bool)
		for _, item := range slice.Nutrients {
			for _, target := range item.Targets {
				if target.Enforcement == "required" && target.Status == nutrition.Fail {
					failures[targetKey{item.NutrientID, target.Lower, target.Upper}] = true
				}
			}
		}
		return failures
	}
	for _, change := range changes {
		before := requiredFailures(change.Before)
		for key := range requiredFailures(change.After) {
			if !before[key] {
				return true
			}
		}
	}
	return false
}

func (h *connectHandler) activeSwapProfile(ctx context.Context, workspaceID string) (eligibility.Profile, error) {
	if h.profiles == nil {
		return eligibility.Profile{}, nil
	}
	saved, err := h.profiles.Get(ctx, workspaceID)
	var missing profile.ErrNotFound
	if errors.As(err, &missing) {
		return eligibility.Profile{}, nil
	}
	if err != nil {
		return eligibility.Profile{}, connect.NewError(connect.CodeInternal, err)
	}
	return eligibilityProfile(saved), nil
}
