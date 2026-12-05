package planning

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	_ "modernc.org/sqlite"

	"nutrition-planner/internal/cost"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/money"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/routine"
	"nutrition-planner/internal/shopping"
	"nutrition-planner/internal/workspace"
)

func TestManualAndRecurringDraftsUseDurablePriorityWeights(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "priorities.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	for _, schema := range []string{workspace.Schema(), profile.Schema(), recipe.Schema(), internal.Schema(), routine.Schema()} {
		_, err := db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	clock := schedule.NewFake(now)
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	home, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Home", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)
	profiles := profile.NewService(profile.NewSQLiteRepository(db, clock))
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	_, err = recipes.Create(ctx, recipe.CreateInput{
		WorkspaceID: home.ID, Name: "Beans",
		Methods: []recipe.Method{{ID: "assemble", Name: "Assemble", PreparationMode: "assembly"}},
	})
	require.NoError(t, err)
	h := NewConnectHandler(workspaces, recipes, profiles, internal.NewSQLiteRepository(db, clock), nil, nil, nil, shopping.Evidence{Now: clock.Now})
	dates := []string{"2026-12-01"}
	manual := func(useProfile bool) internal.Draft {
		t.Helper()
		result, err := h.GeneratePlan(ctx, connect.NewRequest(&v1.GeneratePlanRequest{
			WorkspaceId: home.ID, Dates: dates, UseProfilePriorities: useProfile, CostWeight: 1,
		}))
		require.NoError(t, err)
		var draft internal.Draft
		require.NoError(t, json.Unmarshal([]byte(result.Msg.DraftJson), &draft))
		return draft
	}

	require.InDelta(t, .33, manual(true).Evaluation.Score, .0001)
	saved, err := profiles.Apply(ctx, profile.ApplyInput{WorkspaceID: home.ID, CostWeight: .2, EffortWeight: .8})
	require.NoError(t, err)
	draft := manual(true)
	require.InDelta(t, .8, draft.Evaluation.Score, .0001)
	require.Contains(t, draft.InputReferences, "profile:1")
	require.EqualValues(t, 1, saved.Revision)
	require.InDelta(t, 0, manual(false).Evaluation.Score, .0001)

	run := h.RecurringGenerator(routine.NewSQLiteRepository(db, clock))
	draftJSON, _, err := run(ctx, home.ID, dates)
	require.NoError(t, err)
	var recurring internal.Draft
	require.NoError(t, json.Unmarshal([]byte(draftJSON), &recurring))
	require.InDelta(t, .8, recurring.Evaluation.Score, .0001)
	require.Contains(t, recurring.InputReferences, "profile:1")
}

