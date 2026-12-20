package scores

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"

	scoringv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-completeness-scoring/v1/scoring"
	scoringconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-completeness-scoring/v1/scoring/scoring_v1connect"
	"google.golang.org/protobuf/proto"

	"github.com/vrooli/cli-core/cliapp"
)

// handlers closes over the Connect client so each subcommand has typed API
// access without re-resolving the base URL.
type handlers struct {
	client     scoringconnect.ScoreServiceClient
	httpClient connect.HTTPClient
	baseURL    string
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	httpClient, baseURL := cliapp.NewConnectHTTPClientWithTimeout(core, 45*time.Second)
	return &handlers{
		client:     scoringconnect.NewScoreServiceClient(httpClient, baseURL),
		httpClient: httpClient,
		baseURL:    baseURL,
	}
}

type maturitySearchRequest struct {
	Query    string `json:"query"`
	Scenario string `json:"scenario"`
}

type maturitySearchResponse struct {
	Query        string                      `json:"query"`
	Scenario     string                      `json:"scenario"`
	Source       string                      `json:"source"`
	Basis        string                      `json:"basis"`
	Results      []maturitySearchResult      `json:"results"`
	Degradations []maturitySearchDegradation `json:"degradations"`
}

type maturitySearchResult struct {
	ID           string                      `json:"id"`
	Title        string                      `json:"title"`
	Score        float64                     `json:"score"`
	Snippet      string                      `json:"snippet"`
	Path         string                      `json:"path"`
	Scenario     string                      `json:"scenario"`
	Source       string                      `json:"source"`
	Basis        string                      `json:"basis"`
	CalculatedAt string                      `json:"calculatedAt"`
	Digest       string                      `json:"digest"`
	Maturity     json.RawMessage             `json:"maturity"`
	Composite    json.RawMessage             `json:"composite"`
	Freshness    json.RawMessage             `json:"freshness"`
	Approximate  bool                        `json:"approximate"`
	Degradations []maturitySearchDegradation `json:"degradations"`
}

type maturitySearchDegradation struct {
	Code   string `json:"code"`
	State  string `json:"state,omitempty"`
	Reason string `json:"reason"`
}

// search calls the scenario-scoped owner adapter, preserving its provenance,
// cached maturity and independent freshness fields in JSON output.
func (h *handlers) search(ctx cliapp.RunContext) error {
	query := strings.TrimSpace(ctx.Positional("query"))
	scenario := strings.TrimSpace(ctx.Positional("scenario"))
	if query == "" || scenario == "" {
		return fmt.Errorf("query and one scenario scope are required")
	}
	body, err := json.Marshal(maturitySearchRequest{Query: query, Scenario: scenario})
	if err != nil {
		return fmt.Errorf("encode maturity search request: %w", err)
	}
	endpoint, err := url.JoinPath(h.baseURL, "api/v1/search/scores")
	if err != nil {
		return fmt.Errorf("build maturity search endpoint: %w", err)
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create maturity search request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := h.httpClient.Do(req)
	if err != nil {
		return cliapp.WrapAPIError("search cached maturity evidence", err, nil)
	}
	defer resp.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read maturity search response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("search cached maturity evidence: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(responseBody)))
	}
	var result maturitySearchResponse
	if err := json.Unmarshal(responseBody, &result); err != nil {
		return fmt.Errorf("decode maturity search response: %w", err)
	}
	if ctx.JSON() {
		return cliapp.PrintReportJSON(ctx.Stdout(), result)
	}
	if _, err := fmt.Fprintf(ctx.Stdout(), "Query: %s\nScenario: %s\nEvidence: %s (%s)\n", result.Query, result.Scenario, result.Source, result.Basis); err != nil {
		return err
	}
	if len(result.Results) == 0 {
		message := "No matching cached maturity evidence; this does not establish a current test pass."
		if len(result.Degradations) > 0 {
			message = "Cached maturity evidence is unavailable or degraded; this is not a zero-result finding or a current test pass."
		}
		if _, err := fmt.Fprintln(ctx.Stdout(), message); err != nil {
			return err
		}
	}
	for _, hit := range result.Results {
		if _, err := fmt.Fprintf(ctx.Stdout(), "\n%s (relevance %.3f)\n%s\nPath: %s\nSnapshot: %s\nDigest: %s\nApproximate: %t\nMaturity: %s\nComposite: %s\nFreshness: %s\n", hit.Title, hit.Score, hit.Snippet, hit.Path, hit.CalculatedAt, hit.Digest, hit.Approximate, prettyJSON(hit.Maturity), prettyJSON(hit.Composite), prettyJSON(hit.Freshness)); err != nil {
			return err
		}
		for _, degradation := range hit.Degradations {
			if _, err := fmt.Fprintf(ctx.Stdout(), "Evidence degraded (%s/%s): %s\n", degradation.Code, degradation.State, degradation.Reason); err != nil {
				return err
			}
		}
	}
	for _, degradation := range result.Degradations {
		if _, err := fmt.Fprintf(ctx.Stdout(), "Search degraded (%s): %s\n", degradation.Code, degradation.Reason); err != nil {
			return err
		}
	}
	return nil
}

func prettyJSON(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return "unknown"
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, raw, "", "  "); err != nil {
		return string(raw)
	}
	return pretty.String()
}

