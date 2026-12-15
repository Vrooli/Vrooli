package query

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"

	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
	routingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing/routing_v1connect"

	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

// handlers bundles the closure over *cliapp.ScenarioApp so the query handler
// has typed access to the RoutingService client without re-resolving it.
type handlers struct {
	core   *cliapp.ScenarioApp
	client routingconnect.RoutingServiceClient
	owner  routingconnect.RoutingServiceClient
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	h := &handlers{
		core:   core,
		client: routingconnect.NewRoutingServiceClient(httpClient, baseURL),
	}
	if localhttp.Supported {
		ownerClient := &http.Client{
			Transport:     localhttp.NewScenarioTransport("search-hub", false),
			Timeout:       core.HTTPClient.Timeout(),
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
		h.owner = routingconnect.NewRoutingServiceClient(ownerClient, localhttp.BaseURL)
	}
	return h
}

// Use the owner socket for a local CLI query with no selected network API or
// credential. Managed runs and explicitly authorized network calls keep
// their original transport and proof.
func (h *handlers) useLocalQuery(request *routingv1.QueryRequest) bool {
	if h.owner == nil || h.core == nil || slices.Contains(request.GetTypes(), subscriberProviderID) ||
		strings.TrimSpace(h.core.Config.Token) != "" || cliutil.IsAgentControlledContext() || strings.TrimSpace(os.Getenv(cliutil.AgentSessionEnv)) != "" {
		return false
	}
	for _, env := range cliapp.StandardScenarioEnv("search-hub", cliapp.ScenarioEnvOptions{}).TokenEnvVars {
		if strings.TrimSpace(os.Getenv(env)) != "" {
			return false
		}
	}
	opts := h.core.APIBaseOptions()
	opts.PortDetector = nil
	switch cliutil.ResolveAPIBase(opts).Source {
	case "override", "environment", "config", "port-environment":
		return false
	default:
		return true
	}
}

// query fans a natural-language query out across registered providers via
// RoutingService.Query and renders the by-provider grouping in operator-friendly
// form (which corpora were searched, per-corpus counts, provenance per hit, and
// how to expand the search). `--json` emits the raw QueryResponse for scripting.
func (h *handlers) queryCall(ctx cliapp.OperationContext) (*routingv1.QueryResponse, error) {
	text := strings.TrimSpace(ctx.Positional("text"))
	if text == "" {
		return nil, fmt.Errorf("a query text positional is required, e.g. `search-hub query \"restart a scenario\" --type command`")
	}

	req := &routingv1.QueryRequest{
		Query:   text,
		Types:   splitTypes(ctx.Flag("type")),
		All:     ctx.BoolFlag("all"),
		Group:   strings.TrimSpace(ctx.Flag("group")),
		Scope:   strings.TrimSpace(ctx.Flag("scope")),
		Limit:   parseLimit(ctx.Flag("limit")),
		Explain: ctx.BoolFlag("explain"),
	}

	var resp *connect.Response[routingv1.QueryResponse]
	var err error
	if h.useLocalQuery(req) {
		resp, err = h.owner.Query(context.Background(), connect.NewRequest(req))
		// During a rolling upgrade the previous API may still have only
		// TCP ingress. A missing socket permits ordinary network search.
		if errors.Is(err, os.ErrNotExist) {
			resp, err = h.client.Query(context.Background(), connect.NewRequest(req))
		}
	} else {
		resp, err = h.client.Query(context.Background(), connect.NewRequest(req))
	}
	if err != nil {
		return nil, cliapp.WrapAPIError(fmt.Sprintf("query %q", text), err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("server returned no query response")
	}
	return resp.Msg, nil
}

func (h *handlers) queryReport(ctx cliapp.OperationContext, msg *routingv1.QueryResponse) cliapp.ListReport {
	totalHits, hitCountLabel := responseHitCount(msg)
	showAllResults := ctx != nil && ctx.BoolFlag("show-all-results")
	showDiagnostics := showAllResults || (ctx != nil && ctx.BoolFlag("explain"))

	// A missing live owner is conclusive about coverage. Repeating the
	// query or broadening it cannot establish the requested state.
	if !showDiagnostics && totalHits == 0 && len(msg.GetCorporaSearched()) == 0 && len(msg.GetQueryParts()) == 1 {
		part := msg.GetQueryParts()[0]
		if part.GetStatus() == routingv1.QueryPartEvidence_STATUS_NOT_ROUTED && part.GetReason() == "no_live_state_owner" {
			return cliapp.ListReport{Summary: []string{partReasonText(part.GetReason())}, RetrievalHints: []string{"Check the responsible service directly. Historical results cannot confirm current state."}}
		}
	}
	degradation := responseDegradationSummary(msg)
	summary := []string{
		fmt.Sprintf("%s · %d %s%s.",
			reportedCorpusSummary(msg), totalHits, hitCountLabel, degradation),
	}
	if showDiagnostics {
		summary = append(summary, fmt.Sprintf("Latency: %dms. Ranking: %s (ordered by %s descending).", msg.GetLatencyMs(), rankingMode(msg.GetReranked()), orderedBy(msg)))
	}
	if len(msg.GetRoutingExplanation()) > 0 {
		summary = append(summary, "Routing:")
		for _, line := range msg.GetRoutingExplanation() {
			summary = append(summary, "  • "+line)
		}
	}

	view := renderResults(ctx, msg)
	hints := view.actionHints()
	if hint := taskContinuationHint(msg); hint != "" {
		hints = append([]string{hint}, hints...)
	}
	switch {
	case totalHits == 0 && degradation != "":
		hints = append(hints, "Coverage was incomplete. Check the owner directly or use --explain to see which routes failed.")
	case totalHits == 0:
		hints = append(hints, "Try a broader capability phrase, or use --group if you know the owner.")
	case allWeak(view.hits):
		hints = append(hints, "The visible matches are weak. Check the owner or ask a narrower question before relying on them.")
	}

	return cliapp.ListReport{
		Summary:        summary,
		ResultsHeading: view.heading,
		Results:        view.lines,
		RetrievalHints: hints,
	}
}

// The visible rows and their evidence travel together. No second selector
// reconstructs the display budget for warnings or next actions.
type resultView struct {
	heading, query string
	lines          []string
	hits           []*routingv1.SearchHit
}

func renderResults(ctx cliapp.OperationContext, msg *routingv1.QueryResponse) resultView {
	limit := defaultVisibleHits
	var query string
	if ctx != nil {
		query = ctx.Positional("text")
		if ctx.BoolFlag("show-all-results") {
			limit = 0
		}
	}
	var view resultView
	groups := msg.GetGroups()
	ranked := msg.GetReranked() && len(msg.GetRanked()) > 0
	if len(msg.GetQueryParts()) > 0 || len(msg.GetCorrectionCandidates()) > 0 {
		view = renderTaskParts(msg, limit)
		view.heading = "Task evidence by request part"
		if len(msg.GetQueryParts()) == 0 {
			view.heading = "Possible entity corrections (not verified)"
		}
	} else {
		hits := allResponseHits(msg)
		exact := promoteExact(query, hits)
		if !exact && !ranked {
			view = renderGroupsAfter(groups, limit, nil)
			view.heading = "Results by provider"
			view.query = query
			return view
		}
		view.hits = hits
		if limit > 0 && len(hits) > limit {
			view.hits = hits[:limit]
		}
		if exact {
			view.heading = "Direct entity match"
			for i, hit := range view.hits {
				line := formatHit(i+1, hit)
				if detail := hitDegradationDetail(hit, groups); detail != "" {
					line += " — provider coverage degraded: " + detail
				}
				view.lines = append(view.lines, line)
			}
		} else {
			view.heading = fmt.Sprintf("Unified ranking (reranked across providers; ordered by %s)", orderedBy(msg))
			view.lines = renderRanked(view.hits, groups)
		}
		if omitted := len(hits) - len(view.hits); omitted > 0 {
			view.lines = append(view.lines, fmt.Sprintf("… %d additional unique returned hit(s) omitted; use --show-all-results to display them", omitted))
		}
		if !exact && (limit == 0 || ctx != nil && ctx.BoolFlag("explain")) {
			view.lines = append(view.lines, "", "Provenance by provider:")
			view.lines = append(view.lines, renderGroupSummaries(groups)...)
		}
		if exact && !ranked {
			for _, g := range groups {
				if g.GetProviderId() == subscriberProviderID {
					view.lines = append(view.lines, renderGroupSummaries([]*routingv1.ProviderResultGroup{g})...)
				}
			}
			view.query = query
			return view
		}
	}
	view.query = query
	for _, g := range groups {
		if g.GetProviderId() == subscriberProviderID {
			private := renderGroupsAfter([]*routingv1.ProviderResultGroup{g}, limit, view.hits)
			view.lines = append(view.lines, "")
			view.lines = append(view.lines, private.lines...)
			view.hits = append(view.hits, private.hits...)
			break
		}
	}
	return view
}

// taskContinuationHint identifies one explicit task-part coverage gap. It does
// not guess an owner or reuse evidence from another part; the full per-part
// report remains the source for the other gaps.
func taskContinuationHint(msg *routingv1.QueryResponse) string {
	if msg == nil {
		return ""
	}
	for _, part := range msg.GetQueryParts() {
		if part == nil {
			continue
		}
		label := strings.TrimSpace(part.GetLabel())
		if label == "" {
			label = strings.TrimSpace(part.GetPartId())
		}
		if label == "" {
			label = "unlabeled request part"
		}
		state := ""
		switch part.GetStatus() {
		case routingv1.QueryPartEvidence_STATUS_NOT_ROUTED:
			state = "not routed"
		case routingv1.QueryPartEvidence_STATUS_SEARCHED_EMPTY:
			state = "searched with no candidates returned"
		case routingv1.QueryPartEvidence_STATUS_PROVIDER_DEGRADED:
			state = "provider coverage is degraded"
		case routingv1.QueryPartEvidence_STATUS_CANDIDATES_RETURNED:
			resolved := false
			for _, reference := range part.GetEvidence() {
				if resolveHitReference(msg, reference) != nil {
					resolved = true
					break
				}
			}
			if !resolved {
				state = "candidate status has no verifiable supporting hit"
			} else if part.GetDegraded() || part.GetPartial() {
				state = "candidate evidence has incomplete coverage"
			}
		}
		if state == "" && (part.GetDegraded() || part.GetPartial()) {
			state = "coverage is incomplete"
		}
		if state == "" {
			continue
		}
		if reason := partReasonText(part.GetReason()); reason != "" {
			state += "; " + truncate(reason, 100)
		}
		return fmt.Sprintf("Continue with request part %q separately: %s. Evidence for other parts does not cover it.", truncate(label, 100), state)
	}
	return ""
}

var programName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*\.[a-z0-9]+(-[a-z0-9]+)*$`)

// A preparation read is a concrete next step, never an inferred authorization
// to execute a retrieved program. Validate identifiers before printing shell text.
func operationHintForHit(hit *routingv1.SearchHit) string {
	if hit == nil || hit.GetConfidence().GetWeak() || hit.GetProviderId() != "program-runtime.library" ||
		len(hit.GetId()) > 256 || !programName.MatchString(hit.GetId()) {
		return ""
	}
	hint := "Inspect the candidate program contract and required skill: `program-runtime library run program-runtime.prepare-operation --input name=" + hit.GetId() + "`"
	if usage, ok := libraryUsage(hit); ok {
		hint += fmt.Sprintf(" (recorded usage: %d)", usage)
	}
	return hint
}

func libraryUsage(hit *routingv1.SearchHit) (int64, bool) {
	if hit == nil || hit.GetMetadata() == nil {
		return 0, false
	}
	value, ok := hit.GetMetadata().GetFields()["usage"]
	if _, numeric := value.GetKind().(*structpb.Value_NumberValue); !ok || !numeric {
		return 0, false
	}
	if number := value.GetNumberValue(); number >= 0 && number == float64(int64(number)) {
		return int64(number), true
	}
	return 0, false
}

func orderedBy(msg *routingv1.QueryResponse) string {
	if value := strings.TrimSpace(msg.GetOrderedBy()); value != "" {
		return value
	}
	if msg.GetReranked() {
		return "rerank_score"
	}
	return "score"
}

// renderGroups flattens the by-provider grouping into operator-friendly lines:
// a provider header (with count or a degraded note) followed by each hit's
// title, snippet, score, and provenance path.
const defaultVisibleHits = 4

func renderGroups(groups []*routingv1.ProviderResultGroup) []string {
	return renderGroupsLimit(groups, 0)
}

func renderGroupsLimit(groups []*routingv1.ProviderResultGroup, maxHits int) []string {
	return renderGroupsAfter(groups, maxHits, nil).lines
}

func renderGroupsAfter(groups []*routingv1.ProviderResultGroup, maxHits int, prior []*routingv1.SearchHit) resultView {
	var visible []*routingv1.SearchHit
	if len(groups) == 0 {
		return resultView{lines: []string{"(no providers matched — pass --type, --all, or --group)"}}
	}
	out := make([]string, 0, len(groups)*3)
	seen := make(map[string]struct{}, len(prior))
	for _, hit := range prior {
		seen[hitDedupeKey(hit)] = struct{}{}
	}
	shown := len(seen)
	for _, g := range groups {
		if g == nil {
			continue
		}
		// A degraded provider may still answer (one leg down, the rest ranked):
		// say so, then show what it returned.
		if g.GetDegraded() || len(g.GetDegradations()) > 0 {
			out = append(out, fmt.Sprintf("▸ %s (%d) — degraded: %s", truncate(g.GetProviderId(), 64), g.GetCount(), providerGroupDegradation(g)))
			if len(g.GetHits()) == 0 {
				continue
			}
		} else {
			out = append(out, fmt.Sprintf("▸ %s (%d)", truncate(g.GetProviderId(), 64), g.GetCount()))
		}
		if len(g.GetHits()) == 0 {
			out = append(out, "    (no matches)")
			continue
		}
		hits := make([]*routingv1.SearchHit, 0, len(g.GetHits()))
		for _, hit := range g.GetHits() {
			key := hitDedupeKey(hit)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			if maxHits > 0 && shown+len(hits) >= maxHits {
				continue
			}
			hits = append(hits, hit)
		}
		if allWeak(hits) {
			out = append(out, "    (no confident match — all returned hits are weak)")
		}
		for i, hit := range hits {
			out = append(out, formatHit(i+1, hit))
			visible = append(visible, hit)
			shown++
		}
	}
	if total := len(seen); total > shown {
		out = append(out, fmt.Sprintf("… %d additional unique returned hit(s) omitted; use --show-all-results to display them", total-shown))
	}
	return resultView{lines: out, hits: visible}
}

func providerGroupDegradation(group *routingv1.ProviderResultGroup) string {
	if group == nil {
		return "details unavailable"
	}
	if note := strings.TrimSpace(group.GetNote()); note != "" {
		return truncate(note, 112)
	}
	for _, degradation := range group.GetDegradations() {
		if degradation == nil {
			continue
		}
		parts := make([]string, 0, 3)
		if leg := strings.TrimSpace(degradation.GetLeg()); leg != "" {
			parts = append(parts, truncate(leg, 32))
		}
		if reason := strings.TrimSpace(degradation.GetReason()); reason != "" {
			parts = append(parts, truncate(reason, 48))
		}
		if detail := strings.TrimSpace(degradation.GetDetail()); detail != "" {
			parts = append(parts, truncate(detail, 72))
		}
		if len(parts) > 0 {
			return strings.Join(parts, ": ")
		}
	}
	return "details unavailable"
}

// renderGroupSummaries renders the provider metadata kept beside Ranked. The
// ranked list owns the complete hit payload after successful reranking, so
// these lines must never re-render the same snippets.
func renderGroupSummaries(groups []*routingv1.ProviderResultGroup) []string {
	if len(groups) == 0 {
		return []string{"(no provider groups)"}
	}
	out := make([]string, 0, len(groups))
	for _, group := range groups {
		if group == nil {
			continue
		}
		line := fmt.Sprintf("▸ %s (%d)", truncate(group.GetProviderId(), 64), group.GetCount())
		if group.GetDegraded() || len(group.GetDegradations()) > 0 {
			line += " — degraded: " + providerGroupDegradation(group)
		}
		out = append(out, line)
	}
	if len(out) == 0 {
		return []string{"(no provider groups)"}
	}
	return out
}

// renderRanked renders the unified, cross-provider ranked list (Phase 6). Each
// line carries the rerank score plus the owning provider/leaf so a result is
// both comparably ranked and traceable to where it came from.
func renderRanked(hits []*routingv1.SearchHit, groupSets ...[]*routingv1.ProviderResultGroup) []string {
	if len(hits) == 0 {
		return []string{"(no results)"}
	}
	out := make([]string, 0, len(hits)+1)
	for i, hit := range hits {
		title := displayTitle(hit)
		line := fmt.Sprintf("%d. %s", i+1, truncate(title, 110))
		if snippet := truncate(hit.GetSnippet(), 56); snippet != "" {
			line += " — " + snippet
		}
		line += fmt.Sprintf(" [%s %s/%s]", confidenceBand(hit), truncate(hit.GetProviderId(), 48), truncate(provenance(hit), 92))
		if len(groupSets) > 0 {
			if detail := hitDegradationDetail(hit, groupSets[0]); detail != "" {
				line += " · provider coverage degraded: " + detail
			}
		}
		out = append(out, line)
	}
	return out
}

// formatHit renders one SearchHit with its provenance (provider + path/id) so
// every result is traceable to where it came from.
func formatHit(n int, hit *routingv1.SearchHit) string {
	title := displayTitle(hit)
	line := fmt.Sprintf("    %d. %s", n, truncate(title, 110))
	if snippet := truncate(hit.GetSnippet(), 56); snippet != "" {
		line += " — " + snippet
	}
	provider := strings.TrimSpace(hit.GetProviderId())
	if provider == "" {
		provider = strings.TrimSpace(hit.GetProviderGroup())
	}
	line += fmt.Sprintf(" [%s %s/%s]", confidenceBand(hit), truncate(provider, 48), truncate(provenance(hit), 92))
	if locs := locationSummary(hit.GetLocations()); locs != "" {
		line += " locations: " + truncate(locs, 112)
	}
	return line
}

func allWeak(hits []*routingv1.SearchHit) bool {
	if len(hits) == 0 {
		return false
	}
	for _, hit := range hits {
		if hit.GetConfidence() == nil || !hit.GetConfidence().GetWeak() {
			return false
		}
	}
	return true
}

func confidenceBand(hit *routingv1.SearchHit) string {
	c := hit.GetConfidence()
	if c == nil {
		return "confidence=unknown"
	}
	if c.GetWeak() {
		if regime := strings.TrimSpace(c.GetRegime()); regime != "" {
			return "confidence=weak/" + regime
		}
		return "confidence=weak"
	}
	if regime := strings.TrimSpace(c.GetRegime()); regime != "" {
		return "confidence=strong/" + regime
	}
	return "confidence=strong"
}

func provenance(hit *routingv1.SearchHit) string {
	if locs := hit.GetLocations(); len(locs) > 0 && strings.TrimSpace(locs[0]) != "" {
		return strings.TrimSpace(locs[0])
	}
	if path := strings.TrimSpace(hit.GetPath()); path != "" {
		return path
	}
	return hit.GetId()
}

func locationSummary(locations []string) string {
	clean := make([]string, 0, len(locations))
	for _, loc := range locations {
		loc = strings.TrimSpace(loc)
		if loc != "" {
			clean = append(clean, loc)
		}
	}
	if len(clean) == 0 {
		return ""
	}
	if len(clean) <= 2 {
		return strings.Join(clean, ", ")
	}
	return strings.Join(clean[:2], ", ") + fmt.Sprintf(" (+%d more)", len(clean)-2)
}

// splitTypes parses a comma-separated --type value into trimmed, non-empty
// tokens.
func splitTypes(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

const defaultQueryLimit int32 = 5

// parseLimit keeps the ordinary CLI view within the recommended fast-search
// budget. Callers can raise the per-provider cap explicitly when they need a
// deeper read.
func parseLimit(raw string) int32 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return defaultQueryLimit
	}
	// ParseInt with bitSize=32 guarantees the result is already within the
	// int32 range, so the conversion cannot overflow on user-controlled input
	// (the gosec-clean idiom — avoids the int32(atoi) overflow pattern).
	if n, err := strconv.ParseInt(raw, 10, 32); err == nil && n > 0 {
		return int32(n)
	}
	return defaultQueryLimit
}

func degradedSummary(groups []*routingv1.ProviderResultGroup, degraded bool) string {
	if !degraded {
		return ""
	}
	// Put the actionable degradation details in the first summary line. Search
	// results can be large and agents often only retain that line when deciding
	// whether an empty result is conclusive.
	const maxDetails = 3
	details := make([]string, 0, maxDetails)
	degradedCount := 0
	for _, group := range groups {
		if group == nil || !group.GetDegraded() {
			continue
		}
		degradedCount++
		if len(details) == maxDetails {
			continue
		}
		provider := truncate(group.GetProviderId(), 48)
		note := truncate(group.GetNote(), 96)
		if provider == "" {
			provider = "unknown provider"
		}
		if note == "" {
			details = append(details, provider)
		} else {
			details = append(details, provider+": "+note)
		}
	}
	if len(details) == 0 {
		return " (degraded; provider details unavailable)"
	}
	result := " (degraded: " + strings.Join(details, "; ")
	if degradedCount > len(details) {
		result += fmt.Sprintf("; +%d more", degradedCount-len(details))
	}
	return result + ")"
}

func rankingMode(reranked bool) string {
	if reranked {
		return "unified cross-provider rerank"
	}
	return "by-provider grouping (no rerank — reranker disabled or unavailable)"
}

// truncate collapses internal whitespace (provider snippets often carry
// embedded newlines) to a single clean line, then caps the length.
func truncate(s string, max int) string {
	s = strings.ToValidUTF8(s, "�")
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if max <= 0 || len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "…"
}
