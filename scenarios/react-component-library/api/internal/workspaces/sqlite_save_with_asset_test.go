package workspaces

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/workspace"
)

func TestCreateWithAssetCommitsWorkspaceAndImageTogether(t *testing.T) {
	repo := newTestRepository(t)
	ctx := context.Background()
	image := pngHeader(96, 54)
	workspace, asset, err := repo.CreateWithAsset(ctx, &workspacev1.CreateWorkspaceWithAssetRequest{
		Workspace: &workspacev1.CreateWorkspaceRequest{
			Name:       "Imported URL",
			Provenance: workspacev1.WorkspaceProvenance_WORKSPACE_PROVENANCE_IMPORTED,
			Tags:       []string{"url-capture"},
		},
		AssetName:      "page.png",
		AssetMime:      "image/png",
		AssetData:      image,
		AssetFidelity:  AssetFidelityCaptured,
		IdempotencyKey: "manifest-123",
	})
	require.NoError(t, err)
	require.Equal(t, int32(1), workspace.GetRevision())
	require.True(t, strings.HasPrefix(asset.WorkspaceID, "ws_"))
	require.Equal(t, workspace.GetId(), asset.WorkspaceID)
	require.Equal(t, hashAssetBytes(image), asset.SHA256)

	assets, err := repo.ListWorkspaceAssets(ctx, workspace.GetId())
	require.NoError(t, err)
	require.Len(t, assets, 1)
	revisions, err := repo.Revisions(ctx, workspace.GetId(), 0)
	require.NoError(t, err)
	require.Len(t, revisions, 1)

	replayedWorkspace, replayedAsset, err := repo.CreateWithAsset(ctx, &workspacev1.CreateWorkspaceWithAssetRequest{
		Workspace: &workspacev1.CreateWorkspaceRequest{
			Name:       "Imported URL",
			Provenance: workspacev1.WorkspaceProvenance_WORKSPACE_PROVENANCE_IMPORTED,
			Tags:       []string{"url-capture"},
		},
		AssetName:      "page.png",
		AssetMime:      "image/png",
		AssetData:      image,
		AssetFidelity:  AssetFidelityCaptured,
		IdempotencyKey: "manifest-123",
	})
	require.NoError(t, err)
	require.Equal(t, workspace.GetId(), replayedWorkspace.GetId())
	require.Equal(t, asset.ID, replayedAsset.ID)
	assets, err = repo.ListWorkspaceAssets(ctx, workspace.GetId())
	require.NoError(t, err)
	require.Len(t, assets, 1, "an exact retry must not create a duplicate asset")

	_, _, err = repo.CreateWithAsset(ctx, &workspacev1.CreateWorkspaceWithAssetRequest{
		Workspace: &workspacev1.CreateWorkspaceRequest{
			Name:       "Different import",
			Provenance: workspacev1.WorkspaceProvenance_WORKSPACE_PROVENANCE_IMPORTED,
		},
		AssetName:      "other.png",
		AssetMime:      "image/png",
		AssetData:      pngHeader(48, 27),
		AssetFidelity:  AssetFidelityCaptured,
		IdempotencyKey: "manifest-123",
	})
	require.Error(t, err, "the same key must not be reused for a different import")
	workspaces, err := repo.List(ctx, workspacev1.WorkspaceProvenance_WORKSPACE_PROVENANCE_UNSPECIFIED, "", 100)
	require.NoError(t, err)
	require.Len(t, workspaces, 1)
	assets, err = repo.ListWorkspaceAssets(ctx, workspace.GetId())
	require.NoError(t, err)
	require.Len(t, assets, 1)
}

func TestCreateWithAssetRollsBackWorkspaceWhenAssetInsertFails(t *testing.T) {
	repo := newTestRepository(t)
	ctx := context.Background()
	_, err := repo.db.ExecContext(ctx, `CREATE TRIGGER reject_atomic_asset BEFORE INSERT ON workspace_assets
		BEGIN SELECT RAISE(ABORT, 'injected asset failure'); END`)
	require.NoError(t, err)

	request := &workspacev1.CreateWorkspaceWithAssetRequest{
		Workspace: &workspacev1.CreateWorkspaceRequest{
			Name:       "Must not remain",
			Provenance: workspacev1.WorkspaceProvenance_WORKSPACE_PROVENANCE_IMPORTED,
		},
		AssetName:      "page.png",
		AssetMime:      "image/png",
		AssetData:      pngHeader(96, 54),
		AssetFidelity:  AssetFidelityCaptured,
		IdempotencyKey: "manifest-failure",
	}
	_, _, err = repo.CreateWithAsset(ctx, request)
	require.Error(t, err)
	require.Contains(t, err.Error(), "injected asset failure")

	workspaces, err := repo.List(ctx, workspacev1.WorkspaceProvenance_WORKSPACE_PROVENANCE_UNSPECIFIED, "", 100)
	require.NoError(t, err)
	require.Empty(t, workspaces)
	_, err = repo.db.ExecContext(ctx, "DROP TRIGGER reject_atomic_asset")
	require.NoError(t, err)
	workspace, asset, err := repo.CreateWithAsset(ctx, request)
	require.NoError(t, err)
	require.Equal(t, workspace.GetId(), asset.WorkspaceID)
}

