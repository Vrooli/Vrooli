package execution

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	reviewv1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/review"
	reviewconnect "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/review/review_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
)

// ReviewClient calls git-control-tower's unified review API.
// DOC: docs/internal/SEAMS.md#review-client
type ReviewClient interface {
	// TriggerReview starts a review run and returns the job ID.
	TriggerReview(ctx context.Context, req ReviewRequest) (string, error)
	// PollReview checks review job status. Returns result, done flag, and error.
	PollReview(ctx context.Context, jobID string) (*ReviewResult, bool, error)
	// Ping checks whether git-control-tower is reachable.
	Ping(ctx context.Context) error
}

// ReviewThresholds configures readiness criteria passed to git-control-tower.
type ReviewThresholds struct {
	CodeQualityMinScore   float64 `json:"codeQualityMinScore"`
	TestMinPassRate       float64 `json:"testMinPassRate"`
	MaxBlockingViolations int     `json:"maxBlockingViolations"`
	MaxWarnings           int     `json:"maxWarnings"`
	RequireScreenshots    bool    `json:"requireScreenshots"`
	RequireTests          bool    `json:"requireTests"`
}

// ReviewRequest describes what to review.
type ReviewRequest struct {
	ScenarioName  string            `json:"scenarioName"`
	ExpectedPaths []string          `json:"expectedPaths,omitempty"`
	SandboxID     string            `json:"sandboxId,omitempty"`
	Thresholds    *ReviewThresholds `json:"thresholds,omitempty"`
}

// HTTPReviewClient implements ReviewClient using git-control-tower's HTTP API.
type HTTPReviewClient struct {
	httpClient *http.Client
}

// NewHTTPReviewClient creates a review client. If httpClient is nil, a default
// client with 30s timeout is used.
func NewHTTPReviewClient(httpClient *http.Client) *HTTPReviewClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &HTTPReviewClient{httpClient: httpClient}
}

func resolveGitControlTowerBaseURL(ctx context.Context) (string, error) {
	baseURL, err := discovery.ResolveScenarioURLDefault(ctx, "git-control-tower")
	if err != nil {
		return "", fmt.Errorf("resolve git-control-tower: %w", err)
	}
	return strings.TrimRight(baseURL, "/"), nil
}

// TriggerReview starts a review run and returns the job ID.
func (c *HTTPReviewClient) TriggerReview(ctx context.Context, req ReviewRequest) (string, error) {
	baseURL, err := resolveGitControlTowerBaseURL(ctx)
	if err != nil {
		return "", err
	}
	return c.triggerReviewAtBaseURL(ctx, baseURL, req)
}

func (c *HTTPReviewClient) triggerReviewAtBaseURL(ctx context.Context, baseURL string, req ReviewRequest) (string, error) {
	client := reviewconnect.NewReviewServiceClient(c.httpClient, strings.TrimRight(baseURL, "/"))
	response, err := client.Start(ctx, connect.NewRequest(&reviewv1.StartReviewRequest{
		// Zero means git-control-tower resolves its active/root repository.
		ScenarioName: req.ScenarioName,
		Thresholds:   reviewThresholdsProto(req.Thresholds),
	}))
	if err != nil {
		return "", fmt.Errorf("start typed review: %w", err)
	}
	jobID := strings.TrimSpace(response.Msg.GetJobId())
	if jobID == "" {
		return "", fmt.Errorf("review response missing job id")
	}
	return jobID, nil
}

func reviewThresholdsProto(input *ReviewThresholds) *reviewv1.ReadinessThresholds {
	if input == nil {
		return nil
	}
	return &reviewv1.ReadinessThresholds{
		CodeQualityMinScore: input.CodeQualityMinScore, TestMinPassRate: input.TestMinPassRate,
		MaxBlockingViolations: int32(input.MaxBlockingViolations), MaxWarnings: int32(input.MaxWarnings),
		RequireScreenshots: input.RequireScreenshots, RequireTests: input.RequireTests,
	}
}

// PollReview checks review job status. Returns result, done flag, and error.
func (c *HTTPReviewClient) PollReview(ctx context.Context, jobID string) (*ReviewResult, bool, error) {
	baseURL, err := resolveGitControlTowerBaseURL(ctx)
	if err != nil {
		return nil, false, err
	}
	return c.pollReviewAtBaseURL(ctx, baseURL, jobID)
}

func (c *HTTPReviewClient) pollReviewAtBaseURL(ctx context.Context, baseURL, jobID string) (*ReviewResult, bool, error) {
	client := reviewconnect.NewReviewServiceClient(c.httpClient, strings.TrimRight(baseURL, "/"))
	response, err := client.GetJobStatus(ctx, connect.NewRequest(&reviewv1.GetReviewJobStatusRequest{
		// Zero means git-control-tower resolves its active/root repository.
		JobId: jobID,
	}))
	if err != nil {
		return nil, false, fmt.Errorf("get typed review status: %w", err)
	}
	return mapJobToResult(response.Msg)
}