// [REQ:PLAN-006]
func TestTemporaryPriorityScopesUsePrepAndPortionEvidence(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "priority-scopes.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	for _, schema := range []string{workspace.Schema(), profile.Schema(), recipe.Schema(), internal.Schema(), routine.Schema(), cost.Schema()} {
		_, err := db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	clock := schedule.NewFake(time.Date(2026, 11, 30, 23, 0, 0, 0, time.UTC))
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	home, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Home", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)
	profiles := profile.NewService(profile.NewSQLiteRepository(db, clock))
	baseline, err := profiles.Apply(ctx, profile.ApplyInput{WorkspaceID: home.ID, CostWeight: 1})
	require.NoError(t, err)
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	prices := cost.NewSQLiteRepository(db)
	addPrice := func(id, ingredient string, cents int64) {
		t.Helper()
		price, err := money.New(cents, "USD", 2)
		require.NoError(t, err)
		_, err = prices.Create(ctx, cost.Observation{ID: id, WorkspaceID: home.ID, ItemID: ingredient, PackageAmount: decimalx.KnownInt(100), PackageUnit: "g", Price: price, ObservedAt: clock.Now(), Available: true, Source: "test price"})
		require.NoError(t, err)
	}
	addRecipe := func(name, ingredient string, minutes int32) recipe.Recipe {
		t.Helper()
		passive := int32(0)
		item, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: home.ID, Name: name, CanonicalYield: "1",
			Ingredients: []recipe.Ingredient{{ID: ingredient, Name: ingredient, Amount: "100", Unit: "g"}},
			Methods: []recipe.Method{{ID: "assemble", Name: "Assemble", PreparationMode: "assembly", Steps: []recipe.MethodStep{
				{ID: "mix", Title: "Mix", Inputs: []string{ingredient}, ActiveMinutes: &minutes, PassiveMinutes: &passive},
			}}},
		})
		require.NoError(t, err)
		return item
	}
	budget := addRecipe("Slow bean stew", "beans", 35)
	quick := addRecipe("Quick lentil salad", "lentils", 5)
	addPrice("beans-price", "beans", 200)
	addPrice("lentils-price", "lentils", 500)

	h := NewConnectHandler(workspaces, recipes, profiles, internal.NewSQLiteRepository(db, clock), nil, nil, nil, shopping.Evidence{Now: clock.Now, Costs: prices})
	generate := func(date, slot string) (*v1.GeneratePlanResponse, internal.Draft) {
		t.Helper()
		result, err := h.GeneratePlan(ctx, connect.NewRequest(&v1.GeneratePlanRequest{WorkspaceId: home.ID, UseProfilePriorities: true,
			MealSlots: []*v1.MealSlot{{Date: date, SlotName: slot, Mode: "flexible", Quantity: "1"}},
		}))
		require.NoError(t, err)
		var draft internal.Draft
		require.NoError(t, json.Unmarshal([]byte(result.Msg.DraftJson), &draft))
		require.Len(t, draft.Occurrences, 1)
		return result.Msg, draft
	}
	apply := func(draft *v1.GeneratePlanResponse) error {
		_, err := h.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{WorkspaceId: home.ID, ExpectedRevision: draft.CurrentRevision, DraftJson: draft.DraftJson}))
		return err
	}

	baselineRaw, baselineDraft := generate("2026-11-30", "dinner")
	require.Equal(t, budget.ID, baselineDraft.Occurrences[0].RecipeID)
	require.True(t, baselineDraft.Evaluation.Complete)
	require.NoError(t, apply(baselineRaw))

	mode := &profile.TemporaryPriorities{FromDate: "2026-11-30", SlotName: "dinner", TimeZone: "America/New_York", EffortWeight: 1}
	current, err := profiles.SetTemporaryPriorities(ctx, home.ID, baseline.Revision, mode)
	require.NoError(t, err)
	require.Equal(t, baseline.CostWeight, current.CostWeight)
	review, active := generate("2026-11-30", "dinner")
	require.Equal(t, quick.ID, active.Occurrences[0].RecipeID)
	require.Contains(t, active.Occurrences[0].Reason, "Temporary planning priorities")
	_, outsideSlot := generate("2026-11-30", "lunch")
	require.Equal(t, budget.ID, outsideSlot.Occurrences[0].RecipeID)
	_, outsideDate := generate("2026-12-01", "dinner")
	require.Equal(t, budget.ID, outsideDate.Occurrences[0].RecipeID)

	explore, err := h.ExploreRecipes(ctx, connect.NewRequest(&v1.ExploreRecipesRequest{WorkspaceId: home.ID, RecommendationDate: "2026-11-30", RecommendationSlotName: "dinner"}))
	require.NoError(t, err)
	require.Equal(t, quick.ID, explore.Msg.Candidates[0].RecipeId)
	_, err = h.PreviewSwap(ctx, connect.NewRequest(&v1.PreviewSwapRequest{WorkspaceId: home.ID, ExpectedRevision: 1, Date: "2026-11-30", SlotName: "dinner", ReplacementRecipeId: quick.ID}))
	require.NoError(t, err)

	clock.Advance(2 * time.Hour)
	_, afterServerMidnight := generate("2026-11-30", "dinner")
	require.Equal(t, quick.ID, afterServerMidnight.Occurrences[0].RecipeID)
	clock.Advance(5 * time.Hour)
	err = apply(review)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	require.ErrorContains(t, err, "covered by temporary priorities has ended")
	priceReview, afterExpiry := generate("2026-12-01", "dinner")
	require.Equal(t, budget.ID, afterExpiry.Occurrences[0].RecipeID)
	addPrice("lentils-fresh", "lentils", 100)
	err = apply(priceReview)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	require.ErrorContains(t, err, "portion-price evidence changed")

	mode = &profile.TemporaryPriorities{FromDate: "2026-12-01", ThroughDate: "2026-12-02", EffortWeight: 1}
	_, err = profiles.SetTemporaryPriorities(ctx, home.ID, current.Revision, mode)
	require.NoError(t, err)
	run := h.RecurringGenerator(routine.NewSQLiteRepository(db, clock))
	draftJSON, _, err := run(ctx, home.ID, []string{"2026-12-01", "2026-12-02"})
	require.NoError(t, err)
	var recurring internal.Draft
	require.NoError(t, json.Unmarshal([]byte(draftJSON), &recurring))
	require.Len(t, recurring.Occurrences, 2)
	for _, meal := range recurring.Occurrences {
		require.Equal(t, quick.ID, meal.RecipeID)
		require.Contains(t, meal.Reason, "Temporary planning priorities")
	}
}
