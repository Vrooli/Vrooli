package planning

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	_ "modernc.org/sqlite"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/nutrition"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/routine"
	"nutrition-planner/internal/starter"
	"nutrition-planner/internal/supplement"
	"nutrition-planner/internal/workspace"
)

func TestStarterWeekAndExploreUseSavedMealTimes(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "nooch.db")
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	for _, schema := range []string{workspace.Schema(), catalog.Schema(), recipe.Schema(),
		internal.Schema(), profile.Schema(), nutrition.Schema(), inventory.Schema(), routine.Schema(), supplement.Schema()} {
		_, err = db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.Local)
	clock := schedule.NewFake(now)
	demo := starter.DemoWorkspaceID
	created, err := starter.EnsureDemo(ctx, db, clock)
	require.NoError(t, err)
	require.True(t, created)
	plans := internal.NewSQLiteRepository(db, clock)
	revision, original, err := plans.Get(ctx, demo)
	require.NoError(t, err)

	// Simulate previously seeded records before suitability was stored.
	_, err = db.ExecContext(ctx, "UPDATE recipe_revisions SET meal_slots_json='null'")
	require.NoError(t, err)
	require.NoError(t, starter.ReconcileMealSlots(ctx, db))
	require.NoError(t, starter.ReconcileMealSlots(ctx, db))
	afterRevision, after, err := plans.Get(ctx, demo)
	require.NoError(t, err)
	require.Equal(t, revision, afterRevision)
	require.JSONEq(t, original, after)

	recipeService := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	profiles := profile.NewService(profile.NewSQLiteRepository(db, clock))
	handler := NewConnectHandler(workspaces, recipeService, profiles, plans, nil, nil, nil)
	handler.shoppingEvidence.Now = clock.Now
	handler.coverage = nutrition.NewSQLiteCoverageService(db, clock, recipeService)

	request := &v1.GeneratePlanRequest{WorkspaceId: demo, Seed: 0, EffortWeight: 0.33, RepetitionWeight: 0.33}
	for day := range 7 {
		for _, slot := range []string{"breakfast", "lunch", "dinner"} {
			request.MealSlots = append(request.MealSlots, &v1.MealSlot{
				Date: now.AddDate(0, 0, day).Format(time.DateOnly), SlotName: slot, Mode: "flexible", Quantity: "1",
			})
		}
	}

	generate := func() internal.Draft {
		t.Helper()
		result, err := handler.GeneratePlan(ctx, connect.NewRequest(request))
		require.NoError(t, err)
		var draft internal.Draft
		require.NoError(t, json.Unmarshal([]byte(result.Msg.DraftJson), &draft))
		return draft
	}
	draft := generate()
	assignments := make(map[string]string, len(draft.Occurrences))
	for _, occurrence := range draft.Occurrences {
		assignments[occurrence.Date+"/"+occurrence.SlotName] = occurrence.RecipeName
	}
	wantAssignments := make(map[string]string, 21)
	wantLunches := []string{"Black bean edamame quinoa bowl", "Lemon chickpea salad", "Edamame brown rice salad", "Black bean tacos", "Lentil quinoa spinach pilaf", "Miso mushroom noodles", "Black bean edamame quinoa bowl"}
	wantDinners := []string{"Lemon lentil quinoa salad", "Tofu edamame crunch bowl", "Sesame tofu bowl", "Lentil tomato pasta", "Crispy tofu bowls", "Tomato spinach chickpeas over quinoa", "Roasted chickpea and sweet potato bowls"}
	wantBreakfasts := []string{"Cinnamon pear oats", "Soy oat protein overnight jars", "Chia pear pudding", "Savory tofu edamame breakfast bowl", "Apple walnut baked oats", "Soy oat protein overnight jars", "Savory tofu edamame breakfast bowl"}
	for day := range 7 {
		date := now.AddDate(0, 0, day).Format(time.DateOnly)
		wantAssignments[date+"/breakfast"] = wantBreakfasts[day]
		wantAssignments[date+"/lunch"] = wantLunches[day]
		wantAssignments[date+"/dinner"] = wantDinners[day]
	}
	require.Equal(t, wantAssignments, assignments, "NP3 post-catalog-expansion seven-day starter baseline")
	repeated := generate()
	require.Equal(t, draft.Occurrences, repeated.Occurrences, "same pinned inputs must reproduce the baseline")
	require.Empty(t, draft.Unresolved)
	require.Len(t, draft.Occurrences, 21)
	for _, meal := range draft.Occurrences {
		saved, err := recipeService.GetRevision(ctx, meal.RecipeID, demo, meal.RecipeRevision)
		require.NoError(t, err)
		require.Containsf(t, saved.MealSlots, meal.SlotName, "%s was assigned to %s", saved.Name, meal.SlotName)
		if meal.SlotName == "dinner" {
			require.Contains(t, meal.Reason, "Suggested for dinner.")
			require.Contains(t, []string{"Crispy tofu bowls", "Smoky bean chili", "Lentil quinoa spinach pilaf", "Roasted chickpea and sweet potato bowls", "Sesame tofu bowl", "Tomato chickpea curry", "Miso mushroom noodles", "Lemon lentil quinoa salad", "Tomato spinach chickpeas over quinoa", "Lentil tomato pasta", "Tofu edamame crunch bowl"}, saved.Name)
		}
	}
	generated, err := handler.GeneratePlan(ctx, connect.NewRequest(request))
	require.NoError(t, err)
	applyGenerated, err := handler.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{
		WorkspaceId: demo, ExpectedRevision: revision, DraftJson: generated.Msg.DraftJson,
	}))
	require.NoError(t, err)
	require.Equal(t, revision+1, applyGenerated.Msg.Revision)
	reopenedDB, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = reopenedDB.Close() })
	reopenedRevision, reopenedJSON, err := internal.NewSQLiteRepository(reopenedDB, clock).Get(ctx, demo)
	require.NoError(t, err)
	require.Equal(t, applyGenerated.Msg.Revision, reopenedRevision)
	var reopened internal.Draft
	require.NoError(t, json.Unmarshal([]byte(reopenedJSON), &reopened))
	require.Equal(t, assignments, func() map[string]string {
		got := make(map[string]string, len(reopened.Occurrences))
		for _, occurrence := range reopened.Occurrences {
			got[occurrence.Date+"/"+occurrence.SlotName] = occurrence.RecipeName
		}
		return got
	}(), "saved and independently reopened final revision must retain the frozen choices")
	revision = reopenedRevision

	date := now.AddDate(0, 0, 6).Format(time.DateOnly)
	exploreDinner := func() *v1.ExploreRecipesResponse {
		t.Helper()
		result, err := handler.ExploreRecipes(ctx, connect.NewRequest(&v1.ExploreRecipesRequest{
			WorkspaceId: demo, RecommendationDate: date, RecommendationSlotName: "dinner",
		}))
		require.NoError(t, err)
		return result.Msg
	}
	explore := exploreDinner()
	require.NotEmpty(t, explore.Candidates)
	for _, dish := range explore.Candidates {
		require.Equal(t, "meal_slot_match", dish.FitReasons[0].Code)
		require.Equal(t, "Suggested for dinner.", dish.FitReasons[0].Message)
	}
	oatsID := "nooch-starter-" + demo + "-cinnamon-pear-oats"
	knownOats, err := recipeService.GetRevision(ctx, oatsID, demo, 1)
	require.NoError(t, err)
	require.Equal(t, []string{"breakfast"}, knownOats.MealSlots)
	require.True(t, containsSlotReason(explore.BlockingReasons, "meal_slot_mismatch", "Cinnamon pear oats"))

	// Existing recipes without metadata stay eligible and explain the missing label.
	custom, err := recipeService.Create(ctx, recipe.CreateInput{
		WorkspaceID: demo, Name: "Custom toast", Methods: []recipe.Method{
			{ID: "assemble", Name: "Assemble", PreparationMode: "assembly", Steps: []recipe.MethodStep{{ID: "toast", Instruction: "Assemble the toast."}}},
		},
	})
	require.NoError(t, err)
	explore = exploreDinner()
	require.NotEmpty(t, explore.Candidates)
	foundCustom := false
	for _, dish := range explore.Candidates {
		if dish.RecipeId == custom.ID {
			foundCustom = containsSlotReason(dish.FitReasons, "meal_slot_unclassified", "No suggested meal time")
		}
	}
	require.True(t, foundCustom)

	// An explicit manual swap can choose outside suggestions and persists as an
	// intentional choice on later replans.
	replacement := connect.NewRequest(&v1.PreviewSwapRequest{
		WorkspaceId: demo, ExpectedRevision: revision, Date: date, SlotName: "dinner", ReplacementRecipeId: oatsID,
	})
	swap, err := handler.PreviewSwap(ctx, replacement)
	require.NoError(t, err)
	var preview internal.SwapPreview
	require.NoError(t, json.Unmarshal([]byte(swap.Msg.PreviewJson), &preview))
	previewJSON, err := json.Marshal(preview.Draft)
	require.NoError(t, err)
	appliedSwap, err := handler.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{WorkspaceId: demo, ExpectedRevision: revision, DraftJson: string(previewJSON)}))
	require.NoError(t, err)
	updated, err := recipeService.Update(ctx, recipe.UpdateInput{
		WorkspaceID: demo, ID: oatsID, ExpectedRevision: 1, Name: knownOats.Name, SourceType: "starter",
		Methods: knownOats.Methods, Ingredients: knownOats.Ingredients, CanonicalYield: knownOats.CanonicalYield,
		ServingUnit: knownOats.ServingUnit, MealSlots: []string{"snack"},
	})
	require.NoError(t, err)
	require.Equal(t, int64(2), updated.Revision)
	prior, err := recipeService.GetRevision(ctx, oatsID, demo, 1)
	require.NoError(t, err)
	require.Equal(t, []string{"breakfast"}, prior.MealSlots)
	replanned := generate()
	replanJSON, err := json.Marshal(replanned)
	require.NoError(t, err)
	_, err = handler.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{WorkspaceId: demo, ExpectedRevision: appliedSwap.Msg.Revision, DraftJson: string(replanJSON)}))
	require.NoError(t, err)
	_, savedPlan, err := plans.Get(ctx, demo)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(savedPlan), &replanned))
	for _, meal := range replanned.Occurrences {
		if meal.Date == date && meal.SlotName == "dinner" {
			require.Equal(t, oatsID, meal.RecipeID)
			require.Equal(t, int64(1), meal.RecipeRevision)
			require.True(t, meal.UserSelected)
			require.False(t, meal.Locked)
			require.Equal(t, "Preserved your selected meal", meal.Reason)
			return
		}
	}
	t.Fatal("replanning dropped the selected dinner")
}

