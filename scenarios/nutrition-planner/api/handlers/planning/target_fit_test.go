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
	"nutrition-planner/internal/workspace"
)

func TestGeneratePlanSearchesStarterMealsAndRechecksRequiredBoundsOnApply(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "target-fit.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	today := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	clock := schedule.NewFake(today)
	for _, schema := range []string{workspace.Schema(), catalog.Schema(), recipe.Schema(), internal.Schema(),
		profile.Schema(), nutrition.Schema(), inventory.Schema(), routine.Schema()} {
		_, err := db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	_, err = starter.EnsureDemo(ctx, db, clock)
	require.NoError(t, err)
	id := starter.DemoWorkspaceID
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	plans := internal.NewSQLiteRepository(db, clock)
	h := NewConnectHandler(workspace.NewService(workspace.NewSQLiteRepository(db, clock)), recipes,
		profile.NewService(profile.NewSQLiteRepository(db, clock)), plans, nil, nil, nil, shopping.Evidence{Now: clock.Now})
	h.coverage = nutrition.NewSQLiteCoverageService(db, clock, recipes)
	testDay := today.AddDate(0, 0, 9)

	addTarget := func(idSuffix, nutrient, enforcement string, lower, upper decimalx.Decimal, date time.Time) {
		t.Helper()
		_, err := h.coverage.Targets.Create(ctx, nutrition.Target{ID: idSuffix, WorkspaceID: id, NutrientID: nutrient,
			Period: "local_day", Scope: "planned_day", Enforcement: enforcement, EffectiveFrom: date,
			Lower: lower, Upper: upper})
		require.NoError(t, err)
	}
	generate := func(date string, names ...string) (draftWithPrep, *v1.GeneratePlanResponse) {
		t.Helper()
		var slots []*v1.MealSlot
		for _, name := range names {
			slot := &v1.MealSlot{Date: date, SlotName: name, Mode: "flexible", Quantity: "1"}
			if name == "snack" {
				slot.Mode = "open"
			}
			slots = append(slots, slot)
		}
		response, err := h.GeneratePlan(ctx, connect.NewRequest(&v1.GeneratePlanRequest{WorkspaceId: id, MealSlots: slots, Seed: 1, EffortWeight: 1}))
		require.NoError(t, err)
		var draft draftWithPrep
		require.NoError(t, json.Unmarshal([]byte(response.Msg.DraftJson), &draft))
		require.Len(t, draft.NutritionFit, 1)
		return draft, response.Msg
	}
	apply := func(response *v1.GeneratePlanResponse) (*v1.ApplyPlanResponse, error) {
		t.Helper()
		applied, err := h.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{WorkspaceId: id,
			ExpectedRevision: response.CurrentRevision, DraftJson: response.DraftJson}))
		if err != nil {
			return nil, err
		}
		return applied.Msg, nil
	}

	h.coverage.TargetSearchClock = &steppingTargetSearchClock{now: today}
	base, _ := generate(testDay.Format(time.DateOnly), "breakfast", "lunch", "dinner")
	addTarget("test-protein", "protein", "required", decimalx.KnownInt(107), decimalx.KnownInt(110), testDay)
	timedOut, _ := generate(testDay.Format(time.DateOnly), "breakfast", "lunch", "dinner")
	require.Equal(t, base.Occurrences, timedOut.Occurrences)
	require.Equal(t, "required_conflict", timedOut.NutritionFit[0].Status)
	require.True(t, timedOut.NutritionFit[0].SearchLimited)
	require.Equal(t, "timed_out", timedOut.NutritionFit[0].Search.Outcome)

	h.coverage.TargetSearchClock = clock
	fit, draft := generate(testDay.Format(time.DateOnly), "breakfast", "lunch", "dinner")
	require.NotEqual(t, base.Occurrences, fit.Occurrences)
	fittedMeals := map[string]string{}
	fittedIDs := map[string]string{}
	for _, meal := range fit.Occurrences {
		fittedMeals[meal.SlotName] = meal.RecipeName
		fittedIDs[meal.SlotName] = meal.RecipeID
	}
	require.Equal(t, map[string]string{"breakfast": "Apple & walnut yogurt", "lunch": "Crispy tofu bowls", "dinner": "Lemon salmon plate"}, fittedMeals)
	repeated, _ := generate(testDay.Format(time.DateOnly), "breakfast", "lunch", "dinner")
	require.Equal(t, fit, repeated)
	for _, target := range fit.NutritionFit[0].Targets {
		if target.Enforcement == "required" {
			require.True(t, target.Complete)
			require.Equal(t, nutrition.Pass, target.Status)
			require.Equal(t, "107", target.Lower)
			require.Equal(t, "110", target.Upper)
		}
	}

	partial, _ := generate(testDay.Format(time.DateOnly), "breakfast", "lunch", "dinner", "snack")
	require.Equal(t, "incomplete", partial.NutritionFit[0].Status)
	if search := partial.NutritionFit[0].Search; search != nil {
		require.NotEqual(t, "infeasible", search.Outcome)
	}
	require.Empty(t, partial.Occurrences[3].RecipeID)
	for _, target := range partial.NutritionFit[0].Targets {
		if target.Enforcement == "required" {
			require.Equal(t, nutrition.Unknown, target.Status)
			require.False(t, target.Complete)
			require.Contains(t, strings.Join(target.Unresolved, " "), "snack")
			require.NotEqual(t, "unknown", target.Known)
		}
	}
	applied, err := apply(draft)
	require.NoError(t, err)
	require.NotContains(t, applied.PlanJson, nutrition.PlanTargetReferencePrefix)
	old, _ := generate(testDay.Format(time.DateOnly), "breakfast", "lunch", "dinner")
	require.Equal(t, fit.Occurrences, old.Occurrences)

	gapDay := testDay.AddDate(0, 0, 1)
	_, stale := generate(gapDay.Format(time.DateOnly), "breakfast", "lunch", "dinner")
	addTarget("test-upper", "protein", "required", decimalx.Unknown, decimalx.KnownInt(1), gapDay)
	_, err = apply(stale)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	// Two slots are fixed by the request. Evaluate every eligible choice for
	// dinner before proving that the required upper bound cannot be met.
	response, err := h.GeneratePlan(ctx, connect.NewRequest(&v1.GeneratePlanRequest{WorkspaceId: id,
		MealSlots: []*v1.MealSlot{
			{Date: gapDay.Format(time.DateOnly), SlotName: "breakfast", Mode: "fixed", Quantity: "1", LockedRecipeId: fittedIDs["breakfast"]},
			{Date: gapDay.Format(time.DateOnly), SlotName: "lunch", Mode: "fixed", Quantity: "1", LockedRecipeId: fittedIDs["lunch"]},
			{Date: gapDay.Format(time.DateOnly), SlotName: "dinner", Mode: "flexible", Quantity: "1"},
		}, Seed: 1, EffortWeight: 1}))
	require.NoError(t, err)
	var incompatible draftWithPrep
	require.NoError(t, json.Unmarshal([]byte(response.Msg.DraftJson), &incompatible))
	require.Equal(t, "required_conflict", incompatible.NutritionFit[0].Status)
	require.False(t, incompatible.NutritionFit[0].SearchLimited)
	require.Equal(t, "infeasible", incompatible.NutritionFit[0].Search.Outcome)
	_, err = apply(response.Msg)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	// A recorded slot remains present and pinned, even when omitted in the request.
	history, _ := generate(today.Format(time.DateOnly), "dinner")
	var retained *internal.Occurrence
	for i, item := range history.Occurrences {
		if item.SlotName == "breakfast" {
			retained = &history.Occurrences[i]
		}
	}
	require.NotNil(t, retained)
	require.Equal(t, "Apple & walnut yogurt", retained.RecipeName)
	require.EqualValues(t, 1, retained.RecipeRevision)
}

type steppingTargetSearchClock struct{ now time.Time }

func (c *steppingTargetSearchClock) Now() time.Time {
	current := c.now
	c.now = c.now.Add(time.Minute)
	return current
}
