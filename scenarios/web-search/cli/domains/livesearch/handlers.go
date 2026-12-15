package livesearch

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
	livesearchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/livesearch"
	livesearchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/livesearch/livesearch_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/shared"

	"github.com/vrooli/cli-core/cliapp"
	authority "github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/cli-core/keycatalog"

	"web-search/cli/internal/cliutil"
)

type handlers struct {
	getenv           func(string) string
	agentCredentials func(context.Context) (authority.AgentCredentials, error)
	core             *cliapp.ScenarioApp
	client           livesearchconnect.LiveSearchServiceClient
}

// searchClientTimeout bounds live-search RPCs. With --synthesis the Search
// call carries the L1 LLM pass (60s server budget, longer when the model
// cold-loads on a CPU-resident ollama), so the scenario default 30s client
// would abort mid-synthesis.
const searchClientTimeout = 2 * time.Minute

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	httpClient, baseURL := cliapp.NewConnectHTTPClientWithTimeout(core, searchClientTimeout)
	return &handlers{
		core:             core,
		getenv:           os.Getenv,
		agentCredentials: authority.ResolveAgentCredentials,
		client:           livesearchconnect.NewLiveSearchServiceClient(httpClient, baseURL),
	}
}

func (h *handlers) search(ctx cliapp.RunContext) error {
	query := ctx.Positional("query")
	req := connect.NewRequest(&livesearchv1.SearchRequest{
		Query:      query,
		Limit:      cliutil.ParseInt32(ctx.Flag("limit")),
		Synthesize: ctx.BoolFlag("synthesis"),
	})
	resp, err := h.client.Search(context.Background(), req)
	if err != nil {
		return cliutil.ResearchError("live search", err)
	}
	return renderSearch(ctx, query, resp, err, true)
}

func (h *handlers) ownerAssertion(ctx context.Context) (string, error) {
	credentials, err := h.agentCredentials(ctx)
	if err != nil || credentials.BaselineToken != "" || credentials.OperationToken != "" || credentials.LegacyToken != "" {
		return "", fmt.Errorf("bound search requires an independent owner")
	}
	return h.getenv("CF_ACCESS_JWT_ASSERTION"), nil
}

func (h *handlers) connected(ctx cliapp.RunContext) error {
	assertion, err := h.ownerAssertion(context.Background())
	if err != nil {
		return err
	}
	query := ctx.Positional("query")
	rawLimit := ctx.Flag("limit")
	limit := cliutil.ParseInt32(rawLimit)
	if rawLimit != "" && (limit < 1 || limit > 20) {
		return fmt.Errorf("limit must be between 1 and 20")
	}
	req := connect.NewRequest(&livesearchv1.SearchBoundRequest{
		Query: query, Limit: limit, Synthesize: ctx.BoolFlag("synthesis"),
		Connection: ctx.Flag("connection"), Provider: ctx.Flag("provider"),
	})
	client, err := boundClient(h.core.APIRootBase(), req, assertion)
	if err != nil {
		return err
	}
	resp, err := client.SearchBound(context.Background(), req)
	return renderSearch(ctx, query, resp, err, false)
}

func renderSearch(ctx cliapp.RunContext, query string, resp *connect.Response[livesearchv1.SearchResponse], err error, public bool) error {
	if err != nil {
		return cliapp.WrapAPIError("live search", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no search response")
	}

	msg := resp.Msg
	results := make([]string, 0, len(msg.Results))
	for i, r := range msg.Results {
		results = append(results, formatResult(i, r))
	}

	summary := []string{fmt.Sprintf("%d result(s) for %q%s.", len(msg.Results), query, provenanceSuffix(msg))}
	if public && len(msg.Results) == 0 && !msg.Degraded {
		summary = append(summary, cliutil.DiscoveryHint)
	}
	if msg.Degraded {
		summary = append(summary, fmt.Sprintf("Degraded: %s", msg.DegradedReason))
	}
	if warning := formatEngineWarning(msg.DegradedEngines); warning != "" {
		summary = append(summary, warning)
	}
	if syn := msg.Synthesis; syn != nil {
		summary = append(summary, formatSynthesis(syn))
	}

	return cliapp.RenderProtoList(ctx, msg, cliapp.ListReport{
		Summary:        summary,
		ResultsHeading: "Results",
		Results:        results,
		RetrievalHints: []string{
			"`search <query> --synthesis` — add an always-cited snippet synthesis",
			"`search <query> --limit N` — cap the number of results",
		},
	})
}

// --- helpers ---

// formatEngineWarning renders the per-query engine-degradation signal as a
// single warning line ("results may be partial"), or "" when every engine
// answered.
func formatEngineWarning(issues []*sharedv1.EngineIssue) string {
	if len(issues) == 0 {
		return ""
	}
	parts := make([]string, 0, len(issues))
	for _, issue := range issues {
		if issue == nil {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s: %s", issue.Engine, issue.Reason))
	}
	if len(parts) == 0 {
		return ""
	}
	return fmt.Sprintf("⚠ %d engine(s) unavailable (%s) — results may be partial.", len(parts), strings.Join(parts, "; "))
}

func provenanceSuffix(msg *livesearchv1.SearchResponse) string {
	if msg.Cached {
		return " (cached)"
	}
	return ""
}

func formatResult(i int, r *sharedv1.SearchResult) string {
	if r == nil {
		return "(nil)"
	}
	return fmt.Sprintf("[%d] %s — %s (%s, score=%.3f)\n    %s", i, r.Title, r.Url, r.Engine, r.Score, r.Snippet)
}

func formatSynthesis(s *livesearchv1.Synthesis) string {
	if s.Abstained {
		text := strings.TrimSpace(s.Text)
		if text == "" {
			text = "sources insufficient or disagree"
		}
		return fmt.Sprintf("Synthesis abstained: %s", text)
	}
	cites := make([]string, 0, len(s.Citations))
	for _, c := range s.Citations {
		cites = append(cites, fmt.Sprintf("[%d]", c.ResultIndex))
	}
	return fmt.Sprintf("Synthesis: %s (cites %s)", strings.TrimSpace(s.Text), strings.Join(cites, " "))
}

// Use a separate route so an older server cannot ignore account selection and
// send the query to default providers. Never redirect the owner's assertion.
func boundClient(base string, req *connect.Request[livesearchv1.SearchBoundRequest], assertion string) (livesearchconnect.LiveSearchServiceClient, error) {
	id, connector := req.Msg.GetConnection(), req.Msg.GetProvider()
	if strings.TrimSpace(id) == "" || strings.TrimSpace(connector) == "" || strings.ContainsAny(id+connector, "\r\n\x00") {
		return nil, fmt.Errorf("specify both --connection and --provider")
	}
	if strings.TrimSpace(assertion) == "" {
		return nil, fmt.Errorf("signed owner session required (CF_ACCESS_JWT_ASSERTION)")
	}
	if !keycatalog.SecureBase(base) {
		return nil, fmt.Errorf("bound search requires HTTPS or loopback")
	}
	req.Header().Set("Cf-Access-Jwt-Assertion", assertion)
	client := &http.Client{Timeout: searchClientTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return livesearchconnect.NewLiveSearchServiceClient(client, strings.TrimRight(base, "/")), nil
}
