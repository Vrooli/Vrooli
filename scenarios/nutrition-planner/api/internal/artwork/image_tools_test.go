package artwork

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
	aiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ai"
	ai "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ai/ai_v1connect"
	jobsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs"
	jobs "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs/jobs_v1connect"
	modelsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models"
	models "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models/models_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"

	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/workspace"
)

func TestValidateImageDimensions(t *testing.T) {
	for _, dimensions := range [][2]int{{0, 0}, {1, 1}, {maxArtworkDimension, maxArtworkDimension}} {
		require.NoError(t, validateImageDimensions(dimensions[0], dimensions[1]))
	}
	for _, dimensions := range [][2]int{{-1, 1}, {1, -1}, {0, 1}, {1, 0}, {maxArtworkDimension + 1, 1}, {1, maxArtworkDimension + 1}} {
		require.Error(t, validateImageDimensions(dimensions[0], dimensions[1]))
	}
}

type imageToolsFixture struct {
	ai.UnimplementedAIServiceHandler
	jobs.UnimplementedJobsServiceHandler
	models.UnimplementedModelsServiceHandler
	mu               sync.Mutex
	submits          []*aiv1.SubmitStoredAIRequest
	remoteIDs        map[string]string
	state            jobsv1.JobState
	cancels          int
	loseFirstReceipt bool
	localReady       bool
}

func (f *imageToolsFixture) ListOperationModels(_ context.Context, req *connect.Request[modelsv1.ListOperationModelsRequest]) (*connect.Response[modelsv1.ListOperationModelsResponse], error) {
	resp := &modelsv1.ListOperationModelsResponse{Operation: req.Msg.GetOperation()}
	if f.localReady {
		resp.Candidates = []*modelsv1.CandidateModel{{
			Model: &modelsv1.Model{Id: "test-diffusion"}, Fit: &modelsv1.ModelFit{Runnable: true, FitClass: "cpu"}, ReadyState: "ready",
		}}
	}
	return connect.NewResponse(resp), nil
}

func (f *imageToolsFixture) SubmitStoredAI(_ context.Context, req *connect.Request[aiv1.SubmitStoredAIRequest]) (*connect.Response[sharedv1.SubmitAIResponse], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.submits = append(f.submits, req.Msg)
	id := f.remoteIDs[req.Msg.GetOperationId()]
	if id == "" {
		id = fmt.Sprintf("job-%d", len(f.remoteIDs)+1)
		f.remoteIDs[req.Msg.GetOperationId()] = id
	}
	if f.loseFirstReceipt && len(f.submits) == 1 {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("lost response for %s", id))
	}
	return connect.NewResponse(&sharedv1.SubmitAIResponse{JobId: id, Tier: "local-cpu", ModelId: "test-diffusion"}), nil
}

func (f *imageToolsFixture) GetJob(_ context.Context, req *connect.Request[jobsv1.GetJobRequest]) (*connect.Response[jobsv1.GetJobResponse], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return connect.NewResponse(&jobsv1.GetJobResponse{Job: imageToolsJob(req.Msg.GetId(), f.state)}), nil
}

func (f *imageToolsFixture) CancelJob(_ context.Context, req *connect.Request[jobsv1.CancelJobRequest]) (*connect.Response[jobsv1.CancelJobResponse], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancels++
	return connect.NewResponse(&jobsv1.CancelJobResponse{Job: imageToolsJob(req.Msg.GetId(), jobsv1.JobState_JOB_STATE_CANCELED)}), nil
}

func imageToolsJob(id string, state jobsv1.JobState) *jobsv1.Job {
	return &jobsv1.Job{Id: id, Operation: operation, State: state, ResultRef: "out/generated.png",
		Request: &jobsv1.JobRequest{Tier: "local-cpu", ModelId: "test-diffusion"}}
}