func TestSaveWithAssetCommitsWorkspaceRevisionAndImageTogether(t *testing.T) {
	repo := newTestRepository(t)
	ctx := context.Background()
	created, err := repo.Create(ctx, &workspacev1.CreateWorkspaceRequest{Name: "URL reference"})
	require.NoError(t, err)
	updated := proto.Clone(created).(*workspacev1.Workspace)
	updated.Summary = "captured source revision 2"
	image := pngHeader(96, 54)

	saved, asset, err := repo.SaveWithAsset(ctx, &workspacev1.SaveWorkspaceWithAssetRequest{
		Workspace:     updated,
		BaseRevision:  created.GetRevision(),
		Actor:         "url-refresh",
		AssetName:     "page.png",
		AssetMime:     "image/png",
		AssetData:     image,
		AssetFidelity: AssetFidelityCaptured,
	})
	require.NoError(t, err)
	require.Equal(t, int32(2), saved.GetRevision())
	require.Equal(t, "captured source revision 2", saved.GetSummary())
	require.Equal(t, hashAssetBytes(image), asset.SHA256)
	require.Equal(t, AssetFidelityCaptured, asset.Fidelity)

	stored, storedBytes, err := repo.GetWorkspaceAsset(ctx, created.GetId(), asset.ID)
	require.NoError(t, err)
	require.Equal(t, asset.ID, stored.ID)
	require.Equal(t, image, storedBytes)
	revisions, err := repo.Revisions(ctx, created.GetId(), 0)
	require.NoError(t, err)
	require.Len(t, revisions, 2)
	require.Equal(t, int32(2), revisions[0].GetRevision())
}

func TestSaveWithAssetRollsBackWorkspaceWhenAssetInsertFails(t *testing.T) {
	repo := newTestRepository(t)
	ctx := context.Background()
	created, err := repo.Create(ctx, &workspacev1.CreateWorkspaceRequest{Name: "URL reference"})
	require.NoError(t, err)
	_, err = repo.db.ExecContext(ctx, `CREATE TRIGGER reject_atomic_asset BEFORE INSERT ON workspace_assets
		BEGIN SELECT RAISE(ABORT, 'injected asset failure'); END`)
	require.NoError(t, err)

	updated := proto.Clone(created).(*workspacev1.Workspace)
	updated.Summary = "must roll back"
	request := &workspacev1.SaveWorkspaceWithAssetRequest{
		Workspace:     updated,
		BaseRevision:  created.GetRevision(),
		AssetName:     "page.png",
		AssetMime:     "image/png",
		AssetData:     pngHeader(96, 54),
		AssetFidelity: AssetFidelityCaptured,
	}
	_, _, err = repo.SaveWithAsset(ctx, request)
	require.Error(t, err)
	require.Contains(t, err.Error(), "injected asset failure")

	current, err := repo.Get(ctx, created.GetId())
	require.NoError(t, err)
	require.Equal(t, created.GetRevision(), current.GetRevision())
	require.Equal(t, created.GetSummary(), current.GetSummary())
	assets, err := repo.ListWorkspaceAssets(ctx, created.GetId())
	require.NoError(t, err)
	require.Empty(t, assets)
	revisions, err := repo.Revisions(ctx, created.GetId(), 0)
	require.NoError(t, err)
	require.Len(t, revisions, 1)
	_, err = repo.db.ExecContext(ctx, "DROP TRIGGER reject_atomic_asset")
	require.NoError(t, err)
	recovered, recoveredAsset, err := repo.SaveWithAsset(ctx, request)
	require.NoError(t, err)
	require.Equal(t, int32(2), recovered.GetRevision())
	require.Equal(t, created.GetId(), recoveredAsset.WorkspaceID)
}

func TestSaveWithAssetConflictWritesNeitherWorkspaceNorImage(t *testing.T) {
	repo := newTestRepository(t)
	ctx := context.Background()
	created, err := repo.Create(ctx, &workspacev1.CreateWorkspaceRequest{Name: "URL reference"})
	require.NoError(t, err)

	winning := proto.Clone(created).(*workspacev1.Workspace)
	winning.Summary = "another writer"
	_, err = repo.Save(ctx, &workspacev1.SaveWorkspaceRequest{Workspace: winning, BaseRevision: created.GetRevision()})
	require.NoError(t, err)

	stale := proto.Clone(created).(*workspacev1.Workspace)
	stale.Summary = "stale refresh"
	_, _, err = repo.SaveWithAsset(ctx, &workspacev1.SaveWorkspaceWithAssetRequest{
		Workspace:     stale,
		BaseRevision:  created.GetRevision(),
		AssetName:     "page.png",
		AssetMime:     "image/png",
		AssetData:     pngHeader(96, 54),
		AssetFidelity: AssetFidelityCaptured,
	})
	var conflict *ConflictError
	require.ErrorAs(t, err, &conflict)
	require.True(t, strings.Contains(err.Error(), "revision"))

	current, err := repo.Get(ctx, created.GetId())
	require.NoError(t, err)
	require.Equal(t, "another writer", current.GetSummary())
	assets, err := repo.ListWorkspaceAssets(ctx, created.GetId())
	require.NoError(t, err)
	require.Empty(t, assets)
}