// [REQ:EXPL-004]
func TestAddingExploreMealKeepsAccessiblePinnedRecipeSnapshot(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "explore-add.db")
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	for _, schema := range []string{workspace.Schema(), catalog.Schema(), recipe.Schema(), internal.Schema(),
		profile.Schema(), nutrition.Schema(), inventory.Schema(), routine.Schema(), supplement.Schema()} {
		_, err := db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	clock := schedule.NewFake(time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
	require.NoError(t, starter.EnsureDefault(ctx, db, clock))
	items, err := workspace.NewSQLiteRepository(db, clock).List(ctx, workspace.LocalOwnerSubject)
	require.NoError(t, err)
	require.Len(t, items, 1)
	workspaceID := items[0].ID
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	plans := internal.NewSQLiteRepository(db, clock)
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	profiles := profile.NewService(profile.NewSQLiteRepository(db, clock))
	h := NewConnectHandler(workspaces, recipes, profiles, plans, nil, nil, nil)
	date := "2026-12-09"
	explored, err := h.ExploreRecipes(ctx, connect.NewRequest(&v1.ExploreRecipesRequest{
		WorkspaceId: workspaceID, RecommendationDate: date, RecommendationSlotName: "breakfast",
	}))
	require.NoError(t, err)
	require.NotEmpty(t, explored.Msg.Candidates)
	candidate := explored.Msg.Candidates[0]
	planned := internal.Draft{InputReferences: []string{
		"profile:" + strconv.FormatInt(explored.Msg.ProfileRevision, 10),
		"recipe:" + candidate.RecipeId + ":" + strconv.FormatInt(candidate.RecipeRevision, 10),
	}, Occurrences: []internal.Occurrence{{
		Date: date, SlotName: "breakfast", Mode: "fixed", Quantity: "1",
		RecipeID: candidate.RecipeId, RecipeRevision: candidate.RecipeRevision, RecipeName: candidate.Name,
		Reason: "Added from Explore", UserSelected: true,
	}}}
	raw, err := json.Marshal(planned)
	require.NoError(t, err)
	result, err := h.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{
		WorkspaceId: workspaceID, ExpectedRevision: explored.Msg.PlanRevision, DraftJson: string(raw),
	}))
	require.NoError(t, err)
	require.Equal(t, explored.Msg.PlanRevision+1, result.Msg.Revision)

	pinned, err := recipes.GetRevision(ctx, candidate.RecipeId, workspaceID, candidate.RecipeRevision)
	require.NoError(t, err)
	updated, err := recipes.Update(ctx, recipe.UpdateInput{
		WorkspaceID: workspaceID, ID: pinned.ID, ExpectedRevision: pinned.Revision,
		Name: pinned.Name + " edited", Notes: pinned.Notes, SourceType: pinned.SourceType,
		Methods: pinned.Methods, Ingredients: pinned.Ingredients, CanonicalYield: pinned.CanonicalYield,
		ServingUnit: pinned.ServingUnit, Groups: pinned.Groups, MealSlots: pinned.MealSlots,
		AllergenEvidence: pinned.AllergenEvidence,
	})
	require.NoError(t, err)
	require.Equal(t, pinned.Revision+1, updated.Revision)

	reopenedDB, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = reopenedDB.Close() })
	_, savedJSON, err := internal.NewSQLiteRepository(reopenedDB, clock).Get(ctx, workspaceID)
	require.NoError(t, err)
	var saved internal.Draft
	require.NoError(t, json.Unmarshal([]byte(savedJSON), &saved))
	require.Len(t, saved.Occurrences, 1)
	require.Equal(t, candidate.RecipeId, saved.Occurrences[0].RecipeID)
	require.Equal(t, candidate.RecipeRevision, saved.Occurrences[0].RecipeRevision)
	reopenedRecipe, err := recipe.NewService(recipe.NewSQLiteRepository(reopenedDB, clock)).GetRevision(ctx, candidate.RecipeId, workspaceID, candidate.RecipeRevision)
	require.NoError(t, err)
	require.Equal(t, pinned.Name, reopenedRecipe.Name)
}