// mapJobToResult converts a typed git-control-tower job status to an execution ReviewResult.
func mapJobToResult(job *reviewv1.ReviewJobStatus) (*ReviewResult, bool, error) {
	status := strings.ToLower(strings.TrimSpace(job.GetStatus()))

	switch status {
	case "completed":
		result := &ReviewResult{
			JobID:      job.GetJobId(),
			ReviewedAt: nowRFC3339(),
		}
		if summary := job.GetSummary(); summary != nil {
			result.Classification = mapReadinessToClassification(summary.GetReadiness())
			result.Summary = fmt.Sprintf("Scenario %s readiness: %s", summary.GetScenarioName(), summary.GetReadiness())
			if dimensions := summary.GetDimensions(); dimensions != nil {
				if raw, err := protojson.Marshal(dimensions); err == nil {
					result.RawDimensions = raw
					result.Dimensions = parseDimensions(raw, summary.GetDimensionStatuses())
				}
			}
		} else {
			result.Classification = "not_assessable"
			result.Summary = "review completed without summary"
		}
		return result, true, nil

	case "failed":
		result := &ReviewResult{
			JobID:          job.GetJobId(),
			Classification: "not_assessable",
			Summary:        "review failed: " + job.GetError(),
			ReviewedAt:     nowRFC3339(),
		}
		return result, true, nil

	default:
		// Still running (pending, running, etc.)
		return nil, false, nil
	}
}

func mapReadinessToClassification(readiness string) string {
	switch strings.ToLower(strings.TrimSpace(readiness)) {
	case "green":
		return "ready"
	case "yellow":
		return "ready_with_notes"
	case "red":
		return "needs_work"
	default:
		return "not_assessable"
	}
}

// dimensionEntry is used for parsing the raw dimensions JSON.
type dimensionEntry struct {
	Available          bool    `json:"available"`
	Score              float64 `json:"score"`
	Violations         int     `json:"violations"`
	BlockingViolations int     `json:"blockingViolations"`
	Passed             bool    `json:"passed"`
	Total              int     `json:"total"`
	PassedCount        int     `json:"passedCount"`
	FailedCount        int     `json:"failedCount"`
	Warnings           int     `json:"warnings"`
	Stale              bool    `json:"stale"`
	ScreenshotCount    int     `json:"screenshotCount"`
	TracedFiles        int     `json:"tracedFiles"`
	TotalFiles         int     `json:"totalFiles"`
}

// Ping checks whether git-control-tower is reachable by issuing a HEAD request
// to its health endpoint.
func (c *HTTPReviewClient) Ping(ctx context.Context) error {
	baseURL, err := resolveGitControlTowerBaseURL(ctx)
	if err != nil {
		return err
	}
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(pingCtx, http.MethodHead, baseURL+"/api/v1/health", nil)
	if err != nil {
		return fmt.Errorf("create ping request: %w", err)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("GCT unreachable: %w", err)
	}
	if closeErr := resp.Body.Close(); closeErr != nil {
		slog.Debug("execution: close GCT ping body failed", "err", closeErr)
	}
	if resp.StatusCode >= 500 {
		return fmt.Errorf("GCT returned status %d", resp.StatusCode)
	}
	return nil
}

// parseDimensions builds ReviewDimension entries using GCT-provided statuses
// (single source of truth) and raw dimension data for detail text.
func parseDimensions(raw json.RawMessage, statuses map[string]string) []ReviewDimension {
	if len(raw) == 0 {
		return nil
	}
	var dims map[string]dimensionEntry
	if err := json.Unmarshal(raw, &dims); err != nil {
		return nil
	}
	var result []ReviewDimension
	for name, dim := range dims {
		status := statuses[name]
		if status == "" {
			if !dim.Available {
				status = "skipped"
			} else {
				status = "green"
			}
		}

		var details string
		switch name {
		case "codeQuality":
			if dim.Violations > 0 || dim.Score > 0 {
				details = fmt.Sprintf("%.1f score, %d violations", dim.Score, dim.Violations)
			}
		case "tests":
			if dim.Total > 0 {
				details = fmt.Sprintf("%d/%d passed", dim.PassedCount, dim.Total)
			}
		case "standards":
			if dim.BlockingViolations > 0 {
				details = fmt.Sprintf("%d blocking violations", dim.BlockingViolations)
			} else if dim.Warnings > 0 {
				details = fmt.Sprintf("%d warnings", dim.Warnings)
			}
		}

		result = append(result, ReviewDimension{
			Name:    name,
			Status:  status,
			Details: details,
		})
	}
	return result
}
