package capture

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/capture"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/capture/capture_v1connect"

	"nutrition-planner/internal/assistance"
	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/providers"
	"nutrition-planner/internal/workspace"
)

func testCapture(t *testing.T, provider providers.NutritionCatalog) (*handler, rpc.CaptureServiceClient, string) {
	t.Helper()
	db := databasetest.NewSQLite(t)
	for _, schema := range []string{workspace.Schema(), catalog.Schema(), assistance.Schema()} {
		_, err := db.Exec(schema)
		require.NoError(t, err)
	}
	clock := schedule.NewFake(time.Date(2026, 9, 18, 10, 0, 0, 0, time.UTC))
	ws := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	item, err := ws.Create(t.Context(), workspace.CreateInput{Name: "Capture test", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)
	h := newHandler(ws, catalog.NewSQLiteRepository(db, clock), provider, nil, clock)
	h.imports = assistance.NewImportService(assistance.NewSQLiteImportRepository(db), providers.NewURLFetcher(4096, 2, time.Second), nil, clock, nil)
	_, httpHandler := rpc.NewCaptureServiceHandler(h)
	server := httptest.NewServer(httpHandler)
	t.Cleanup(server.Close)
	return h, rpc.NewCaptureServiceClient(server.Client(), server.URL), item.ID
}

func TestMealImportRoutesKeepSourceAndReviewSeparate(t *testing.T) {
	_, client, workspaceID := testCapture(t, nil)
	ctx := t.Context()
	text := "# Weeknight soup\n\n## Ingredients\n- 1.5 cups lentils\n"
	staged, err := client.StageMealImport(ctx, connect.NewRequest(&v1.StageMealImportRequest{
		WorkspaceId: workspaceID,
		Source:      &v1.StageMealImportRequest_Attachment{Attachment: &v1.MealAttachment{Filename: "soup.md", Content: []byte(text)}},
	}))
	require.NoError(t, err)
	require.Equal(t, "queued", staged.Msg.State)
	require.Equal(t, "soup.md", staged.Msg.SourceName)
	require.Equal(t, text, staged.Msg.OriginalText)
	require.Nil(t, staged.Msg.Proposal)
	params := &v1.MealImportRequest{WorkspaceId: workspaceID, Id: staged.Msg.Id}
	review, err := client.RunMealImport(ctx, connect.NewRequest(params))
	require.NoError(t, err)
	require.Equal(t, "waiting_for_review", review.Msg.State)
	require.Equal(t, "Weeknight soup", review.Msg.Proposal.Name)
	require.Equal(t, "1.5 cups lentils", review.Msg.Proposal.Ingredients[0].SourceLine)
	require.Equal(t, text, review.Msg.OriginalText)
	require.Equal(t, review.Msg.SourceDigest, review.Msg.Proposal.SourceId)
	params.ExpectedAttempts = review.Msg.Attempts
	canceled, err := client.CancelMealImport(ctx, connect.NewRequest(params))
	require.NoError(t, err)
	require.Equal(t, "canceled", canceled.Msg.State)
	require.Nil(t, canceled.Msg.Proposal)
	require.Equal(t, text, canceled.Msg.OriginalText)
	got, err := client.GetMealImport(ctx, connect.NewRequest(params))
	require.NoError(t, err)
	require.Equal(t, "canceled", got.Msg.State)

	blockedURL := "http://127.0.0.1/recipe"
	blocked, err := client.StageMealImport(ctx, connect.NewRequest(&v1.StageMealImportRequest{
		WorkspaceId: workspaceID, Source: &v1.StageMealImportRequest_Url{Url: blockedURL},
	}))
	require.NoError(t, err)
	failed, err := client.RunMealImport(ctx, connect.NewRequest(&v1.MealImportRequest{WorkspaceId: workspaceID, Id: blocked.Msg.Id}))
	require.NoError(t, err)
	require.Equal(t, "failed", failed.Msg.State)
	require.Equal(t, "blocked_url", failed.Msg.ErrorCode)
	require.Equal(t, blockedURL, failed.Msg.SourceName)
}

func TestFoodCaptureReviewsExactSnapshotBeforeOneSave(t *testing.T) {
	var requests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Query().Get("api_key") != "test-key" {
			http.Error(w, "missing fixture key", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/foods/search":
			if r.URL.Query().Get("query") != "tofu" {
				http.Error(w, "missing fixture query", http.StatusBadRequest)
				return
			}
			fmt.Fprint(w, `{"foods":[{"fdcId":123,"description":"Tofu","dataType":"Foundation"}]}`)
		case "/food/123":
			fmt.Fprint(w, `{"fdcId":123,"description":"Tofu","dataType":"Foundation","publicationDate":"2024-04-25","foodNutrients":[{"nutrient":{"number":"203","unitName":"G"},"amount":17.3},{"nutrient":{"number":"291","unitName":"G"},"amount":0},{"nutrient":{"number":"307","unitName":"MG"}},{"nutrient":{"number":"958","unitName":"KCAL"},"amount":144},{"nutrient":{"number":"957","unitName":"KCAL"},"amount":141}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	h, client, workspaceID := testCapture(t, providers.USDAFoodDataCentral{APIKey: "test-key", BaseURL: upstream.URL, Client: upstream.Client()})
	ctx := t.Context()
	search, err := client.SearchFoods(ctx, connect.NewRequest(&v1.SearchFoodsRequest{WorkspaceId: workspaceID, Query: " tofu "}))
	require.NoError(t, err)
	require.Len(t, search.Msg.GetMatches(), 1)
	review, err := client.ReviewFood(ctx, connect.NewRequest(&v1.ReviewFoodRequest{WorkspaceId: workspaceID, SourceId: search.Msg.Matches[0].SourceId}))
	require.NoError(t, err)
	require.Equal(t, "2024-04-25", review.Msg.SourceVersion)
	require.Equal(t, "100", review.Msg.Candidate.ServingQuantity)
	require.Equal(t, "g", review.Msg.Candidate.ServingUnit)
	amounts := map[string]string{}
	for _, nutrient := range review.Msg.Candidate.Nutrients {
		amounts[nutrient.NutrientId] = nutrient.Amount
	}
	require.Equal(t, map[string]string{"protein": "17.3", "fiber": "0", "energy_kcal": "141"}, amounts)
	before, err := h.catalog.List(ctx, workspaceID)
	require.NoError(t, err)
	require.Empty(t, before)

	id, _, _ := strings.Cut(review.Msg.ReviewId, ".")
	_, err = client.SaveFood(ctx, connect.NewRequest(&v1.SaveFoodRequest{WorkspaceId: workspaceID, ReviewId: id + ".edited.signature"}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	first := make(chan string, 2)
	failures := make(chan error, 2)
	var group sync.WaitGroup
	for range 2 {
		group.Go(func() {
			response, err := client.SaveFood(ctx, connect.NewRequest(&v1.SaveFoodRequest{WorkspaceId: workspaceID, ReviewId: review.Msg.ReviewId}))
			failures <- err
			if err == nil {
				first <- response.Msg.Revision.Id
			}
		})
	}
	group.Wait()
	close(failures)
	close(first)
	for err := range failures {
		require.NoError(t, err)
	}
	for savedID := range first {
		require.Equal(t, id, savedID)
	}
	after, err := h.catalog.List(ctx, workspaceID)
	require.NoError(t, err)
	require.Len(t, after, 1)
	require.Equal(t, int32(2), requests.Load(), "confirmation should not refetch a provider response")

	restarted := newHandler(h.workspaces, h.catalog, nil, nil, h.clock)
	replay, err := restarted.SaveFood(ctx, connect.NewRequest(&v1.SaveFoodRequest{WorkspaceId: workspaceID, ReviewId: review.Msg.ReviewId}))
	require.NoError(t, err)
	require.Equal(t, id, replay.Msg.Revision.Id)
}

func TestCaptureMissingProvidersLeaveManualPathsAvailable(t *testing.T) {
	_, client, workspaceID := testCapture(t, nil)
	ctx := t.Context()
	caps, err := client.GetCaptureCapabilities(ctx, connect.NewRequest(&v1.GetCaptureCapabilitiesRequest{WorkspaceId: workspaceID}))
	require.NoError(t, err)
	require.Equal(t, "not_configured", caps.Msg.Nutrition.State)
	require.Equal(t, "not_configured", caps.Msg.Assistance.State)
	_, err = client.SearchFoods(ctx, connect.NewRequest(&v1.SearchFoodsRequest{WorkspaceId: workspaceID, Query: "lentils"}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = client.ExtractMeal(ctx, connect.NewRequest(&v1.ExtractMealRequest{WorkspaceId: workspaceID, SourceText: "My meal notes"}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = client.GetCaptureCapabilities(ctx, connect.NewRequest(&v1.GetCaptureCapabilitiesRequest{WorkspaceId: "missing"}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}
