package artifacts

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	internalartifacts "content-desk/internal/artifacts"
	"content-desk/internal/campaigns"
	"content-desk/internal/claims"
	"content-desk/internal/posttypes"
	"content-desk/internal/projects"
	reviewrepo "content-desk/internal/review"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	artifacts "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts"
	artifactsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts/artifacts_v1connect"
)

func TestGuardedDraftReturn(t *testing.T) {
	ctx := context.Background()
	db := openWorkflowDatabase(t, filepath.Join(t.TempDir(), "return.db"))
	require.NoError(t, database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(internalartifacts.Schema), database.SchemaProviderFunc(campaigns.Schema), database.SchemaProviderFunc(claims.Schema), database.SchemaProviderFunc(projects.Schema), database.SchemaProviderFunc(posttypes.Schema), database.SchemaProviderFunc(reviewrepo.Schema)))
	_, err := db.ExecContext(ctx, `UPDATE post_types SET status='active' WHERE id='dev-log'`)
	require.NoError(t, err)
	repo := internalartifacts.NewSQLiteRepository(db)
	queue := &localQueue{}
	_, h := artifactsconnect.NewArtifactsServiceHandler(handler{repo: repo, submitter: queue})
	server := httptest.NewServer(h)
	defer server.Close()
	client := artifactsconnect.NewArtifactsServiceClient(http.DefaultClient, server.URL)
	created, err := client.CreateDraft(ctx, connect.NewRequest(&artifacts.CreateDraftRequest{PostTypeId: "dev-log", Body: "Source", Channel: "linkedin", Format: "post"}))
	require.NoError(t, err)
	id := created.Msg.Draft.Id
	current, err := client.GetDraftCurrentRevision(ctx, connect.NewRequest(&artifacts.GetDraftCurrentRevisionRequest{Id: id}))
	require.NoError(t, err)
	base := current.Msg.CurrentRevision
	submit := func(text, key, revision, hash string) (string, error) {
		result, err := client.UpdateDraftBody(ctx, connect.NewRequest(&artifacts.UpdateDraftBodyRequest{Body: text, Guard: &artifacts.DraftRevisionGuard{DraftId: id, RevisionId: revision, BodySha256: hash, IdempotencyKey: key}}))
		if err != nil {
			return "", err
		}
		require.Equal(t, id, result.Msg.Draft.Id)
		require.Equal(t, text, result.Msg.Draft.Body)
		require.Empty(t, result.Msg.Draft.CampaignId)
		return result.Msg.RevisionId, nil
	}
	_, err = submit("Other", "bad", base.RevisionId, "wrong")
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	revision, err := submit("New text", "key", base.RevisionId, base.BodySha256)
	require.NoError(t, err)
	require.NotEmpty(t, revision)
	retry, err := submit("New text", "key", base.RevisionId, base.BodySha256)
	require.NoError(t, err)
	require.Equal(t, revision, retry)
	for _, key := range []string{"key", "second"} {
		_, err = submit("Stale", key, base.RevisionId, base.BodySha256)
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	}
	head, err := repo.GetCurrentRevision(ctx, id)
	require.NoError(t, err)
	require.Equal(t, "New text", head.Body)
	require.Equal(t, revision, head.RevisionID)
	var count int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM draft_revisions WHERE draft_id=?", id).Scan(&count))
	require.Equal(t, 2, count)
	require.Zero(t, queue.calls)
}
