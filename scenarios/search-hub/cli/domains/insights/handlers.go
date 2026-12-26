package insights

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"

	metricsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/metrics"
	metricsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/metrics/metrics_v1connect"

	"github.com/vrooli/cli-core/cliapp"
)

type handlers struct {
	core   *cliapp.ScenarioApp
	client metricsconnect.MetricsServiceClient
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	return &handlers{
		core:   core,
		client: metricsconnect.NewMetricsServiceClient(httpClient, baseURL),
	}
}

// insights aggregates per-query telemetry into federation-health signals over an
// optional recent --window. It surfaces the make-or-break questions the plan's
// metrics phase exists to answer: is federation actually used, where is it
// under-used (registered-but-never-routed leaves), and how often do queries come
// back empty.
func (h *handlers) insightsCall(ctx cliapp.OperationContext) (*metricsv1.InsightsResponse, error) {
	raw := strings.TrimSpace(ctx.Flag("window"))
	window, err := parseWindow(raw)
	if err != nil {
		return nil, err
	}

	resp, err := h.client.Insights(context.Background(), connect.NewRequest(&metricsv1.InsightsRequest{
		WindowDays: window,
		Window:     raw,
	}))
	if err != nil {
		return nil, cliapp.WrapAPIError("insights", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("server returned no insights response")
	}
	return resp.Msg, nil
}

func (h *handlers) insightsReport(ctx cliapp.OperationContext, msg *metricsv1.InsightsResponse) cliapp.ListReport {
	raw := strings.TrimSpace(ctx.Flag("window"))
	scope := windowDescription(raw)

	summary := []string{
		fmt.Sprintf("%d recorded queries (%s), %d with no results (%.1f%%), %d degraded and %d reranked.", msg.GetTotalQueries(), scope, msg.GetZeroResultQueries(), msg.GetZeroResultRate()*100, msg.GetDegradedQueries(), msg.GetRerankedQueries()),
		fmt.Sprintf("Window from %s to %s.", msg.GetWindowFrom(), msg.GetWindowTo()),
		fmt.Sprintf("Address resolution cache hit rate %.1f%% (%d hits, %d misses).", msg.GetResolverCacheHitRate()*100, msg.GetResolverCacheHits(), msg.GetResolverCacheMisses()),
		fmt.Sprintf("Shared service failures affected %d provider calls (%s).", msg.GetSubstrateDegradedLegs(), substrateReasons(msg.GetSubstrateDegradationReasons())),
	}
	if msg.GetSampleSufficient() {
		summary = append(summary, fmt.Sprintf("Window latency p50 %d ms, p95 %d ms.", msg.GetLatencyP50Ms(), msg.GetLatencyP95Ms()))
	} else {
		summary = append(summary, fmt.Sprintf("Latency unavailable with %d samples. At least %d are required.", msg.GetSampleCount(), msg.GetMinimumSampleCount()))
	}
	if msg.GetMinimumSampleCount() > 0 && msg.GetRecentSampleCount() >= msg.GetMinimumSampleCount() {
		summary = append(summary, fmt.Sprintf("Last %d queries had p50 %d ms and p95 %d ms.", msg.GetRecentSampleCount(), msg.GetRecentLatencyP50Ms(), msg.GetRecentLatencyP95Ms()))
	}
	summary = append(summary, renderRoutingBuckets(msg.GetRoutingBuckets())...)
	if len(msg.GetRetirementCandidates()) > 0 {
		summary = append(summary, fmt.Sprintf("Retirement candidates: %d (report-only).", len(msg.GetRetirementCandidates())))
	}
	if len(msg.GetGroupAdvisories()) > 0 {
		summary = append(summary, fmt.Sprintf("Concentrated provider groups: %d (report-only).", len(msg.GetGroupAdvisories())))
	}

	return cliapp.ListReport{
		Summary:        summary,
		ResultsHeading: "Per-provider utilization",
		Results:        renderUtilization(msg.GetProviders(), msg.GetMinimumSampleCount()),
		RetrievalHints: []string{
			"`--window <duration>` — use 15m, 2h, or a bare day count; bounds and sample sufficiency are reported",
			"`--json` includes classifier, resolver, fan-out and rerank p95s for each sufficiently sampled bucket",
			"`federation` — live provider reachability + model availability",
			"under-utilized leaves are registered but never routed-to — check their description",
		},
	}
}

func renderRoutingBuckets(buckets []*metricsv1.RoutingBucket) []string {
	var lines []string
	for _, b := range buckets {
		noun := "queries"
		if b.GetQueries() == 1 {
			noun = "query"
		}
		line := fmt.Sprintf("%s · fan-out %s · %d %s, %d empty, %d degraded", b.GetRoutingMode(), b.GetFanoutBucket(), b.GetQueries(), noun, b.GetZeroResultQueries(), b.GetDegradedQueries())
		if b.GetSampleSufficient() {
			line += fmt.Sprintf(" · p50 %d ms, p95 %d ms", b.GetLatencyP50Ms(), b.GetLatencyP95Ms())
		}
		lines = append(lines, line)
	}
	return lines
}

// renderUtilization lists each provider's routed/hit totals, flagging the
// under-utilized (registered-but-never-routed) leaves the metrics phase exists
// to surface.
func renderUtilization(providers []*metricsv1.ProviderUtilization, minimum int64) []string {
	if len(providers) == 0 {
		return []string{"(no active providers registered)"}
	}
	out := make([]string, 0, len(providers))
	for _, p := range providers {
		line := fmt.Sprintf("• %s — %d calls, %d hits, %.1f%% degraded", p.GetProviderId(), p.GetTimesRouted(), p.GetTotalHits(), p.GetDegradationRate()*100)
		if p.GetTimesRouted() >= minimum && minimum > 0 {
			line += fmt.Sprintf(", p95 %d ms", p.GetLatencyP95Ms())
		}
		if reasons := p.GetDegradationReasons(); len(reasons) > 0 {
			line += fmt.Sprintf(" (%s)", reasons[0].GetReason())
		}
		if p.GetUnderUtilized() {
			line += "  ⚠ under-utilized (never routed-to)"
		}
		out = append(out, line)
	}
	return out
}

func substrateReasons(reasons []*metricsv1.ProviderDegradationReason) string {
	if len(reasons) == 0 {
		return "none"
	}
	parts := make([]string, 0, len(reasons))
	for _, reason := range reasons {
		parts = append(parts, fmt.Sprintf("%s=%d", reason.GetReason(), reason.GetCount()))
	}
	return strings.Join(parts, ", ")
}

func parseWindow(raw string) (int32, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	if n, err := strconv.ParseInt(raw, 10, 32); err == nil && n >= 0 {
		return int32(n), nil
	}
	if d, err := time.ParseDuration(raw); err == nil && d >= time.Minute {
		return 0, nil
	}
	return 0, fmt.Errorf("invalid --window %q: use a non-negative day count or a duration such as 15m or 2h", raw)
}

func windowDescription(raw string) string {
	if raw == "" || raw == "0" {
		return "all-time"
	}
	if n, err := strconv.ParseInt(raw, 10, 32); err == nil {
		return fmt.Sprintf("last %d day(s)", n)
	}
	return "last " + raw
}

func (h *handlers) embeddingsCall(ctx cliapp.OperationContext) (*metricsv1.EmbeddingTelemetryResponse, error) {
	req := &metricsv1.EmbeddingTelemetryRequest{From: strings.TrimSpace(ctx.Flag("from")), To: strings.TrimSpace(ctx.Flag("to"))}
	if raw := strings.TrimSpace(ctx.Flag("limit")); raw != "" {
		limit, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || limit < 1 || limit > 10000 {
			return nil, fmt.Errorf("limit must be between 1 and 10000")
		}
		req.Limit = int32(limit)
	}
	resp, err := h.client.EmbeddingTelemetry(context.Background(), connect.NewRequest(req))
	if err != nil {
		return nil, cliapp.WrapAPIError("insights embeddings", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("server returned no embedding telemetry")
	}
	return resp.Msg, nil
}

func (h *handlers) embeddingsReport(_ cliapp.OperationContext, msg *metricsv1.EmbeddingTelemetryResponse) cliapp.ListReport {
	report := cliapp.ListReport{ResultsHeading: "Embedding profiles", Summary: []string{
		fmt.Sprintf("%d observations returned.", len(msg.GetObservations())),
		fmt.Sprintf("Since API startup, %d observations dropped and %d writes failed.", msg.GetObserverDroppedTotal(), msg.GetObserverWriteFailures()),
	}}
	if msg.GetTruncated() {
		report.Summary = append(report.Summary, "Window truncated. Narrow the interval or increase --limit before comparing profiles.")
	}
	for _, p := range msg.GetProfiles() {
		line := fmt.Sprintf("%s / %s / %s — %d samples, %d failed, p50 %d µs, p95 %d µs", p.GetKind(), p.GetRole(), p.GetModel(), p.GetSampleCount(), p.GetFailedCount(), p.GetDurationP50Us(), p.GetDurationP95Us())
		if !p.GetComplete() || msg.GetTruncated() {
			line += " (partial)"
		}
		report.Results = append(report.Results, line)
	}
	return report
}
