package planning

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	profilev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/profile"
	profilehandler "nutrition-planner/handlers/profile"
	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/nutrition"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/routine"
	"nutrition-planner/internal/shopping"
	"nutrition-planner/internal/starter"
	"nutrition-planner/internal/supplement"
	"nutrition-planner/internal/workspace"
)

func TestHouseholdServingsScalePrepAndLeavePersonalNutritionUnchanged(t *testing.T) {
	// [REQ:KIT-008]
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "household.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	localDate := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	day := localDate.AddDate(0, 0, 5)
	date := day.Format(time.DateOnly)
	clock := schedule.NewFake(localDate)
	for _, schema := range []string{workspace.Schema(), catalog.Schema(), recipe.Schema(), internal.Schema(), profile.Schema(), nutrition.Schema(), inventory.Schema(), routine.Schema(), supplement.Schema()} {
		_, err := db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	require.NoError(t, starter.EnsureDefault(ctx, db, clock))
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	owned, err := workspaces.List(ctx, workspace.LocalOwnerSubject)
	require.NoError(t, err)
	require.Len(t, owned, 1)
	id := owned[0].ID
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	profiles := profile.NewService(profile.NewSQLiteRepository(db, clock))
	profileAPI := profilehandler.NewConnectHandler(profiles, workspaces, recipes, nil)
	plans := internal.NewSQLiteRepository(db, clock)
	h := NewConnectHandler(workspaces, recipes, profiles, plans, nil, nil, nil, shopping.Evidence{Now: clock.Now})
	h.coverage = nutrition.NewSQLiteCoverageService(db, clock, recipes)
	appliances := []string{"stove", "oven"}
	initialProfile, err := profileAPI.ApplyProfile(ctx, connect.NewRequest(&profilev1.ApplyProfileRequest{
		WorkspaceId: id, Preset: "everything", Appliances: appliances,
	}))
	require.NoError(t, err)
	require.EqualValues(t, 1, initialProfile.Msg.Profile.GetHouseholdServings())
	_, err = h.coverage.Targets.Create(ctx, nutrition.Target{ID: "protein-goal", WorkspaceID: id, NutrientID: "protein",
		Period: "local_day", Scope: "planned_day", Enforcement: "preferred", EffectiveFrom: localDate,
		Lower: decimalx.KnownInt(30), Upper: decimalx.Unknown})
	require.NoError(t, err)

	generate := func() (draftWithPrep, *v1.GeneratePlanResponse) {
		t.Helper()
		response, err := h.GeneratePlan(ctx, connect.NewRequest(&v1.GeneratePlanRequest{WorkspaceId: id,
			MealSlots: []*v1.MealSlot{{Date: date, SlotName: "dinner", Mode: "flexible", Quantity: "1"}}, Seed: 1,
		}))
		require.NoError(t, err)
		var result draftWithPrep
		require.NoError(t, json.Unmarshal([]byte(response.Msg.DraftJson), &result))
		require.Len(t, result.Occurrences, 1)
		return result, response.Msg
	}
	apply := func(draft *v1.GeneratePlanResponse) (*connect.Response[v1.ApplyPlanResponse], error) {
		t.Helper()
		return h.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{WorkspaceId: id, ExpectedRevision: draft.CurrentRevision, DraftJson: draft.DraftJson}))
	}
	groceries := func(revision int64) map[string]string {
		t.Helper()
		response, err := h.GetShoppingPreview(ctx, connect.NewRequest(&v1.GetShoppingPreviewRequest{WorkspaceId: id,
			ExpectedRevision: revision, FromDate: date, ToDate: date,
		}))
		require.NoError(t, err)
		result := map[string]string{}
		for _, line := range response.Msg.Lines {
			result[line.Key] = line.Need
		}
		require.NotEmpty(t, result)
		return result
	}
	savedDraft := func() draftWithPrep {
		t.Helper()
		response, err := h.GetPlan(ctx, connect.NewRequest(&v1.GetPlanRequest{WorkspaceId: id, FromDate: date, ToDate: date}))
		require.NoError(t, err)
		var draft draftWithPrep
		require.NoError(t, json.Unmarshal([]byte(response.Msg.DraftJson), &draft))
		return draft
	}
	coverage := func(draft internal.Draft) nutrition.DailyCoverage {
		t.Helper()
		rows, err := h.coverage.Analyze(ctx, id, draft, day, day, localDate)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		return rows[0]
	}

	initial, pending := generate()
	require.Empty(t, initial.Occurrences[0].HouseholdQuantity)
	_, err = apply(pending)
	require.NoError(t, err)
	before := savedDraft()
	beforeShopping := groceries(1)
	targetsBefore, err := h.coverage.Targets.List(ctx, id)
	require.NoError(t, err)

	one, two, initialRevision := int32(1), int32(2), initialProfile.Msg.Profile.Revision
	request := &profilev1.ApplyProfileRequest{WorkspaceId: id, ExpectedRevision: &initialRevision, Preset: "everything", Appliances: appliances, HouseholdServings: &two}
	profileResponse, err := profileAPI.ApplyProfile(ctx, connect.NewRequest(request))
	require.NoError(t, err)
	require.Equal(t, two, profileResponse.Msg.Profile.GetHouseholdServings())
	request.HouseholdServings = &one
	_, err = profileAPI.ApplyProfile(ctx, connect.NewRequest(request))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))

	require.Equal(t, before.Occurrences, savedDraft().Occurrences)
	require.Equal(t, beforeShopping, groceries(1))
	_, err = apply(&v1.GeneratePlanResponse{CurrentRevision: 1, DraftJson: pending.DraftJson})
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))

	draft, review := generate()
	meal := draft.Occurrences[0]
	require.Equal(t, before.Occurrences[0].RecipeID, meal.RecipeID)
	require.Equal(t, "1", meal.Quantity)
	require.Equal(t, "2", meal.HouseholdQuantity)
	require.Equal(t, "2", draft.Prep.Days[0].Meals[0].HouseholdPortions)
	require.Equal(t, initial.NutritionFit, draft.NutritionFit)
	require.NotEmpty(t, initial.NutritionFit[0].Targets)
	require.Equal(t, "30", initial.NutritionFit[0].Targets[0].Lower)
	_, err = apply(review)
	require.NoError(t, err)
	after := savedDraft()
	require.Equal(t, "2", after.Occurrences[0].HouseholdQuantity)
	require.Equal(t, coverage(before.Draft), coverage(after.Draft))
	targetsAfter, err := h.coverage.Targets.List(ctx, id)
	require.NoError(t, err)
	require.Equal(t, targetsBefore, targetsAfter)
	afterShopping := groceries(2)
	require.Len(t, afterShopping, len(beforeShopping))
	for key, need := range beforeShopping {
		amount, unit, _ := strings.Cut(need, " ")
		value, err := decimalx.Parse(amount)
		require.NoError(t, err)
		double, err := decimalx.Mul(value, decimalx.KnownInt(2))
		require.NoError(t, err)
		require.Equal(t, double.String()+" "+unit, afterShopping[key])
	}

	err = h.coverage.MealIntakes.Set(ctx, id, 2, nutrition.MealIntake{
		Date: date, SlotName: "dinner", RecipeID: meal.RecipeID, RecipeRevision: meal.RecipeRevision,
		Quantity: decimalx.KnownInt(1), RemainingQuantity: decimalx.KnownInt(0),
	})
	require.NoError(t, err)
	intake := coverage(after.Draft)
	require.Len(t, intake.MealIntakes, 1)
	require.Equal(t, "1", intake.MealIntakes[0].Quantity.String())
	require.Equal(t, coverage(before.Draft), intake)

	options, err := h.ExploreRecipes(ctx, connect.NewRequest(&v1.ExploreRecipesRequest{WorkspaceId: id, RecommendationDate: date, RecommendationSlotName: "dinner"}))
	require.NoError(t, err)
	require.Equal(t, two, options.Msg.GetHouseholdServings())
	var replacement string
	for _, item := range options.Msg.Candidates {
		if item.RecipeId != meal.RecipeID {
			replacement = item.RecipeId
			break
		}
	}
	require.NotEmpty(t, replacement)
	swap, err := h.PreviewSwap(ctx, connect.NewRequest(&v1.PreviewSwapRequest{
		WorkspaceId: id, ExpectedRevision: 2, Date: date, SlotName: "dinner", ReplacementRecipeId: replacement,
	}))
	require.NoError(t, err)
	var preview internal.SwapPreview
	require.NoError(t, json.Unmarshal([]byte(swap.Msg.PreviewJson), &preview))
	require.Equal(t, replacement, preview.Draft.Occurrences[0].RecipeID)
	require.Equal(t, "1", preview.Draft.Occurrences[0].Quantity)
	require.Equal(t, "2", preview.Draft.Occurrences[0].HouseholdQuantity)
}
