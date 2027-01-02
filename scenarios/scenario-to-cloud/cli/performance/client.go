// Package performance is the CLI surface of the deployment performance
// measures: average total deployment time and downtime (and their
// count/avg/min/max summary) over a time window. The window is resolved by the
// server from the canonical token, so the CLI and a Measures answer agree.
package performance

import (
	"context"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"
	measuresv1 "github.com/vrooli/vrooli/packages/proto/gen/go/measures/v1"
	deploymentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments/deploymentsv1connect"

	"scenario-to-cloud/cli/internal/transport"
)

// DefaultWindow is the token used when the caller names none.
const DefaultWindow = "this_month"

// Client provides typed access to the deployment performance RPCs.
type Client struct {
	service deploymentsv1connect.DeploymentsServiceClient
}

// NewClient builds the client over the shared transport.
func NewClient(tr transport.Transport) *Client {
	return &Client{service: deploymentsv1connect.NewDeploymentsServiceClient(tr.HTTP, tr.BaseURL)}
}

// Duration returns the average total deployment time summary.
func (c *Client) Duration(ctx context.Context, window, environment, scenarioID string) (*deploymentsv1.DeploymentPerformanceSummary, error) {
	return c.call(ctx, "duration", window, environment, scenarioID)
}

// Downtime returns the average measured downtime summary.
func (c *Client) Downtime(ctx context.Context, window, environment, scenarioID string) (*deploymentsv1.DeploymentPerformanceSummary, error) {
	return c.call(ctx, "downtime", window, environment, scenarioID)
}

// Summary returns the full count/avg/min/max summary for both metrics.
func (c *Client) Summary(ctx context.Context, window, environment, scenarioID string) (*deploymentsv1.DeploymentPerformanceSummary, error) {
	return c.call(ctx, "summary", window, environment, scenarioID)
}

func (c *Client) call(ctx context.Context, which, window, environment, scenarioID string) (*deploymentsv1.DeploymentPerformanceSummary, error) {
	req := connect.NewRequest(&deploymentsv1.SummarizeDeploymentPerformanceRequest{
		Window:      windowProto(window),
		Environment: optional(environment),
		ScenarioId:  optional(scenarioID),
	})
	var (
		resp *connect.Response[deploymentsv1.DeploymentPerformanceSummary]
		err  error
	)
	switch which {
	case "duration":
		resp, err = c.service.SummarizeDeploymentDuration(ctx, req)
	case "downtime":
		resp, err = c.service.SummarizeDeploymentDowntime(ctx, req)
	default:
		resp, err = c.service.SummarizeDeploymentPerformance(ctx, req)
	}
	if err != nil {
		return nil, err
	}
	return resp.Msg, nil
}

func optional(v string) *string {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return &v
}

// windowProto maps a canonical token to the structured TimeWindow message. An
// unknown token is left unset; the server then applies the measure default.
func windowProto(token string) *measuresv1.TimeWindow {
	t := measuresv1.TimeWindowToken_TIME_WINDOW_TOKEN_UNSPECIFIED
	switch strings.ToLower(strings.TrimSpace(token)) {
	case "this_week":
		t = measuresv1.TimeWindowToken_TIME_WINDOW_TOKEN_THIS_WEEK
	case "last_7d":
		t = measuresv1.TimeWindowToken_TIME_WINDOW_TOKEN_LAST_7D
	case "last_30d":
		t = measuresv1.TimeWindowToken_TIME_WINDOW_TOKEN_LAST_30D
	case "this_month", "":
		t = measuresv1.TimeWindowToken_TIME_WINDOW_TOKEN_THIS_MONTH
	case "last_month":
		t = measuresv1.TimeWindowToken_TIME_WINDOW_TOKEN_LAST_MONTH
	case "this_quarter":
		t = measuresv1.TimeWindowToken_TIME_WINDOW_TOKEN_THIS_QUARTER
	default:
		return nil
	}
	return &measuresv1.TimeWindow{Window: &measuresv1.TimeWindow_Token{Token: t}}
}

// formatMs renders a millisecond value as a compact human duration.
func formatMs(ms float64) string {
	d := time.Duration(ms) * time.Millisecond
	return fmt.Sprintf("%s (%d ms)", d.Round(time.Millisecond), int64(ms))
}
