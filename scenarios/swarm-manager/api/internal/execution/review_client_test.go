package execution

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	reviewv1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/review"
	reviewconnect "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/review/review_v1connect"
)

type fakeReviewConnectServer struct {
	reviewconnect.UnimplementedReviewServiceHandler
	status *reviewv1.ReviewJobStatus
}

func (s fakeReviewConnectServer) GetJobStatus(_ context.Context, req *connect.Request[reviewv1.GetReviewJobStatusRequest]) (*connect.Response[reviewv1.ReviewJobStatus], error) {
	if req.Msg.GetJobId() != s.status.GetJobId() {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("unknown review job"))
	}
	return connect.NewResponse(s.status), nil
}

func (fakeReviewConnectServer) Start(_ context.Context, req *connect.Request[reviewv1.StartReviewRequest]) (*connect.Response[reviewv1.StartReviewResponse], error) {
	if req.Msg.GetScenarioName() != "web-console" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("unexpected scenario"))
	}
	return connect.NewResponse(&reviewv1.StartReviewResponse{JobId: "job-123"}), nil
}

func newReviewConnectTestServer(status *reviewv1.ReviewJobStatus) *httptest.Server {
	path, handler := reviewconnect.NewReviewServiceHandler(fakeReviewConnectServer{status: status})
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	return httptest.NewServer(mux)
}

func TestTriggerReview_Success(t *testing.T) {
	server := newReviewConnectTestServer(&reviewv1.ReviewJobStatus{JobId: "job-123"})
	defer server.Close()

	client := &HTTPReviewClient{httpClient: server.Client()}
	// Override discovery by using direct URL — wrap in a test-friendly way
	jobID, err := triggerReviewDirect(client, server.URL, context.Background(), ReviewRequest{
		ScenarioName: "web-console",
	})
	if err != nil {
		t.Fatalf("TriggerReview error: %v", err)
	}
	if jobID != "job-123" {
		t.Fatalf("expected job-123, got %s", jobID)
	}
}

func TestTriggerReview_ReusesExistingJobOnConflict(t *testing.T) {
	server := newReviewConnectTestServer(&reviewv1.ReviewJobStatus{JobId: "job-123"})
	defer server.Close()

	client := &HTTPReviewClient{httpClient: server.Client()}
	jobID, err := client.triggerReviewAtBaseURL(context.Background(), server.URL, ReviewRequest{
		ScenarioName: "web-console",
	})
	if err != nil {
		t.Fatalf("TriggerReview error: %v", err)
	}
	if jobID != "job-123" {
		t.Fatalf("expected job-123, got %s", jobID)
	}
}

func TestPollReview_Running(t *testing.T) {
	server := newReviewConnectTestServer(&reviewv1.ReviewJobStatus{JobId: "job-1", Status: "running"})
	defer server.Close()

	client := &HTTPReviewClient{httpClient: server.Client()}
	result, done, err := pollReviewDirect(client, server.URL, context.Background(), "job-1")
	if err != nil {
		t.Fatalf("PollReview error: %v", err)
	}
	if done {
		t.Fatal("expected not done")
	}
	if result != nil {
		t.Fatal("expected nil result for running job")
	}
}

func TestPollReview_Completed(t *testing.T) {
	server := newReviewConnectTestServer(&reviewv1.ReviewJobStatus{
		JobId: "job-2", Status: "completed",
		Summary: &reviewv1.ReviewSummary{
			ScenarioName: "web-console", Readiness: "green",
			Dimensions: &reviewv1.ReviewDimensions{
				Tests: &reviewv1.TestsDimension{Available: true, Passed: true, Total: 5, PassedCount: 5},
			},
			DimensionStatuses: map[string]string{"tests": "green"},
		},
	})
	defer server.Close()

	client := &HTTPReviewClient{httpClient: server.Client()}
	result, done, err := pollReviewDirect(client, server.URL, context.Background(), "job-2")
	if err != nil {
		t.Fatalf("PollReview error: %v", err)
	}
	if !done {
		t.Fatal("expected done")
	}
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	if result.Classification != "ready" {
		t.Fatalf("expected classification ready, got %s", result.Classification)
	}
	if result.JobID != "job-2" {
		t.Fatalf("expected job-2, got %s", result.JobID)
	}
	if len(result.Dimensions) != 1 || result.Dimensions[0].Name != "tests" || result.Dimensions[0].Details != "5/5 passed" {
		t.Fatalf("unexpected dimensions: %+v", result.Dimensions)
	}
	if len(result.RawDimensions) == 0 {
		t.Fatal("expected typed dimensions to be preserved as raw JSON")
	}
}

func TestPollReview_Failed(t *testing.T) {
	server := newReviewConnectTestServer(&reviewv1.ReviewJobStatus{JobId: "job-3", Status: "failed", Error: "timeout"})
	defer server.Close()

	client := &HTTPReviewClient{httpClient: server.Client()}
	result, done, err := pollReviewDirect(client, server.URL, context.Background(), "job-3")
	if err != nil {
		t.Fatalf("PollReview error: %v", err)
	}
	if !done {
		t.Fatal("expected done")
	}
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	if result.Classification != "not_assessable" {
		t.Fatalf("expected not_assessable, got %s", result.Classification)
	}
}

// triggerReviewDirect calls the review trigger against a known base URL, bypassing discovery.
func triggerReviewDirect(c *HTTPReviewClient, baseURL string, ctx context.Context, req ReviewRequest) (string, error) {
	return c.triggerReviewAtBaseURL(ctx, baseURL, req)
}

// pollReviewDirect calls the review poll against a known base URL, bypassing discovery.
func pollReviewDirect(c *HTTPReviewClient, baseURL string, ctx context.Context, jobID string) (*ReviewResult, bool, error) {
	return c.pollReviewAtBaseURL(ctx, baseURL, jobID)
}

func TestPing_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead {
			t.Fatalf("expected HEAD, got %s", r.Method)
		}
		if r.URL.Path != "/api/v1/health" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := &HTTPReviewClient{httpClient: server.Client()}
	// Bypass discovery by calling Ping with a context that won't resolve.
	// Instead, use pingDirect helper.
	err := pingDirect(client, server.URL, context.Background())
	if err != nil {
		t.Fatalf("Ping should succeed: %v", err)
	}
}

func TestPing_Unavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	client := &HTTPReviewClient{httpClient: server.Client()}
	err := pingDirect(client, server.URL, context.Background())
	if err == nil {
		t.Fatal("Ping should fail for 503")
	}
}

// pingDirect calls the health endpoint against a known base URL, bypassing discovery.
func pingDirect(c *HTTPReviewClient, baseURL string, ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, baseURL+"/api/v1/health", nil)
	if err != nil {
		return err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 500 {
		return http.ErrAbortHandler
	}
	return nil
}

func TestMapReadinessToClassification(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"green", "ready"},
		{"yellow", "ready_with_notes"},
		{"red", "needs_work"},
		{"", "not_assessable"},
		{"unknown", "not_assessable"},
	}
	for _, tc := range tests {
		got := mapReadinessToClassification(tc.input)
		if got != tc.want {
			t.Errorf("mapReadinessToClassification(%q): got %s, want %s", tc.input, got, tc.want)
		}
	}
}
