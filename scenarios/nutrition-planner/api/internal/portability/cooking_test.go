package portability

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"

	"nutrition-planner/internal/cooking"
	"nutrition-planner/internal/recipe"
)

// [REQ:PORT-006]
func TestCookingArchivePreservesFactsAndFreezesTimersAtCapture(t *testing.T) {
	ctx := context.Background()
	db := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(recipe.Schema), database.SchemaProviderFunc(cooking.Schema)))
	repo := cooking.NewSQLiteRepository(db)
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, schedule.System()))
	pin := func(workspace, id string) recipe.Recipe {
		t.Helper()
		methods := []recipe.Method{{ID: "stove", Name: "Stove", Steps: []recipe.MethodStep{
			{ID: "prep", Instruction: "Prepare."},
			{ID: "cook", Instruction: "Cook.", DependsOn: []string{"prep"}},
		}}}
		old, err := recipes.Create(ctx, recipe.CreateInput{ID: id, WorkspaceID: workspace, Name: "Original", Methods: methods})
		require.NoError(t, err)
		_, err = recipes.Update(ctx, recipe.UpdateInput{ID: id, WorkspaceID: workspace, ExpectedRevision: old.Revision, Name: "New recipe revision"})
		require.NoError(t, err)
		return old
	}
	const source, target = "source", "target"
	sourcePin := pin(source, "source-rice")
	targetPin := pin(target, "restored-rice")
	begin := time.Date(2026, 10, 3, 9, 0, 0, 0, time.UTC)
	running := cooking.Timer{ID: "waiting", StepID: "cook", DurationSeconds: 660, OriginalDurationSeconds: 600, StartedAt: begin.Add(4 * time.Minute), ElapsedSeconds: 23}
	alreadyPaused := cooking.Timer{ID: "stopped", StepID: "prep", DurationSeconds: 120, StartedAt: begin, PausedAt: begin.Add(time.Minute)}
	create := func(workspace, recipeID, id string) cooking.Session {
		t.Helper()
		s, err := repo.Create(ctx, cooking.Session{
			ID: id, WorkspaceID: workspace, RecipeID: recipeID, RecipeRevision: 1, MethodID: "stove",
			Scale: "2.5", CurrentStepIndex: 1, CompletedSteps: []string{"prep"}, Timers: []cooking.Timer{running, alreadyPaused}, StartedAt: begin,
		})
		require.NoError(t, err)
		return s
	}
	active := create(source, sourcePin.ID, "active")
	finished := create(source, sourcePin.ID, "finished")
	finished.Status, finished.FinishedAt = "finished", begin.Add(8*time.Minute)
	finished.ActualYield, finished.YieldUnit = "2.25", "bowls"
	finished, err := repo.Save(ctx, source, "finish", "finish-hash", finished, finished.Version)
	require.NoError(t, err)
	replaced := create(target, targetPin.ID, "replace-me")
	_, err = repo.Save(ctx, target, "old-progress", "old-hash", replaced, replaced.Version)
	require.NoError(t, err)

	snapshot, err := readCookingSnapshot(ctx, db, source)
	require.NoError(t, err)
	snapshot.CapturedAt = begin.Add(10 * time.Minute)
	require.Len(t, snapshot.Sessions, 2)
	body, err := json.Marshal(Recipe{ID: sourcePin.ID, Revision: sourcePin.Revision, Methods: sourcePin.Methods})
	require.NoError(t, err)
	envelope := Export{Records: []Record{{Kind: "workspace", ID: source}, {Kind: "recipe_revision", ID: sourcePin.ID, Revision: sourcePin.Revision, Data: body}}}
	require.NoError(t, appendCookingRecords(&envelope, source, snapshot))
	require.Equal(t, []string{cookingSessionRecordKind}, envelope.Manifest.RecordKinds)
	require.NoError(t, validateCookingReferences(envelope, source))

	// The archive records the running timer as it was at export. Pausing
	// applies to the restored state and never writes into the source.
	for _, record := range envelope.Records[2:] {
		row, capturedAt, err := readCookingRecord(record)
		require.NoError(t, err)
		require.Equal(t, snapshot.CapturedAt, capturedAt)
		require.Equal(t, running, row.Timers[0])
	}
	apply := func(envelope Export, remap map[string]string) error {
		t.Helper()
		tx, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer tx.Rollback()
		if err := replaceCookingRecords(ctx, tx, target, envelope, remap); err != nil {
			return err
		}
		return tx.Commit()
	}
	require.Error(t, apply(envelope, nil), "a source recipe ID must never resolve in the destination")
	require.NoError(t, apply(Export{}, nil), "older archives did not declare cooking records")
	untouched, err := repo.Get(ctx, target, replaced.ID)
	require.NoError(t, err)
	require.Equal(t, int64(2), untouched.Version)

	require.NoError(t, apply(envelope, map[string]string{sourcePin.ID: targetPin.ID}))
	restored, err := repo.Get(ctx, target, active.ID)
	require.NoError(t, err)
	require.Equal(t, targetPin.ID, restored.RecipeID)
	require.Equal(t, sourcePin.Revision, restored.RecipeRevision)
	require.Equal(t, active.MethodID, restored.MethodID)
	require.Equal(t, active.Scale, restored.Scale)
	require.Equal(t, active.CurrentStepIndex, restored.CurrentStepIndex)
	require.Equal(t, active.CompletedSteps, restored.CompletedSteps)
	require.Equal(t, active.StartedAt, restored.StartedAt)
	require.Equal(t, active.Version, restored.Version)
	require.Equal(t, snapshot.CapturedAt, restored.Timers[0].PausedAt)
	require.Equal(t, running.StartedAt, restored.Timers[0].StartedAt)
	require.Equal(t, running.ElapsedSeconds, restored.Timers[0].ElapsedSeconds)
	require.Equal(t, running.OriginalDurationSeconds, restored.Timers[0].OriginalDurationSeconds)
	require.Equal(t, alreadyPaused, restored.Timers[1])

	restoredFinished, err := repo.Get(ctx, target, finished.ID)
	require.NoError(t, err)
	require.Equal(t, "finished", restoredFinished.Status)
	require.Equal(t, finished.FinishedAt, restoredFinished.FinishedAt)
	require.Equal(t, finished.FinishedAt, restoredFinished.Timers[0].PausedAt)
	require.Equal(t, finished.ActualYield, restoredFinished.ActualYield)
	require.Equal(t, finished.YieldUnit, restoredFinished.YieldUnit)
	require.Equal(t, finished.Version, restoredFinished.Version)
	original, err := repo.Get(ctx, source, active.ID)
	require.NoError(t, err)
	require.True(t, original.Timers[0].PausedAt.IsZero())
	requireReceiptCount(t, db, target, 0)
	requireReceiptCount(t, db, source, 1)

	empty := Export{}
	require.NoError(t, appendCookingRecords(&empty, source, &CookingSnapshot{CapturedAt: snapshot.CapturedAt}))
	require.Equal(t, []string{cookingSessionRecordKind}, empty.Manifest.RecordKinds)
	require.NoError(t, apply(empty, nil), "a declared empty component explicitly clears cooking history")
	list, err := repo.List(ctx, target)
	require.NoError(t, err)
	require.Empty(t, list)
	sourceList, err := repo.List(ctx, source)
	require.NoError(t, err)
	require.Len(t, sourceList, 2)
}