func TestFirstRunPlanningUsesVeganBaselineBeforeSetupIsSaved(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "nooch-first-run.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	for _, schema := range []string{workspace.Schema(), catalog.Schema(), recipe.Schema(), internal.Schema(), profile.Schema(),
		nutrition.Schema(), inventory.Schema(), routine.Schema(), supplement.Schema()} {
		_, err = db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.Local)
	clock := schedule.NewFake(now)
	require.NoError(t, starter.EnsureDefault(ctx, db, clock))
	items, err := workspace.NewSQLiteRepository(db, clock).List(ctx, workspace.LocalOwnerSubject)
	require.NoError(t, err)
	require.Len(t, items, 1)
	workspaceID := items[0].ID

	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	profiles := profile.NewService(profile.NewSQLiteRepository(db, clock))
	plans := internal.NewSQLiteRepository(db, clock)
	handler := NewConnectHandler(workspaces, recipes, profiles, plans, nil, nil, nil)
	date := now.Format(time.DateOnly)
	generated, err := handler.GeneratePlan(ctx, connect.NewRequest(&v1.GeneratePlanRequest{
		WorkspaceId: workspaceID,
		MealSlots:   []*v1.MealSlot{{Date: date, SlotName: "breakfast", Mode: "flexible", Quantity: "1"}},
	}))
	require.NoError(t, err)
	var draft internal.Draft
	require.NoError(t, json.Unmarshal([]byte(generated.Msg.DraftJson), &draft))
	require.Len(t, draft.Occurrences, 1)

	explore, err := handler.ExploreRecipes(ctx, connect.NewRequest(&v1.ExploreRecipesRequest{
		WorkspaceId: workspaceID, RecommendationDate: date, RecommendationSlotName: "breakfast",
	}))
	require.NoError(t, err)
	require.False(t, explore.Msg.ProfileConfigured)
	require.NotEmpty(t, explore.Msg.Candidates)
	matchedGeneratedMeal := false
	for _, candidate := range explore.Msg.Candidates {
		if candidate.Name == draft.Occurrences[0].RecipeName {
			matchedGeneratedMeal = true
			explainsVeganDefault := false
			for _, reason := range candidate.FitReasons {
				if reason.Code == "setup_unconfigured" {
					explainsVeganDefault = true
					require.Contains(t, reason.Message, "vegan default")
				}
			}
			require.True(t, explainsVeganDefault, "unconfigured Explore result must disclose its vegan starting rules")
		}
	}
	require.True(t, matchedGeneratedMeal, "the generated breakfast must remain discoverable for the same slot")
}

func containsSlotReason(reasons []*v1.ExploreFitReason, code, text string) bool {
	for _, reason := range reasons {
		if reason.Code == code && strings.Contains(reason.Message, text) {
			return true
		}
	}
	return false
}
