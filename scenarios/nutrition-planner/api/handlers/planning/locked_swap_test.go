package planning

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	planningconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning/planning_v1connect"
	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/eligibility"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/nutrition"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/routine"
	"nutrition-planner/internal/shopping"
	"nutrition-planner/internal/supplement"
	"nutrition-planner/internal/workspace"
)

type lockedSwapTestRepository struct {
	internal.Repository
	beforeGuard atomic.Pointer[func(context.Context) error]
}

func (r *lockedSwapTestRepository) ApplyWithGuard(ctx context.Context, id string, expected int64, raw string, guard func(context.Context, database.SQLExecutor) error) (int64, error) {
	if hook := r.beforeGuard.Load(); hook != nil {
		if err := (*hook)(ctx); err != nil {
			return 0, err
		}
	}
	return r.Repository.(internal.GuardedApplyRepository).ApplyWithGuard(ctx, id, expected, raw, guard)
}

// [REQ:WS-007]
func TestMountedLockedSwapRepairPreservesOtherMealsAndChecksIntakeAtCommit(t *testing.T) {
	ctx := context.Background()
	clock := schedule.NewFake(time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC))
	date := func(days int) string { return clock.Now().AddDate(0, 0, days).Format(time.DateOnly) }
	past, today, recordedDate, future, sibling := date(-1), date(0), date(1), date(8), date(9)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "locked-swap.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	for _, schema := range []string{
		workspace.Schema(), recipe.Schema(), internal.Schema(), profile.Schema(), nutrition.Schema(), inventory.Schema(), catalog.Schema(), routine.Schema(), supplement.Schema(),
	} {
		_, err := db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	w, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Rule review", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	profiles := profile.NewService(profile.NewSQLiteRepository(db, clock))
	proposed, err := profiles.Apply(ctx, profile.ApplyInput{WorkspaceID: w.ID, Preset: "everything", Allergies: []string{"soy"}})
	require.NoError(t, err)
	methods := []recipe.Method{{ID: "serve", Name: "Serve", PreparationMode: eligibility.PreparationReadyToEat}}
	add := func(name, soy string) recipe.Recipe {
		t.Helper()
		item, err := recipes.Create(ctx, recipe.CreateInput{
			WorkspaceID: w.ID, Name: name, Methods: methods, AllergenEvidence: map[string]string{"soy": soy},
		})
		require.NoError(t, err)
		return item
	}
	tofu := add("Pinned tofu", string(eligibility.DeclaredPresent))
	rice := add("Rice", string(eligibility.DeclaredAbsent))
	unknown := add("Unverified lunch", string(eligibility.Unknown))
	unsafe := add("Another tofu meal", string(eligibility.DeclaredPresent))
	occurrence := func(date string) internal.Occurrence {
		return internal.Occurrence{Date: date, SlotName: "dinner", RecipeID: tofu.ID, RecipeRevision: tofu.Revision,
			RecipeName: tofu.Name, Locked: true, Mode: "flexible", Quantity: "1"}
	}
	plans := &lockedSwapTestRepository{Repository: internal.NewSQLiteRepository(db, clock)}
	plan := internal.Draft{
		InputReferences: []string{"profile:0", "recipe:" + tofu.ID + ":1"},
		Occurrences:     []internal.Occurrence{occurrence(past), occurrence(today), occurrence(recordedDate), occurrence(future), occurrence(sibling)},
		Unresolved: []internal.Unresolved{
			{Date: future, SlotName: "dinner", Code: "locked_recipe_ineligible"},
			{Date: sibling, SlotName: "dinner", Code: "locked_recipe_ineligible"},
		},
	}
	encoded, err := json.Marshal(plan)
	require.NoError(t, err)
	base, err := plans.Apply(ctx, w.ID, 0, string(encoded))
	require.NoError(t, err)
	coverage := nutrition.NewSQLiteCoverageService(db, clock, recipes)
	half, err := decimalx.Parse("0.5")
	require.NoError(t, err)
	record := func(ctx context.Context, target string) error {
		return coverage.MealIntakes.Set(ctx, w.ID, base, nutrition.MealIntake{
			Date: target, SlotName: "dinner", RecipeID: tofu.ID, RecipeRevision: tofu.Revision, Quantity: half, RemainingQuantity: half,
		})
	}
	require.NoError(t, record(ctx, past))
	require.NoError(t, record(ctx, recordedDate))
	h := NewConnectHandler(workspaces, recipes, profiles, plans, nil, nil, nil, shopping.Evidence{Now: clock.Now})
	h.coverage = coverage
	path, handler := planningconnect.NewPlanningServiceHandler(h)
	routes := http.NewServeMux()
	routes.Handle(path, handler)
	server := httptest.NewServer(routes)
	t.Cleanup(server.Close)
	client := planningconnect.NewPlanningServiceClient(server.Client(), server.URL)

	preview := func(req *v1.PreviewSwapRequest) (internal.SwapPreview, error) {
		t.Helper()
		result, err := client.PreviewSwap(ctx, connect.NewRequest(req))
		var decoded internal.SwapPreview
		if err == nil {
			require.Equal(t, base, result.Msg.Revision)
			require.Equal(t, []string{req.Date}, result.Msg.AffectedDates)
			require.NoError(t, json.Unmarshal([]byte(result.Msg.PreviewJson), &decoded))
		}
		return decoded, err
	}
	apply := func(draft internal.Draft) (*connect.Response[v1.ApplyPlanResponse], error) {
		t.Helper()
		raw, err := json.Marshal(draft)
		require.NoError(t, err)
		return client.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{WorkspaceId: w.ID, ExpectedRevision: base, DraftJson: string(raw)}))
	}
	request := &v1.PreviewSwapRequest{WorkspaceId: w.ID, ExpectedRevision: base, Date: future, SlotName: "dinner", ReplacementRecipeId: rice.ID}
	_, err = preview(request)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	require.ErrorContains(t, err, "is locked")
	_, err = recipes.Update(ctx, recipe.UpdateInput{
		WorkspaceID: w.ID, ID: tofu.ID, ExpectedRevision: tofu.Revision, Name: "Edited without soy",
		Methods: methods, AllergenEvidence: map[string]string{"soy": string(eligibility.DeclaredAbsent)},
	})
	require.NoError(t, err)
	request.UnlockSelected, request.ReplaceMatchingFuture = true, true
	_, err = preview(request)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	request.ReplaceMatchingFuture = false
	for _, target := range []string{past, recordedDate} {
		request.Date = target
		_, err = preview(request)
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	}
	request.Date = future
	for _, id := range []string{unknown.ID, unsafe.ID} {
		request.ReplacementRecipeId = id
		_, err = preview(request)
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	}
	request.ReplacementRecipeId, request.Date = rice.ID, today
	concurrent, err := preview(request)
	require.NoError(t, err)
	// Place intake after all handler validations and immediately before the
	// repository begins its guarded apply. An early/fresh read cannot catch it.
	var guardReached atomic.Bool
	recordBeforeGuard := func(ctx context.Context) error {
		guardReached.Store(true)
		return record(ctx, today)
	}
	plans.beforeGuard.Store(&recordBeforeGuard)
	_, err = apply(concurrent.Draft)
	require.True(t, guardReached.Load())
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	require.ErrorContains(t, err, "recorded intake")
	plans.beforeGuard.Store(nil)
	beforeRevision, beforeRaw, err := plans.Get(ctx, w.ID)
	require.NoError(t, err)
	require.Equal(t, base, beforeRevision)
	var before internal.Draft
	require.NoError(t, json.Unmarshal([]byte(beforeRaw), &before))
	require.Equal(t, tofu.ID, before.Occurrences[1].RecipeID)
	require.True(t, before.Occurrences[1].Locked)
	beforeIntakes, err := coverage.MealIntakes.List(ctx, w.ID, past, sibling)
	require.NoError(t, err)
	require.Len(t, beforeIntakes, 3)

	request.Date = future
	review, err := preview(request)
	require.NoError(t, err)
	require.Len(t, review.Changes, 1)
	require.Equal(t, tofu.Revision, review.Changes[0].BeforeRevision)
	require.False(t, review.Draft.Occurrences[3].Locked)
	require.Equal(t, before.Occurrences[4], review.Draft.Occurrences[4])
	require.Len(t, review.Draft.Unresolved, 1)
	require.Equal(t, sibling, review.Draft.Unresolved[0].Date)
	stillBase, stillRaw, err := plans.Get(ctx, w.ID)
	require.NoError(t, err)
	require.Equal(t, base, stillBase)
	require.Equal(t, beforeRaw, stillRaw)

	forged := review.Draft
	forged.Occurrences = append([]internal.Occurrence(nil), review.Draft.Occurrences...)
	forged.Occurrences[4].Locked = false
	_, err = apply(forged)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))

	newRules, err := profiles.Apply(ctx, profile.ApplyInput{
		WorkspaceID: w.ID, ExpectedRevision: &proposed.Revision, Preset: "everything", Allergies: []string{"soy", "rice"},
	})
	require.NoError(t, err)
	_, err = apply(review.Draft)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	_, err = preview(request)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	restoredRules, err := profiles.Apply(ctx, profile.ApplyInput{
		WorkspaceID: w.ID, ExpectedRevision: &newRules.Revision, Preset: "everything", Allergies: []string{"soy"},
	})
	require.NoError(t, err)

	review, err = preview(request)
	require.NoError(t, err)
	changeRulesBeforeGuard := func(ctx context.Context) error {
		_, err := profiles.Apply(ctx, profile.ApplyInput{
			WorkspaceID: w.ID, ExpectedRevision: &restoredRules.Revision, Preset: "everything", Allergies: []string{"soy", "rice"},
		})
		return err
	}
	plans.beforeGuard.Store(&changeRulesBeforeGuard)
	_, err = apply(review.Draft)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	require.ErrorContains(t, err, "food rules changed")
	plans.beforeGuard.Store(nil)
	unchangedRevision, unchangedRaw, err := plans.Get(ctx, w.ID)
	require.NoError(t, err)
	require.Equal(t, base, unchangedRevision)
	require.Equal(t, beforeRaw, unchangedRaw)
	_, err = profiles.Apply(ctx, profile.ApplyInput{WorkspaceID: w.ID, Preset: "everything", Allergies: []string{"soy"}})
	require.NoError(t, err)

	review, err = preview(request)
	require.NoError(t, err)
	applied, err := apply(review.Draft)
	require.NoError(t, err)
	require.Equal(t, base+1, applied.Msg.Revision)
	require.NotContains(t, applied.Msg.PlanJson, lockedSwapImpact)
	// The ordinary apply-receipt path also handles a retried confirmation.
	retried, err := apply(review.Draft)
	require.NoError(t, err)
	require.Equal(t, applied.Msg.Revision, retried.Msg.Revision)
	afterRevision, afterRaw, err := plans.Get(ctx, w.ID)
	require.NoError(t, err)
	require.Equal(t, base+1, afterRevision)
	require.False(t, strings.Contains(afterRaw, lockedSwapImpact))
	var after internal.Draft
	require.NoError(t, json.Unmarshal([]byte(afterRaw), &after))
	require.Equal(t, review.Draft.Occurrences[3], after.Occurrences[3])
	require.Equal(t, before.Occurrences[:3], after.Occurrences[:3])
	require.Equal(t, before.Occurrences[4:], after.Occurrences[4:])
	require.Equal(t, review.Draft.Unresolved, after.Unresolved)
	afterIntakes, err := coverage.MealIntakes.List(ctx, w.ID, past, sibling)
	require.NoError(t, err)
	require.Equal(t, beforeIntakes, afterIntakes)
}
