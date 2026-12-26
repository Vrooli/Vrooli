package planning

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	"nutrition-planner/internal/jobs"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/routine"
	"nutrition-planner/internal/workspace"
)

// [REQ:JOB-004]
func TestScheduledWeekUsesNormalGeneratorAndLeavesAcceptedPlanUntouched(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	for _, schema := range []string{workspace.Schema(), recipe.Schema(), planning.Schema(), profile.Schema(), routine.Schema(), jobs.Schema()} {
		_, err := db.Exec(schema)
		require.NoError(t, err)
	}
	now := time.Date(2026, 11, 1, 15, 0, 0, 0, time.UTC)
	clock := schedule.NewFake(now)
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	w, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Scheduled draft test", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	r, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: w.ID, Name: "Test dinner", CanonicalYield: "1",
		Methods: []recipe.Method{{ID: "assembly", Name: "Assemble", PreparationMode: "assembly", Steps: []recipe.MethodStep{{ID: "serve", Instruction: "Serve"}}}},
	})
	require.NoError(t, err)
	plans := planning.NewSQLiteRepository(db, clock)
	seed, err := json.Marshal(planning.Draft{RunID: "accepted", Occurrences: []planning.Occurrence{{
		Date: "2026-11-02", SlotName: "dinner", Mode: "fixed", Locked: true, RecipeID: r.ID, RecipeName: r.Name, RecipeRevision: r.Revision, Quantity: "1",
	}}})
	require.NoError(t, err)
	originalRevision, err := plans.Apply(ctx, w.ID, 0, string(seed))
	require.NoError(t, err)
	_, original, err := plans.Get(ctx, w.ID)
	require.NoError(t, err)
	profiles := profile.NewService(profile.NewSQLiteRepository(db, clock))
	newProfileRevision, householdServings := int64(0), int32(2)
	_, err = profiles.Apply(ctx, profile.ApplyInput{WorkspaceID: w.ID, Preset: "everything", ExpectedRevision: &newProfileRevision, HouseholdServings: &householdServings})
	require.NoError(t, err)
	h := NewConnectHandler(workspaces, recipes, profiles, plans, nil, nil, nil)
	h.shoppingEvidence.Now = clock.Now
	store := jobs.NewWeeklyStore(db)
	require.NoError(t, store.SaveSchedule(ctx, jobs.WeeklySchedule{WorkspaceID: w.ID, Weekday: time.Sunday, LocalTime: "09:00", Timezone: "America/New_York", Enabled: true}, now))
	temporaryFailure := errors.New("planner temporarily unavailable")
	generate := h.RecurringGenerator(routine.NewSQLiteRepository(db, clock))
	require.ErrorIs(t, store.RunDue(ctx, now, func(ctx context.Context, workspace string, dates []string) (string, int64, error) {
		// A second worker arriving during the first attempt cannot generate twice.
		require.NoError(t, jobs.NewWeeklyStore(db).RunDue(ctx, now, func(context.Context, string, []string) (string, int64, error) {
			t.Fatal("concurrent attempt should not run")
			return "", 0, nil
		}))
		return "", 0, temporaryFailure
	}), temporaryFailure)
	missing, err := store.LatestDraft(ctx, w.ID)
	require.NoError(t, err)
	require.Nil(t, missing)
	require.NoError(t, store.RunDue(ctx, now.Add(time.Minute-time.Second), generate))
	missing, err = store.LatestDraft(ctx, w.ID)
	require.NoError(t, err)
	require.Nil(t, missing)
	require.NoError(t, store.RunDue(ctx, now.Add(time.Minute), generate))
	draft, err := store.LatestDraft(ctx, w.ID)
	require.NoError(t, err)
	require.NotNil(t, draft)
	require.Equal(t, originalRevision, draft.BaseRevision)
	require.Equal(t, "2026-11-02", draft.FromDate)
	var generated planning.Draft
	require.NoError(t, json.Unmarshal([]byte(draft.DraftJSON), &generated))
	require.NotEmpty(t, generated.RunID)
	require.NotEmpty(t, generated.Occurrences)
	require.True(t, generated.Occurrences[0].Locked)
	require.Empty(t, generated.Occurrences[0].HouseholdQuantity)
	require.Greater(t, len(generated.Occurrences), 1)
	for _, meal := range generated.Occurrences[1:] {
		require.Equal(t, "1", meal.Quantity)
		require.Equal(t, "2", meal.HouseholdQuantity)
	}
	require.Equal(t, originalRevision, draft.BaseRevision)
	currentRevision, current, err := plans.Get(ctx, w.ID)
	require.NoError(t, err)
	require.Equal(t, originalRevision, currentRevision)
	require.Equal(t, original, current)
	require.NoError(t, store.Dismiss(ctx, w.ID, draft.Period))
	require.NoError(t, store.RunDue(ctx, now.Add(2*time.Minute), generate))
	missing, err = store.LatestDraft(ctx, w.ID)
	require.NoError(t, err)
	require.Nil(t, missing)
}
