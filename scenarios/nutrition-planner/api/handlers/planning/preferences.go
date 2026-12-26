package planning

import (
	"context"
	"errors"
	"math"
	"sort"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	"nutrition-planner/internal/feedback"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/workspace"
)

func (h *connectHandler) preferenceRepository() feedback.PreferenceRepository {
	repository, _ := h.feedback.(feedback.PreferenceRepository)
	return repository
}

func (h *connectHandler) authorizePreferences(ctx context.Context, workspaceID string) (feedback.PreferenceRepository, error) {
	if workspaceID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id is required"))
	}
	if _, err := h.workspaces.Get(ctx, workspaceID, workspace.LocalOwnerSubject); err != nil {
		return nil, planningWorkspaceError(err)
	}
	repository := h.preferenceRepository()
	if repository == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("meal preferences are unavailable"))
	}
	return repository, nil
}

func (h *connectHandler) RecordMealPreference(ctx context.Context, req *connect.Request[v1.RecordMealPreferenceRequest]) (*connect.Response[v1.RecordMealPreferenceResponse], error) {
	in := feedback.PreferenceSignal{
		WorkspaceID: req.Msg.WorkspaceId, EventKey: req.Msg.EventKey, RecipeID: req.Msg.RecipeId,
		Source: req.Msg.Source, MealDate: req.Msg.MealDate, SlotName: req.Msg.SlotName, Signal: req.Msg.Signal,
	}
	repository, err := h.authorizePreferences(ctx, in.WorkspaceID)
	if err != nil {
		return nil, err
	}
	if !in.Valid() {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("provide a meal, feedback reference and supported reason or meal choice"))
	}
	if in.MealDate != "" {
		if _, err := parseLocalDate(in.MealDate); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	}
	if _, err := h.recipes.Get(ctx, in.RecipeID, in.WorkspaceID); err != nil {
		var missing recipe.ErrNotFound
		var forbidden recipe.ErrForbidden
		if errors.As(err, &missing) || errors.As(err, &forbidden) {
			return nil, connect.NewError(connect.CodeNotFound, errors.New("meal is unavailable in this workspace"))
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if err := repository.RecordPreference(ctx, in); err != nil {
		if errors.Is(err, feedback.ErrPreferenceEventConflict) {
			return nil, connect.NewError(connect.CodeAlreadyExists, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&v1.RecordMealPreferenceResponse{}), nil
}

func (h *connectHandler) GetMealPreferences(ctx context.Context, req *connect.Request[v1.GetMealPreferencesRequest]) (*connect.Response[v1.GetMealPreferencesResponse], error) {
	repository, err := h.authorizePreferences(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, err
	}
	return h.loadMealPreferences(ctx, repository, req.Msg.WorkspaceId)
}

func (h *connectHandler) UpdateMealPreferences(ctx context.Context, req *connect.Request[v1.UpdateMealPreferencesRequest]) (*connect.Response[v1.GetMealPreferencesResponse], error) {
	in := req.Msg
	repository, err := h.authorizePreferences(ctx, in.WorkspaceId)
	if err != nil {
		return nil, err
	}
	if in.CooldownDays < 0 || in.CooldownDays > feedback.MaxCooldownDays || (in.CooldownDays == 0 && !in.ResetLearned && in.QuickActiveMinutes == 0 && in.CrossSlotFrequency == 0 && len(in.SlotPairs) == 0) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("choose a cooldown between 1 and 60 days or reset learned preferences"))
	}
	if in.QuickActiveMinutes < 0 || in.QuickActiveMinutes > 0 && (in.QuickActiveMinutes < 5 || in.QuickActiveMinutes > 90 || in.QuickActiveMinutes%5 != 0) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("choose a quick meal active-time limit from 5 to 90 minutes in 5-minute steps"))
	}
	if in.CrossSlotFrequency < 0 || in.CrossSlotFrequency > 0 && (in.CrossSlotFrequency < feedback.MinSlotFrequency || in.CrossSlotFrequency > feedback.MaxSlotFrequency) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("choose cross-slot meal frequency: rarely, sometimes, or often"))
	}
	for _, pair := range in.SlotPairs {
		if recipe.MealSlotName(pair.SuggestedSlot) != pair.SuggestedSlot || recipe.MealSlotName(pair.TargetSlot) != pair.TargetSlot || pair.SuggestedSlot == pair.TargetSlot || pair.Frequency < feedback.MinSlotFrequency || pair.Frequency > feedback.MaxSlotFrequency {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("choose supported directional meal-slot pairs and a frequency from 1 to 3"))
		}
	}
	if in.CooldownDays > 0 || in.ResetLearned {
		if err := repository.UpdatePreferences(ctx, in.WorkspaceId, int(in.CooldownDays), in.ResetLearned); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	if in.QuickActiveMinutes > 0 {
		if err := repository.UpdateQuickMinutes(ctx, in.WorkspaceId, int(in.QuickActiveMinutes)); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	if in.CrossSlotFrequency > 0 {
		for _, suggested := range []string{"breakfast", "lunch", "dinner", "snack"} {
			for _, target := range []string{"breakfast", "lunch", "dinner", "snack"} {
				if suggested != target {
					if err := repository.UpdateSlotPairFrequency(ctx, in.WorkspaceId, feedback.MealSlotPair{Suggested: suggested, Target: target}, int(in.CrossSlotFrequency)); err != nil {
						return nil, connect.NewError(connect.CodeInternal, err)
					}
				}
			}
		}
	}
	for _, pair := range in.SlotPairs {
		if err := repository.UpdateSlotPairFrequency(ctx, in.WorkspaceId, feedback.MealSlotPair{Suggested: pair.SuggestedSlot, Target: pair.TargetSlot}, int(pair.Frequency)); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	return h.loadMealPreferences(ctx, repository, in.WorkspaceId)
}

func (h *connectHandler) loadMealPreferences(ctx context.Context, repository feedback.PreferenceRepository, workspaceID string) (*connect.Response[v1.GetMealPreferencesResponse], error) {
	preferences, err := repository.Preferences(ctx, workspaceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if preferences.CooldownDays < 0 || preferences.CooldownDays > feedback.MaxCooldownDays || preferences.QuickMinutes < 5 || preferences.QuickMinutes > 90 || preferences.QuickMinutes%5 != 0 {
		return nil, connect.NewError(connect.CodeInternal, errors.New("stored meal preferences contain an invalid setting"))
	}
	recipes, err := h.recipes.List(ctx, workspaceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	result := &v1.GetMealPreferencesResponse{CooldownDays: int32(preferences.CooldownDays), QuickActiveMinutes: int32(preferences.QuickMinutes), CrossSlotFrequency: feedback.DefaultSlotFrequency} // #nosec G115 -- settings are bounded to 0..MaxCooldownDays, 5..90 minutes, and 1..3.
	for _, suggested := range []string{"breakfast", "lunch", "dinner", "snack"} {
		for _, target := range []string{"breakfast", "lunch", "dinner", "snack"} {
			if suggested == target {
				continue
			}
			frequency := preferences.SlotPairs[feedback.MealSlotPair{Suggested: suggested, Target: target}]
			if frequency < feedback.MinSlotFrequency || frequency > feedback.MaxSlotFrequency {
				return nil, connect.NewError(connect.CodeInternal, errors.New("stored meal-slot pair preference is invalid"))
			}
			result.SlotPairs = append(result.SlotPairs, &v1.MealSlotPairPreference{SuggestedSlot: suggested, TargetSlot: target, Frequency: int32(frequency)})
		}
	}
	for _, item := range recipes {
		value := preferences.Recipes[item.ID]
		if value.Excluded || value.LearnedSignal != "" || value.EffortReports != 0 {
			meal := &v1.MealPreference{RecipeId: item.ID, RecipeName: item.Name, Excluded: value.Excluded, LearnedSignal: value.LearnedSignal, CooldownUntil: value.CooldownUntil}
			if value.EffortReports != 0 {
				if value.EffortReports < 0 || value.EffortReports > math.MaxInt32 {
					return nil, connect.NewError(connect.CodeInternal, errors.New("stored effort feedback count is out of range"))
				}
				meal.RecentEffortFeedback = &v1.RecentEffortFeedback{MealDays: int32(value.EffortReports), // #nosec G115 -- the persisted count is range checked above.
					ExpiresOn: value.EffortUntil}
			}
			result.Meals = append(result.Meals, meal)
		}
	}
	sort.Slice(result.Meals, func(i, j int) bool {
		if result.Meals[i].RecipeName == result.Meals[j].RecipeName {
			return result.Meals[i].RecipeId < result.Meals[j].RecipeId
		}
		return result.Meals[i].RecipeName < result.Meals[j].RecipeName
	})
	return connect.NewResponse(result), nil
}

func (h *connectHandler) preferenceState(ctx context.Context, workspaceID string) (feedback.PreferenceState, error) {
	if repository := h.preferenceRepository(); repository != nil {
		return repository.Preferences(ctx, workspaceID)
	}
	return feedback.PreferenceState{}, nil
}

func internalSlotFrequencies(state feedback.PreferenceState) map[internal.MealSlotPair]int {
	result := make(map[internal.MealSlotPair]int, len(state.SlotPairs))
	for pair, frequency := range state.SlotPairs {
		result[internal.MealSlotPair{SuggestedSlot: pair.Suggested, TargetSlot: pair.Target}] = frequency
	}
	return result
}

func validateNewMealPreferences(current, proposed internal.Draft, state feedback.PreferenceState) error {
	savedRecipes := make(map[[2]string]string, len(current.Occurrences))
	for _, occurrence := range current.Occurrences {
		savedRecipes[[2]string{occurrence.Date, occurrence.SlotName}] = occurrence.RecipeID
	}
	for _, occurrence := range proposed.Occurrences {
		key := [2]string{occurrence.Date, occurrence.SlotName}
		if occurrence.RecipeID != savedRecipes[key] && state.Recipes[occurrence.RecipeID].Excluded {
			return errors.New("a newly proposed meal is excluded from suggestions in settings")
		}
	}
	return nil
}

func mealPreferencesReference(state feedback.PreferenceState) (string, error) {
	active := make(map[string]feedback.RecipePreference, len(state.Recipes))
	for id, preference := range state.Recipes {
		if preference.Excluded {
			active[id] = feedback.RecipePreference{Excluded: true}
		} else if preference.LearnedSignal != "" || preference.EffortReports != 0 {
			effect := feedback.RecipePreference{LearnedSignal: preference.LearnedSignal, CooldownUntil: preference.CooldownUntil}
			if recipePreferenceRank(preference) == internal.ReportedEffortRank {
				effect.EffortReports = 1
			}
			active[id] = effect
		}
	}
	type slotPair struct {
		Suggested string `json:"suggested_slot"`
		Target    string `json:"target_slot"`
		Frequency int    `json:"frequency"`
	}
	pairs := make([]slotPair, 0, len(state.SlotPairs))
	for _, suggested := range []string{"breakfast", "lunch", "dinner", "snack"} {
		for _, target := range []string{"breakfast", "lunch", "dinner", "snack"} {
			if suggested != target {
				pairs = append(pairs, slotPair{Suggested: suggested, Target: target, Frequency: state.SlotPairs[feedback.MealSlotPair{Suggested: suggested, Target: target}]})
			}
		}
	}
	return jsonImpactReference("preferences-impact", struct {
		Recipes   map[string]feedback.RecipePreference `json:"recipes"`
		SlotPairs []slotPair                           `json:"slot_pairs"`
	}{Recipes: active, SlotPairs: pairs})
}

func recipePreferenceRank(preference feedback.RecipePreference) int {
	switch {
	case preference.LearnedSignal == feedback.KeepInRotation:
		return internal.RotationPreferenceRank
	case preference.LearnedSignal == feedback.LessOften:
		return internal.LessOftenRank
	case preference.EffortReports != 0:
		return internal.ReportedEffortRank
	default:
		return 0
	}
}
