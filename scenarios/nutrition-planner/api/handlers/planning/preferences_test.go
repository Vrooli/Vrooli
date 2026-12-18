package planning

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	"github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning/planning_v1connect"
	"nutrition-planner/internal/feedback"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/workspace"
)

// [REQ:FDB-002] [REQ:EXPL-002]
func TestMealPreferencesAcrossSuggestionsAndReset(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{workspace.Schema(), recipe.Schema(), profile.Schema(), internal.Schema(), feedback.Schema()} {
		_, err := db.Exec(schema)
		require.NoError(t, err)
	}
	ctx := context.Background()
	clock := schedule.NewFake(time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC))
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	ws, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Home", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	makeMeal := func(name, group string) string {
		item, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: ws.ID, Name: name, Groups: []string{group}, Methods: []recipe.Method{{ID: "assemble", Name: "Assemble", PreparationMode: "assembly"}}})
		require.NoError(t, err)
		return item.ID
	}
	bowl := makeMeal("Bowl", "beans")
	soup := makeMeal("Soup", "beans")
	pork := makeMeal("Pork bowl", "meat")
	profiles := profile.NewService(profile.NewSQLiteRepository(db, clock))
	_, err = profiles.Apply(ctx, profile.ApplyInput{WorkspaceID: ws.ID, ExcludedGroups: []string{"meat"}})
	require.NoError(t, err)
	history := feedback.NewSQLiteRepository(db, clock)
	h := NewConnectHandler(workspaces, recipes, profiles, internal.NewSQLiteRepository(db, clock), nil, history, nil)
	h.shoppingEvidence.Now = clock.Now
	_, route := planning_v1connect.NewPlanningServiceHandler(h)
	server := httptest.NewServer(route)
	t.Cleanup(server.Close)
	client := planning_v1connect.NewPlanningServiceClient(server.Client(), server.URL)

	recordOn := func(key, id, source, signal, date string) error {
		_, err := client.RecordMealPreference(ctx, connect.NewRequest(&v1.RecordMealPreferenceRequest{
			WorkspaceId: ws.ID, EventKey: key, RecipeId: id, Source: source, Signal: signal, MealDate: date, SlotName: "dinner",
		}))
		return err
	}
	record := func(key, id, source, signal string) error {
		return recordOn(key, id, source, signal, "2026-11-30")
	}
	explore := func(date string) []*v1.ExploreRecipeCandidate {
		got, err := client.ExploreRecipes(ctx, connect.NewRequest(&v1.ExploreRecipesRequest{WorkspaceId: ws.ID, RecommendationDate: date}))
		require.NoError(t, err)
		return got.Msg.Candidates
	}
	plan := func(dates ...string) internal.Draft {
		got, err := client.GeneratePlan(ctx, connect.NewRequest(&v1.GeneratePlanRequest{WorkspaceId: ws.ID, Dates: dates}))
		require.NoError(t, err)
		var draft internal.Draft
		require.NoError(t, json.Unmarshal([]byte(got.Msg.DraftJson), &draft))
		return draft
	}

	initial, err := client.GetMealPreferences(ctx, connect.NewRequest(&v1.GetMealPreferencesRequest{WorkspaceId: ws.ID}))
	require.NoError(t, err)
	require.Empty(t, initial.Msg.Meals)
	require.EqualValues(t, 15, initial.Msg.QuickActiveMinutes)
	require.Len(t, initial.Msg.SlotPairs, 12)
	configuredPair, err := client.UpdateMealPreferences(ctx, connect.NewRequest(&v1.UpdateMealPreferencesRequest{
		WorkspaceId: ws.ID,
		SlotPairs:   []*v1.MealSlotPairPreference{{SuggestedSlot: "breakfast", TargetSlot: "dinner", Frequency: 1}},
	}))
	require.NoError(t, err)
	frequencies := make(map[string]int32, len(configuredPair.Msg.SlotPairs))
	for _, pair := range configuredPair.Msg.SlotPairs {
		frequencies[pair.SuggestedSlot+"/"+pair.TargetSlot] = pair.Frequency
	}
	require.EqualValues(t, 1, frequencies["breakfast/dinner"])
	require.EqualValues(t, feedback.DefaultSlotFrequency, frequencies["dinner/breakfast"], "reverse direction keeps its own setting")
	_, err = client.UpdateMealPreferences(ctx, connect.NewRequest(&v1.UpdateMealPreferencesRequest{
		WorkspaceId: ws.ID,
		SlotPairs:   []*v1.MealSlotPairPreference{{SuggestedSlot: "breakfast", TargetSlot: "breakfast", Frequency: 1}},
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	quickUpdated, err := client.UpdateMealPreferences(ctx, connect.NewRequest(&v1.UpdateMealPreferencesRequest{WorkspaceId: ws.ID, QuickActiveMinutes: 25}))
	require.NoError(t, err)
	require.EqualValues(t, 25, quickUpdated.Msg.QuickActiveMinutes)
	quickReloaded, err := client.GetMealPreferences(ctx, connect.NewRequest(&v1.GetMealPreferencesRequest{WorkspaceId: ws.ID}))
	require.NoError(t, err)
	require.EqualValues(t, 25, quickReloaded.Msg.QuickActiveMinutes)
	_, err = client.UpdateMealPreferences(ctx, connect.NewRequest(&v1.UpdateMealPreferencesRequest{WorkspaceId: ws.ID, QuickActiveMinutes: 22}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	quickPreserved, err := client.UpdateMealPreferences(ctx, connect.NewRequest(&v1.UpdateMealPreferencesRequest{WorkspaceId: ws.ID, ResetLearned: true}))
	require.NoError(t, err)
	require.EqualValues(t, 25, quickPreserved.Msg.QuickActiveMinutes)
	initialExplore := explore("2026-11-30")
	require.Len(t, initialExplore, 2)
	lessOftenID := initialExplore[0].RecipeId
	otherID := initialExplore[1].RecipeId
	require.NoError(t, record("less-often-first", lessOftenID, "meal_choice", feedback.LessOften))
	lessOftenExplore := explore("2026-11-30")
	require.Len(t, lessOftenExplore, 2, "less often must keep the meal available")
	require.Equal(t, otherID, lessOftenExplore[0].RecipeId)
	require.Equal(t, lessOftenID, lessOftenExplore[1].RecipeId)
	require.Contains(t, lessOftenExplore[1].FitReasons, &v1.ExploreFitReason{
		Code: "meal_less_often", Rule: "Meal preferences", Reference: lessOftenID,
		Message: "You asked to see this meal less often. It remains available when you choose it.",
	})
	preferencesAfterLessOften, err := client.GetMealPreferences(ctx, connect.NewRequest(&v1.GetMealPreferencesRequest{WorkspaceId: ws.ID}))
	require.NoError(t, err)
	var lessOftenVisible bool
	for _, meal := range preferencesAfterLessOften.Msg.Meals {
		if meal.RecipeId == lessOftenID {
			lessOftenVisible = meal.LearnedSignal == feedback.LessOften && meal.CooldownUntil == ""
		}
	}
	require.True(t, lessOftenVisible, "Settings readback must expose the saved less-often choice")
	_, err = client.UpdateMealPreferences(ctx, connect.NewRequest(&v1.UpdateMealPreferencesRequest{WorkspaceId: ws.ID, ResetLearned: true}))
	require.NoError(t, err)
	require.Equal(t, lessOftenID, explore("2026-11-30")[0].RecipeId, "reset should restore the original Explore ranking")
	require.Error(t, record("unknown", bowl, "swap", ""))
	require.NoError(t, record("missing", bowl, "swap", feedback.MissingItems))
	require.NoError(t, record("social", bowl, "deviation", feedback.SocialMeal))
	require.Len(t, explore("2026-11-30"), 2)

	baseline := plan("2026-12-01").Occurrences[0].RecipeID
	require.NoError(t, record("first-effort", baseline, "deviation", feedback.TooMuchWork))
	require.NoError(t, record("same-day-effort", baseline, "swap", feedback.TooMuchWork))
	require.Equal(t, baseline, plan("2026-12-01").Occurrences[0].RecipeID)
	require.NoError(t, recordOn("repeated-effort", baseline, "deviation", feedback.TooMuchWork, "2026-11-29"))
	require.NotEqual(t, baseline, plan("2026-12-01").Occurrences[0].RecipeID)
	learned, err := client.GetMealPreferences(ctx, connect.NewRequest(&v1.GetMealPreferencesRequest{WorkspaceId: ws.ID}))
	require.NoError(t, err)
	require.Len(t, learned.Msg.Meals, 1)
	require.Equal(t, baseline, learned.Msg.Meals[0].RecipeId)
	require.EqualValues(t, 2, learned.Msg.Meals[0].RecentEffortFeedback.GetMealDays())
	require.Equal(t, "2026-12-27", learned.Msg.Meals[0].RecentEffortFeedback.GetExpiresOn())
	require.Equal(t, baseline, explore("2026-12-01")[1].RecipeId)
	require.NoError(t, record("effort-override", baseline, "meal_choice", feedback.KeepInRotation))
	require.Equal(t, baseline, plan("2026-12-01").Occurrences[0].RecipeID)
	_, err = client.UpdateMealPreferences(ctx, connect.NewRequest(&v1.UpdateMealPreferencesRequest{WorkspaceId: ws.ID, ResetLearned: true}))
	require.NoError(t, err)
	require.Equal(t, baseline, plan("2026-12-01").Occurrences[0].RecipeID)

	require.NoError(t, record("rotation", bowl, "meal_choice", feedback.KeepInRotation))
	require.NoError(t, record("rules", pork, "meal_choice", feedback.KeepInRotation))
	require.Equal(t, bowl, plan("2026-11-30").Occurrences[0].RecipeID)
	require.NoError(t, record("exclude", bowl, "meal_choice", feedback.Exclude))
	require.Equal(t, soup, plan("2026-11-30").Occurrences[0].RecipeID)
	require.NoError(t, record("still-rotation", bowl, "meal_choice", feedback.KeepInRotation))
	require.Len(t, explore("2026-12-15"), 1)

	beforeBreak, err := client.GeneratePlan(ctx, connect.NewRequest(&v1.GeneratePlanRequest{WorkspaceId: ws.ID, Dates: []string{"2026-12-01"}}))
	require.NoError(t, err)
	require.NoError(t, record("bored", soup, "deviation", feedback.Bored))
	require.NoError(t, record("bored", soup, "deviation", feedback.Bored))
	require.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(record("bored", soup, "deviation", feedback.StillHungry)))
	_, err = client.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{WorkspaceId: ws.ID, DraftJson: beforeBreak.Msg.DraftJson}))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	require.Empty(t, explore("2026-12-02"))
	require.Equal(t, soup, explore("2026-12-03")[0].RecipeId)
	draft := plan("2026-12-02", "2026-12-03")
	require.Equal(t, "meals_in_cooldown", draft.Unresolved[0].Code)
	require.Equal(t, soup, draft.Occurrences[0].RecipeID)

	_, err = client.UpdateMealPreferences(ctx, connect.NewRequest(&v1.UpdateMealPreferencesRequest{WorkspaceId: ws.ID, CooldownDays: 7}))
	require.NoError(t, err)
	require.NoError(t, record("less", soup, "meal_choice", feedback.LessOften))
	current, err := client.GetMealPreferences(ctx, connect.NewRequest(&v1.GetMealPreferencesRequest{WorkspaceId: ws.ID}))
	require.NoError(t, err)
	require.Len(t, current.Msg.Meals, 3)
	require.True(t, current.Msg.Meals[0].Excluded)
	require.Equal(t, feedback.LessOften, current.Msg.Meals[2].LearnedSignal)
	require.Empty(t, current.Msg.Meals[2].CooldownUntil)

	_, err = history.Record(ctx, feedback.Feedback{WorkspaceID: ws.ID, RecipeID: soup, Date: "2026-11-30"})
	require.NoError(t, err)
	reset, err := client.UpdateMealPreferences(ctx, connect.NewRequest(&v1.UpdateMealPreferencesRequest{WorkspaceId: ws.ID, ResetLearned: true}))
	require.NoError(t, err)
	require.EqualValues(t, 7, reset.Msg.CooldownDays)
	require.Len(t, reset.Msg.Meals, 1)
	require.True(t, reset.Msg.Meals[0].Excluded)
	require.Equal(t, soup, plan("2026-12-01").Occurrences[0].RecipeID)
	_, err = history.Get(ctx, ws.ID, "2026-11-30")
	require.NoError(t, err)
	var savedReasons int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM meal_preference_signals WHERE source IN ('swap', 'deviation')`).Scan(&savedReasons))
	require.Equal(t, 6, savedReasons)
	require.NoError(t, record("less", soup, "meal_choice", feedback.LessOften))
	require.Equal(t, soup, plan("2026-12-01").Occurrences[0].RecipeID)

	require.NoError(t, record("allow", bowl, "meal_choice", feedback.Allow))
	require.Len(t, explore("2026-11-30"), 2)
}
