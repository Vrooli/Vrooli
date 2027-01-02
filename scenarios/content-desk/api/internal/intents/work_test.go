package intents_test

import (
	"context"
	"database/sql"
	"testing"

	"content-desk/internal/artifacts"
	localdb "content-desk/internal/database"
	"content-desk/internal/intents"
	"content-desk/internal/review"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	dbtest "github.com/vrooli/api-core/databasetest"
)

func setupWork(t *testing.T) (context.Context, *sql.DB, artifacts.Repository, intents.WorkIntentService) {
	t.Helper()
	ctx := context.Background()
	db := dbtest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, db,
		database.SchemaProviderFunc(localdb.SystemSchema),
		database.SchemaProviderFunc(artifacts.Schema),
		database.SchemaProviderFunc(intents.Schema),
		database.SchemaProviderFunc(review.Schema),
	))
	_, err := db.ExecContext(ctx, `INSERT INTO drafts (id,campaign_id,post_type_id,body,status,created_at,updated_at) VALUES ('draft-work-1','','dev-log','private example body','draft','2026-07-01T00:00:00Z','2026-07-01T00:00:00Z')`)
	require.NoError(t, err)
	repo := artifacts.NewSQLiteRepository(db)
	_, err = repo.UpdateBody(ctx, "draft-work-1", "private example body")
	require.NoError(t, err)
	return ctx, db, repo, intents.NewWorkIntentService(db, source{repo})
}

func TestWorkIntentSnapshotIsVersionedAndWithdrawalIsReplayableTombstone(t *testing.T) {
	ctx, db, repo, service := setupWork(t)
	current, err := repo.GetCurrentRevision(ctx, "draft-work-1")
	require.NoError(t, err)
	effort := int32(35)
	input := intents.WorkIntentInput{
		DraftID: "draft-work-1", ExpectedSourceRevision: current.RevisionID,
		SemanticType: "review", WantedByDate: "2026-12-20", TimeZone: "America/New_York",
		RemainingEffortMinutes: &effort,
		PortfolioRef:           &intents.PortfolioRef{LineID: "O15", MilestoneID: "M3"},
		IdempotencyKey:         "work-create-1",
	}
	created, err := service.SaveWorkIntent(ctx, input)
	require.NoError(t, err)
	require.Equal(t, int64(1), created.Revision)
	require.Equal(t, "open", created.Status)
	require.False(t, created.Tombstone)
	require.Equal(t, "/content?workIntentId="+created.ID, created.OwnerRoute)
	require.Equal(t, "internal_project_metadata", created.PrivacyClass)
	require.NotContains(t, created.OwnerRoute, "private example body")
	require.NotContains(t, created.OwnerRoute, "allocation")

	replay, err := service.SaveWorkIntent(ctx, input)
	require.NoError(t, err)
	require.Equal(t, created.ID, replay.ID)
	require.Equal(t, created.Revision, replay.Revision)

	updatedInput := input
	updatedInput.ID = created.ID
	updatedInput.ExpectedWorkRevision = 1
	updatedInput.IdempotencyKey = "work-update-1"
	updatedInput.SemanticType = "prepare"
	updated, err := service.SaveWorkIntent(ctx, updatedInput)
	require.NoError(t, err)
	require.Equal(t, int64(2), updated.Revision)

	withdrawn, err := service.WithdrawWorkIntent(ctx, created.ID, 2, "work-withdraw-1")
	require.NoError(t, err)
	require.Equal(t, int64(3), withdrawn.Revision)
	require.Equal(t, "withdrawn", withdrawn.Status)
	require.True(t, withdrawn.Tombstone)
	withdrawReplay, err := service.WithdrawWorkIntent(ctx, created.ID, 2, "work-withdraw-1")
	require.NoError(t, err)
	require.Equal(t, withdrawn.Revision, withdrawReplay.Revision)

	snapshot, err := service.WorkIntentSnapshot(ctx)
	require.NoError(t, err)
	require.Equal(t, "marketing.work-intent", snapshot.Contract)
	require.Equal(t, 1, snapshot.Version)
	require.Equal(t, "content-desk", snapshot.SourceID)
	require.Equal(t, "3", snapshot.SourceRevision)
	require.Equal(t, "complete", snapshot.Completeness)
	require.Len(t, snapshot.Items, 1)
	require.True(t, snapshot.Items[0].Tombstone, "withdrawal remains explicit in complete owner projection")
	var storedEffort int
	var storedPortfolioRef string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT remaining_effort_minutes,portfolio_ref_json FROM marketing_work_intents WHERE id=?`, created.ID).Scan(&storedEffort, &storedPortfolioRef))
	require.Equal(t, 35, storedEffort, "source-owned effort remains durable but is absent from the projection")
	require.Contains(t, storedPortfolioRef, `"line_id":"O15"`, "source-owned Portfolio reference remains durable but is absent from the projection")

	var revisions, operations int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM marketing_work_intent_revisions`).Scan(&revisions))
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM marketing_work_intent_operations`).Scan(&operations))
	require.Equal(t, 3, revisions)
	require.Equal(t, 3, operations, "replay does not append a second revision or source change")
}

func TestWorkIntentSnapshotFailsInsteadOfReturningAnEmptyCompleteSnapshot(t *testing.T) {
	ctx, db, _, service := setupWork(t)
	require.NoError(t, db.Close())
	snapshot, err := service.WorkIntentSnapshot(ctx)
	require.Error(t, err)
	require.Empty(t, snapshot.Contract)
	require.Empty(t, snapshot.Completeness)
}
