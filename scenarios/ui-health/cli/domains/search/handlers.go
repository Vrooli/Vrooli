package search

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"connectrpc.com/connect"

	"github.com/vrooli/cli-core/cliapp"
	searchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/search"
	searchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/search/search_v1connect"
)

type handlers struct {
	core      *cliapp.ScenarioApp
	client    searchconnect.SearchServiceClient
	substrate searchconnect.UISubstrateServiceClient
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	return &handlers{
		core:      core,
		client:    searchconnect.NewSearchServiceClient(httpClient, baseURL),
		substrate: searchconnect.NewUISubstrateServiceClient(httpClient, baseURL),
	}
}

// searchSubstrate calls the typed source-anatomy RPC for one scenario.
func (h *handlers) searchSubstrate(ctx cliapp.RunContext) error {
	query, scenario := strings.TrimSpace(ctx.Positional("query")), strings.TrimSpace(ctx.Positional("scenario"))
	if query == "" || scenario == "" {
		return fmt.Errorf("query and scenario are required")
	}
	limit := int32(10)
	if raw := strings.TrimSpace(ctx.Flag("limit")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			limit = int32(parsed)
		}
	}
	if limit > 10 {
		limit = 10
	}
	resp, err := h.substrate.SearchUISubstrate(context.Background(), connect.NewRequest(&searchv1.SearchUISubstrateRequest{Query: query, Scenario: scenario, Limit: limit}))
	if err != nil {
		return substrateSearchError(err)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no UI substrate response")
	}
	lines := make([]string, 0, len(resp.Msg.GetResults())+len(resp.Msg.GetDegradations()))
	for _, hit := range resp.Msg.GetResults() {
		lines = append(lines, fmt.Sprintf("%s [%s, %s, %.2f] — %s", hit.GetTitle(), hit.GetCategory(), hit.GetAttestation(), hit.GetScore(), hit.GetText()))
		for _, e := range hit.GetEvidence() {
			lines = append(lines, fmt.Sprintf("  %s:%d sha256:%s", e.GetPath(), e.GetLine(), e.GetSha256()))
		}
	}
	for _, d := range resp.Msg.GetDegradations() {
		lines = append(lines, fmt.Sprintf("degraded %s: %s", d.GetCode(), d.GetMessage()))
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{Summary: []string{fmt.Sprintf("Found %d source anatomy result(s). Static imports do not prove runtime reachability. Scope: %s", len(resp.Msg.GetResults()), resp.Msg.GetScope())}, ResultsHeading: "UI substrate anatomy", Results: lines})
}

func substrateSearchError(err error) error {
	if connect.CodeOf(err) == connect.CodeNotFound {
		return fmt.Errorf("UI substrate API unavailable: the server returned NOT_FOUND for %s; checked-in source declares this procedure, but active route/build parity is unverified (this is not a zero-result response): %w", searchconnect.UISubstrateServiceSearchUISubstrateProcedure, err)
	}
	return cliapp.WrapAPIError("search UI substrate anatomy", err, nil)
}

// query calls the generated Connect SearchService.Search method. Phase 1
// surfaces the server's Unimplemented response; Phase 3 wires real
// rendering.
func (h *handlers) query(ctx cliapp.RunContext) error {
	text := ctx.Positional("text")
	limit := int32(10)
	if v := strings.TrimSpace(ctx.Flag("limit")); v != "" {
		if parsed, err := strconv.Atoi(v); err == nil && parsed > 0 {
			limit = int32(parsed)
		}
	}
	mode := parseMode(ctx.Flag("mode"))

	resp, err := h.client.Search(context.Background(), connect.NewRequest(&searchv1.SearchRequest{
		Query: text,
		Limit: limit,
		Mode:  mode,
	}))
	if err != nil {
		return cliapp.WrapAPIError(fmt.Sprintf("search %q", text), err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no search response")
	}
	results := make([]string, 0, len(resp.Msg.Results))
	for i, r := range resp.Msg.Results {
		full := strings.TrimSpace(strings.Join([]string{r.GetScenario(), r.GetSlot(), r.GetDisplayName()}, " "))
		desc := truncate(r.GetDescription(), 80)
		provenance := ""
		if p := r.GetProvenance(); p != nil {
			provenance = " provenance=" + p.GetProvenance().String()
		}
		results = append(results, fmt.Sprintf("%d. %s — %s [score=%.3f file=%s%s]",
			i+1, full, desc, r.GetScore(), r.GetFilePath(), provenance))
	}
	if len(results) == 0 {
		results = append(results, "(no matches)")
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Found %d result(s) (mode=%s).", len(resp.Msg.Results), resp.Msg.ModeUsed.String())},
		ResultsHeading: "Results",
		Results:        results,
	})
}

func truncate(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

// status calls the generated Connect SearchService.Status method.
func (h *handlers) status(ctx cliapp.RunContext) error {
	resp, err := h.client.Status(context.Background(), connect.NewRequest(&searchv1.StatusRequest{}))
	if err != nil {
		return cliapp.WrapAPIError("search status", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no status response")
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{
		Summary: []string{
			fmt.Sprintf("Available: %v", resp.Msg.Available),
			fmt.Sprintf("Ollama: %v  Qdrant: %v  Indexed: %d", resp.Msg.Ollama, resp.Msg.Qdrant, resp.Msg.IndexedCount),
		},
		ResultsHeading: "Backend status",
		Results:        []string{},
	})
}

// parseMode maps the CLI --mode flag to the proto enum. Empty / unknown
// values fall back to UNSPECIFIED (let the server choose).
func parseMode(s string) searchv1.Mode {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "ai":
		return searchv1.Mode_MODE_AI
	case "text":
		return searchv1.Mode_MODE_TEXT
	default:
		return searchv1.Mode_MODE_UNSPECIFIED
	}
}