// get calls ScoreService.GetScore. Output routing: --json emits the proto
// wire shape (identical to a direct curl of the RPC); human consumers get
// the formatted status report (format.go).
func (h *handlers) get(ctx cliapp.RunContext) error {
	scenario := ctx.Positional("scenario")
	resp, err := h.client.GetScore(context.Background(), connect.NewRequest(&scoringv1.GetScoreRequest{
		Scenario: scenario,
	}))
	if err != nil {
		return cliapp.WrapAPIError("get score", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no score response")
	}

	return renderScoreResponse(ctx, resp.Msg, FormatReport)
}

func (h *handlers) trend(ctx cliapp.RunContext) error {
	limit, err := parseOptionalInt32Flag(ctx, "limit")
	if err != nil {
		return err
	}
	resp, err := h.client.GetScoreTrend(context.Background(), connect.NewRequest(&scoringv1.GetScoreTrendRequest{
		Scenario: ctx.Positional("scenario"),
		Limit:    limit,
	}))
	if err != nil {
		return cliapp.WrapAPIError("get score trend", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no score trend response")
	}
	return renderScoreResponse(ctx, resp.Msg, FormatTrend)
}

func (h *handlers) list(ctx cliapp.RunContext) error {
	limit, err := parseOptionalInt32Flag(ctx, "page_size")
	if err != nil {
		return err
	}
	req := &scoringv1.ListScoresRequest{
		SortBy:    sortByFlag(ctx.Flag("sort")),
		Order:     sortOrderFlag(ctx.Flag("order")),
		PageSize:  limit,
		PageToken: ctx.Flag("page-token"),
		Rung:      ctx.Flag("rung"),
		Category:  ctx.Flag("category"),
		Recompute: ctx.BoolFlag("recompute"),
	}
	if v := strings.TrimSpace(ctx.Flag("min-score")); v != "" {
		parsed, err := parseInt32(v)
		if err != nil {
			return fmt.Errorf("--min-score must be an integer: %w", err)
		}
		req.MinScore = &parsed
	}
	if v := strings.TrimSpace(ctx.Flag("max-score")); v != "" {
		parsed, err := parseInt32(v)
		if err != nil {
			return fmt.Errorf("--max-score must be an integer: %w", err)
		}
		req.MaxScore = &parsed
	}
	resp, err := h.client.ListScores(context.Background(), connect.NewRequest(req))
	if err != nil {
		return cliapp.WrapAPIError("list scores", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no score list response")
	}
	return renderScoreResponse(ctx, resp.Msg, FormatList)
}

// renderScoreResponse keeps the human and proto-JSON output paths identical
// across get, trend, and list while avoiding work when JSON output is selected.
func renderScoreResponse[T proto.Message](ctx cliapp.RunContext, response T, human func(T) string) error {
	if ctx.JSON() {
		return cliapp.PrintProtoJSON(ctx.Stdout(), response)
	}
	_, err := fmt.Fprint(ctx.Stdout(), human(response))
	return err
}

func parseOptionalInt32Flag(ctx cliapp.RunContext, name string) (int32, error) {
	value := strings.TrimSpace(ctx.Flag(name))
	if value == "" {
		return 0, nil
	}
	parsed, err := parseInt32(value)
	if err != nil {
		return 0, fmt.Errorf("--%s must be an integer: %w", name, err)
	}
	return parsed, nil
}

func parseInt32(value string) (int32, error) {
	parsed, err := strconv.ParseInt(value, 10, 32)
	if err != nil {
		return 0, err
	}
	return int32(parsed), nil
}

func sortByFlag(value string) scoringv1.ScoreSortBy {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "rung":
		return scoringv1.ScoreSortBy_SCORE_SORT_BY_RUNG
	case "last-scored", "last_scored", "freshness":
		return scoringv1.ScoreSortBy_SCORE_SORT_BY_LAST_SCORED
	case "scenario", "name":
		return scoringv1.ScoreSortBy_SCORE_SORT_BY_SCENARIO
	case "priority":
		return scoringv1.ScoreSortBy_SCORE_SORT_BY_PRIORITY
	default:
		return scoringv1.ScoreSortBy_SCORE_SORT_BY_COMPOSITE
	}
}

func sortOrderFlag(value string) scoringv1.SortOrder {
	if strings.EqualFold(strings.TrimSpace(value), "asc") {
		return scoringv1.SortOrder_SORT_ORDER_ASC
	}
	return scoringv1.SortOrder_SORT_ORDER_DESC
}
