package artwork

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/artwork"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/artwork/artwork_v1connect"

	"nutrition-planner/internal/artwork"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/workspace"
)

type completedImageProvider struct {
	artwork.Provider
	submissions int
}

func (*completedImageProvider) ReadyModel(context.Context) (artwork.Model, error) {
	return artwork.Model{ID: "fixture-model", URL: "http://local-image-provider"}, nil
}

func (p *completedImageProvider) Submit(context.Context, artwork.Job) (artwork.RemoteJob, error) {
	p.submissions++
	return artwork.RemoteJob{ID: "local-job", Tier: "local-cpu", State: artwork.Running}, nil
}

func (*completedImageProvider) Inspect(context.Context, artwork.Job) (artwork.RemoteJob, error) {
	return artwork.RemoteJob{ID: "local-job", Tier: "local-cpu", State: artwork.AwaitingReview, Result: "out/fixture.png"}, nil
}

func (*completedImageProvider) Download(context.Context, artwork.Job, string) (artwork.Image, error) {
	// The provider boundary validates image bytes. This route serves the reviewed result as stored.
	data := []byte("provider-verified raster")
	sum := sha256.Sum256(data)
	return artwork.Image{Bytes: data, ContentType: "image/png", Hash: hex.EncodeToString(sum[:]), Width: 12, Height: 8}, nil
}

func TestMountedArtworkKeepsReviewSeparateFromActivation(t *testing.T) {
	ctx := t.Context()
	db := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(workspace.Schema), database.SchemaProviderFunc(recipe.Schema), database.SchemaProviderFunc(artwork.Schema)))
	clock := schedule.NewFake(time.Date(2026, 11, 30, 22, 0, 0, 0, time.UTC))
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	home, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Home", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)
	other, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Other kitchen", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	meal, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: home.ID, Name: "Carrot soup"})
	require.NoError(t, err)
	provider := &completedImageProvider{}
	router := mux.NewRouter()
	files := blobstore.NewFilesystemBlobStore(t.TempDir())
	Module(artwork.NewService(artwork.NewSQLite(db), provider, clock, files), workspaces).Mount(router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	client := rpc.NewArtworkServiceClient(server.Client(), server.URL)
	scope := connect.NewRequest(&v1.ArtworkScope{WorkspaceId: home.ID})

	state, err := client.GetArtworkSettings(ctx, scope)
	require.NoError(t, err)
	require.False(t, state.Msg.GetLocalGenerationEnabled())
	require.True(t, state.Msg.GetLocalModelReady())
	_, err = client.GetArtworkSettings(ctx, connect.NewRequest(&v1.ArtworkScope{}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = client.GetArtworkSettings(ctx, connect.NewRequest(&v1.ArtworkScope{WorkspaceId: "unknown"}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	quoteRequest := connect.NewRequest(&v1.QuoteArtworkRequest{WorkspaceId: home.ID, Target: &v1.ArtworkTarget{
		RecipeId: meal.ID, RecipeRevision: meal.Revision, Kind: v1.ArtworkKind_ARTWORK_KIND_SCENE, Appearance: v1.ArtworkAppearance_ARTWORK_APPEARANCE_EVENING,
	}, VisualSummary: "A bowl of carrot soup on a wooden table"})
	_, err = client.QuoteArtwork(ctx, quoteRequest)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = client.SetArtworkPermission(ctx, connect.NewRequest(&v1.SetArtworkPermissionRequest{WorkspaceId: home.ID, LocalGenerationEnabled: true}))
	require.NoError(t, err)
	quote, err := client.QuoteArtwork(ctx, quoteRequest)
	require.NoError(t, err)
	require.Equal(t, v1.ArtworkState_ARTWORK_STATE_QUOTED, quote.Msg.GetState())
	require.Equal(t, "2026-11-30T22:15:00Z", quote.Msg.GetQuoteExpiresAt())
	require.Zero(t, quote.Msg.GetMaximumProviderChargeCents())
	require.Zero(t, provider.submissions)
	jobID := quote.Msg.GetId()

	update := func(action v1.ArtworkAction, want v1.ArtworkState) {
		t.Helper()
		result, err := client.UpdateArtwork(ctx, connect.NewRequest(&v1.UpdateArtworkRequest{WorkspaceId: home.ID, JobId: jobID, Action: action}))
		require.NoError(t, err)
		require.Equal(t, want, result.Msg.GetState())
		require.Equal(t, quote.Msg.GetTarget().GetRecipeRevision(), result.Msg.GetTarget().GetRecipeRevision())
	}
	active := func(want int) *v1.ListActiveArtworkResponse {
		t.Helper()
		list, err := client.ListActiveArtwork(ctx, scope)
		require.NoError(t, err)
		require.Len(t, list.Msg.GetAssets(), want)
		return list.Msg
	}
	getImage := func(id string, status int) (*http.Response, []byte) {
		t.Helper()
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/v1/artwork/"+id+"/"+jobID, nil)
		require.NoError(t, err)
		response, err := server.Client().Do(request)
		require.NoError(t, err)
		defer response.Body.Close()
		require.Equal(t, status, response.StatusCode)
		body, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		return response, body
	}
	getImage(home.ID, http.StatusNotFound)
	update(v1.ArtworkAction_ARTWORK_ACTION_ACCEPT, v1.ArtworkState_ARTWORK_STATE_RUNNING)
	update(v1.ArtworkAction_ARTWORK_ACTION_ACCEPT, v1.ArtworkState_ARTWORK_STATE_RUNNING)
	require.Equal(t, 1, provider.submissions)
	update(v1.ArtworkAction_ARTWORK_ACTION_CONTINUE, v1.ArtworkState_ARTWORK_STATE_AWAITING_REVIEW)
	active(0)
	preview, raster := getImage(home.ID, http.StatusOK)
	require.Equal(t, []byte("provider-verified raster"), raster)
	require.Equal(t, "image/png", preview.Header.Get("Content-Type"))
	require.Equal(t, "nosniff", preview.Header.Get("X-Content-Type-Options"))
	getImage(other.ID, http.StatusNotFound)
	update(v1.ArtworkAction_ARTWORK_ACTION_APPROVE, v1.ArtworkState_ARTWORK_STATE_APPROVED)
	active(0)
	update(v1.ArtworkAction_ARTWORK_ACTION_ACTIVATE, v1.ArtworkState_ARTWORK_STATE_AVAILABLE)
	asset := active(1).GetAssets()[0]
	require.Equal(t, jobID, asset.GetId())
	contentSum := sha256.Sum256([]byte("provider-verified raster"))
	require.Equal(t, hex.EncodeToString(contentSum[:]), asset.GetContentSha256())
	require.Equal(t, int32(12), asset.GetWidth())
	update(v1.ArtworkAction_ARTWORK_ACTION_DEACTIVATE, v1.ArtworkState_ARTWORK_STATE_APPROVED)
	active(0)
}