func (f *imageToolsFixture) server(t *testing.T) *ImageTools {
	t.Helper()
	var raster bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.Set(1, 1, color.RGBA{23, 100, 61, 255})
	require.NoError(t, png.Encode(&raster, img))
	mux := http.NewServeMux()
	path, handler := ai.NewAIServiceHandler(f)
	mux.Handle(path, handler)
	path, handler = models.NewModelsServiceHandler(f)
	mux.Handle(path, handler)
	path, handler = jobs.NewJobsServiceHandler(f)
	mux.Handle(path, handler)
	mux.HandleFunc("GET /api/v1/blobs/out/generated.png", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(raster.Bytes())
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return &ImageTools{resolve: func(context.Context) (string, error) { return server.URL, nil }, http: server.Client()}
}

func TestLocalArtworkLifecycleAndLostAdmissionResponse(t *testing.T) {
	ctx := context.Background()
	clock := schedule.NewFake(time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC))
	db := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(workspace.Schema),
		database.SchemaProviderFunc(recipe.Schema), database.SchemaProviderFunc(Schema)))
	for _, id := range []string{"home", "other"} {
		_, err := db.ExecContext(ctx, `INSERT INTO workspaces (id,name,owner_subject,created_at,updated_at) VALUES (?,?,?,'0','0')`, id, id, workspace.LocalOwnerSubject)
		require.NoError(t, err)
	}
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	dish, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: "home", Name: "Lemon lentils", Notes: "private recipe notes"})
	require.NoError(t, err)
	target := Target{RecipeID: dish.ID, Revision: dish.Revision, Kind: "scene", Appearance: "evening"}
	fake := &imageToolsFixture{remoteIDs: make(map[string]string), localReady: true, loseFirstReceipt: true, state: jobsv1.JobState_JOB_STATE_SUCCEEDED}
	provider := fake.server(t)
	artworkFilesDir := t.TempDir()
	artworkFiles := blobstore.NewFilesystemBlobStore(artworkFilesDir)
	service := NewService(NewSQLite(db), provider, clock, artworkFiles)
	settings, err := service.Settings(ctx, "home")
	require.NoError(t, err)
	require.False(t, settings.Enabled)
	require.True(t, settings.ModelReady)
	_, err = service.Quote(ctx, "home", target, "lentils and lemon", "")
	require.ErrorIs(t, err, ErrOff)
	require.Empty(t, fake.submits)

	settings, err = service.SetPermission(ctx, "home", true)
	require.NoError(t, err)
	require.True(t, settings.Enabled)
	quote, err := service.Quote(ctx, "home", target, "lentils and lemon", "")
	require.NoError(t, err)
	require.Equal(t, Quoted, quote.State)
	require.Zero(t, quote.MaximumProviderChargeCents)
	require.Equal(t, "artwork-prompt-v1", quote.PromptConfigVersion)
	require.Contains(t, quote.PromptConfigSnapshot, `"version": "artwork-prompt-v1"`)
	require.Contains(t, quote.Prompt, "lentils and lemon")
	require.NotContains(t, quote.Prompt, dish.Notes)
	clock.Advance(16 * time.Minute)
	_, err = service.Update(ctx, "home", quote.ID, Accept)
	require.ErrorIs(t, err, ErrExpired)
	refreshed, err := service.Quote(ctx, "home", target, "lentils and lemon", "")
	require.NoError(t, err)
	require.Equal(t, quote.ID, refreshed.ID)
	require.Equal(t, quote.PromptConfigVersion, refreshed.PromptConfigVersion)
	require.Equal(t, quote.PromptConfigSnapshot, refreshed.PromptConfigSnapshot)
	require.Greater(t, refreshed.Expires, quote.Expires)
	require.Empty(t, fake.submits)

	job, err := service.Update(ctx, "home", quote.ID, Accept)
	require.NoError(t, err)
	require.Equal(t, Submitting, job.State)
	require.Empty(t, job.ProviderJobID)
	var reservation string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT reservation FROM artwork_jobs WHERE id=?`, job.ID).Scan(&reservation))
	require.Equal(t, "held", reservation)
	_, err = service.SetPermission(ctx, "home", false)
	require.NoError(t, err)

	// A fresh Nooch service can recover the lost downstream receipt with
	// the same submission identity. The workspace permission still gates it.
	restarted := NewService(NewSQLite(db), provider, clock, blobstore.NewFilesystemBlobStore(artworkFilesDir))
	_, err = restarted.Update(ctx, "home", job.ID, Continue)
	require.ErrorIs(t, err, ErrOff)
	_, err = restarted.SetPermission(ctx, "home", true)
	require.NoError(t, err)
	job, err = restarted.Update(ctx, "home", job.ID, Continue)
	require.NoError(t, err)
	require.Equal(t, Running, job.State)
	require.Equal(t, "job-1", job.ProviderJobID)
	fake.mu.Lock()
	require.Len(t, fake.remoteIDs, 1)
	require.Len(t, fake.submits, 2)
	require.Equal(t, fake.submits[0].GetOperationId(), fake.submits[1].GetOperationId())
	require.Equal(t, "local_only", fake.submits[1].GetParams().GetFallbackPolicy())
	require.False(t, fake.submits[1].GetParams().GetAllowByok())
	require.NotNil(t, fake.submits[1].GetParams().AutoAcquire)
	require.False(t, fake.submits[1].GetParams().GetAutoAcquire())
	fake.mu.Unlock()

	job, err = restarted.Update(ctx, "home", job.ID, Continue)
	require.NoError(t, err)
	require.Equal(t, AwaitingReview, job.State)
	require.NotEmpty(t, job.ContentHash)
	var storedImage []byte
	require.NoError(t, db.QueryRowContext(ctx, `SELECT content FROM artwork_jobs WHERE id=?`, job.ID).Scan(&storedImage))
	require.Empty(t, storedImage, "generated image bytes should be stored outside SQLite")
	require.NoError(t, db.QueryRowContext(ctx, `SELECT reservation FROM artwork_jobs WHERE id=?`, job.ID).Scan(&reservation))
	require.Equal(t, "settled", reservation)
	preview, err := restarted.Image(ctx, "home", job.ID)
	require.NoError(t, err)
	require.Equal(t, "image/png", preview.ContentType)
	require.Equal(t, 3, preview.Width)
	_, err = restarted.Image(ctx, "other", job.ID)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = restarted.Update(ctx, "home", job.ID, Activate)
	require.ErrorIs(t, err, ErrConflict)
	active, err := restarted.Active(ctx, "home")
	require.NoError(t, err)
	require.Empty(t, active)
	job, err = restarted.Update(ctx, "home", job.ID, Approve)
	require.NoError(t, err)
	require.Equal(t, Approved, job.State)
	job, err = restarted.Update(ctx, "home", job.ID, Activate)
	require.NoError(t, err)
	require.Equal(t, Available, job.State)
	active, err = restarted.Active(ctx, "home")
	require.NoError(t, err)
	require.Len(t, active, 1)
	require.Equal(t, target, active[0].Target)

	// An explicit new version receives a new identity; a recipe edit cannot
	// use that output as artwork for the changed recipe.
	another, err := restarted.Quote(ctx, "home", target, "lentils and lemon", "another")
	require.NoError(t, err)
	require.NotEqual(t, job.ID, another.ID)
	another, err = restarted.Update(ctx, "home", another.ID, Accept)
	require.NoError(t, err)
	another, err = restarted.Update(ctx, "home", another.ID, Continue)
	require.NoError(t, err)
	another, err = restarted.Update(ctx, "home", another.ID, Approve)
	require.NoError(t, err)
	clock.Advance(time.Second)
	_, err = recipes.Update(ctx, recipe.UpdateInput{WorkspaceID: "home", ID: dish.ID, ExpectedRevision: 1, Name: "Lemon chickpeas"})
	require.NoError(t, err)
	_, err = restarted.Update(ctx, "home", another.ID, Activate)
	require.ErrorIs(t, err, ErrConflict)
	active, err = restarted.Active(ctx, "home")
	require.NoError(t, err)
	require.Len(t, active, 1)
	require.Equal(t, job.ID, active[0].ID)

	// A native restore can reuse a textual revision number while replacing the
	// record. The active lookup then removes the obsolete generated art.
	_, err = db.ExecContext(ctx, `UPDATE recipe_revisions SET created_at='restored version' WHERE recipe_id=? AND revision=1`, dish.ID)
	require.NoError(t, err)
	active, err = restarted.Active(ctx, "home")
	require.NoError(t, err)
	require.Empty(t, active)

	canceled, err := restarted.Quote(ctx, "home", target, "lentils and lemon", "cancellation")
	require.NoError(t, err)
	canceled, err = restarted.Update(ctx, "home", canceled.ID, Accept)
	require.NoError(t, err)
	require.Equal(t, Running, canceled.State)
	canceled, err = restarted.Update(ctx, "home", canceled.ID, Cancel)
	require.NoError(t, err)
	require.Equal(t, Canceled, canceled.State)
	require.NoError(t, db.QueryRowContext(ctx, `SELECT reservation FROM artwork_jobs WHERE id=?`, canceled.ID).Scan(&reservation))
	require.Equal(t, "released", reservation)
}

func TestImageToolsWithoutReadyModelAndUnsafeResults(t *testing.T) {
	ctx := context.Background()
	fixture := &imageToolsFixture{}
	client := fixture.server(t)
	_, err := client.ReadyModel(ctx)
	require.ErrorIs(t, err, ErrUnavailable)
	_, err = client.Download(ctx, Job{providerURL: "http://localhost"}, "../private.png")
	require.ErrorIs(t, err, ErrBadOutput)

	job := imageToolsJob("known", jobsv1.JobState_JOB_STATE_SUCCEEDED)
	job.ResultMeta = map[string]string{"cost_usd": "0.01"}
	_, err = decodeRemoteJob(job, Job{ProviderJobID: "known"})
	require.ErrorIs(t, err, ErrRemote)
	job.ResultMeta = map[string]string{"tier": "byok-cloud"}
	_, err = decodeRemoteJob(job, Job{ProviderJobID: "known"})
	require.ErrorIs(t, err, ErrRemote)
}