func requireReceiptCount(t *testing.T, db *sql.DB, workspaceID string, expected int) {
	t.Helper()
	var count int
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM cooking_session_events WHERE workspace_id=?", workspaceID).Scan(&count))
	require.Equal(t, expected, count)
}

func TestCookingArchiveRejectsInvalidReferencesAndTimerFacts(t *testing.T) {
	now := time.Date(2026, 10, 3, 9, 0, 0, 0, time.UTC)
	s := cooking.Session{
		ID: "session", Version: 3, WorkspaceID: "source", RecipeID: "rice", RecipeRevision: 1, MethodID: "stove",
		Scale: "2", Status: "active", CurrentStepIndex: 1, CompletedSteps: []string{"chop"}, StartedAt: now, UpdatedAt: now,
		Timers: []cooking.Timer{{ID: "timer", StepID: "chop", DurationSeconds: 60, StartedAt: now, ElapsedSeconds: 3}},
	}
	rev, err := json.Marshal(Recipe{ID: "rice", Revision: 1, Methods: []recipe.Method{{ID: "stove", Steps: []recipe.MethodStep{{ID: "chop"}}}}})
	require.NoError(t, err)
	for _, test := range []struct {
		name, message string
		change        func(*cookingRecord)
	}{
		{"foreign workspace", "mismatched workspace", func(r *cookingRecord) { r.WorkspaceID = "elsewhere" }},
		{"missing revision", "unavailable pinned recipe revision", func(r *cookingRecord) { r.RecipeRevision = 4 }},
		{"missing method", "unavailable pinned recipe revision or method", func(r *cookingRecord) { r.MethodID = "oven" }},
		{"step index outside method", "progress outside its pinned method", func(r *cookingRecord) { r.CurrentStepIndex = 2 }},
		{"completion outside method", "completed step outside its pinned method", func(r *cookingRecord) { r.CompletedSteps = []string{"serve"} }},
		{"timer outside method", "timer outside its pinned method", func(r *cookingRecord) { r.Timers[0].StepID = "serve" }},
		{"negative duration", "invalid cooking timer", func(r *cookingRecord) { r.Timers[0].DurationSeconds = -1 }},
		{"missing capture time", "invalid cooking session timestamps", func(r *cookingRecord) { r.CapturedAt = time.Time{} }},
	} {
		t.Run(test.name, func(t *testing.T) {
			value := Export{Records: []Record{{Kind: "recipe_revision", ID: "rice", Revision: 1, Data: rev}}}
			require.NoError(t, appendCookingRecords(&value, "source", &CookingSnapshot{CapturedAt: now, Sessions: []cooking.Session{s}}))
			require.NoError(t, validateCookingReferences(value, "source"))
			row := &value.Records[1]
			var data cookingRecord
			require.NoError(t, json.Unmarshal(row.Data, &data))
			test.change(&data)
			row.Data, err = json.Marshal(data)
			require.NoError(t, err)
			require.ErrorContains(t, validateCookingReferences(value, "source"), test.message)
		})
	}
}
