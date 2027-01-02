package routing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"search-hub/internal/telemetry"

	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
)

// TelemetrySample is the per-query record the router emits for the metrics
// domain (Phase 7). QueryHash is the HASHED query text — the router never hands
// the raw text to telemetry (the plan's privacy note). ProviderResults maps
// each provider_id the query fanned out to → that leaf's hit count, latency, and
// normalized degradation category. This struct is owned by the consumer
// (routing) per seam-discovery;
// the metrics store is bridged to it at the wiring edge so internal/metrics
// never imports internal/routing.
type TelemetrySample struct {
	QueryHash       string
	RoutedTypes     []string
	ProviderResults map[string]ProviderTelemetry
	ResultCount     int
	Degraded        bool
	Reranked        bool
	LatencyMs       int64
	// RoutingMode and the fan-out counts explain why a query paid the latency it
	// did without storing its text. Eligible is the active fleet seen by the
	// router; selected is the final live fan-out (including a permitted
	// escalation); withheld_external is deliberately excluded automatic scope;
	// queued is the excess over the bounded fan-out worker budget.
	RoutingMode           string
	EligibleProviderCount int
	SelectedProviderCount int
	// SelectedLeafCount is the number of initial candidate leaves before
	// uncertainty widening; WidenedLeafCount is the number added by sibling
	// widening or the bounded fallback. FanoutWidthBoundReached records whether
	// the configured automatic width prevented further widening.
	SelectedLeafCount       int
	WidenedLeafCount        int
	FanoutWidthBoundReached bool
	WithheldExternalCount   int
	QueuedProviderCount     int
	ClassifierLatencyMs     int64
	ResolverLatencyMs       int64
	// Counts belong to this query. A shared port-cache miss can still be
	// answered by a local peer record without starting the CLI.
	ResolverCacheHits   int64
	ResolverCacheMisses int64
	FanoutLatencyMs     int64
	RerankLatencyMs     int64
	// RerankCandidateCount counts hits submitted to the result reranker once per query, including failed calls.
	RerankCandidateCount  int
	RerankerLeg           string
	ResponseDegradeReason string
	// AutoRoutedExternal is true when the automatic path folded a SCOPE_EXTERNAL
	// provider into the fan-out because the query was judged web-shaped
	// (OT-P2-002). Lets the metrics surface measure the auto-routed-external rate.
	AutoRoutedExternal bool
	// Escalated is true when the project corpus was empty/weak and the router
	// escalated to a withheld external provider (OT-P2-002 fallback). Lets the
	// metrics surface measure the escalation rate.
	Escalated bool
}

// Classify the caller before aggregating. Recovery carries the background
// marker too, and routing evaluation otherwise resembles interactive traffic.
func telemetryMode(ctx context.Context, req *routingv1.QueryRequest, fallback bool) string {
	switch {
	case isRecoveryProbe(ctx):
		return telemetry.Recovery
	case isBackgroundEvaluation(ctx):
		return telemetry.BackgroundEvaluation
	case isRoutingEvaluation(ctx):
		return telemetry.RoutingEvaluation
	case req.GetAll():
		return telemetry.ExplicitAll
	case len(nonEmpty(req.GetTypes())) > 0 || strings.TrimSpace(req.GetGroup()) != "" || strings.TrimSpace(req.GetScope()) != "":
		return telemetry.ExplicitScoped
	case fallback:
		return telemetry.AutomaticFallback
	default:
		return telemetry.Automatic
	}
}

// ResponseDegradeReason uses the closed router vocabulary. Raw provider
// notes, request text and successful selection labels never enter it.
func ResponseDegradeReason(selectionFallback, rerankerFailed bool, rerankerReason string, groups []*routingv1.ProviderResultGroup, resultCount int) string {
	reasons := make([]string, 0, 4)
	if selectionFallback {
		reasons = append(reasons, "router_selection_fallback")
	}
	if rerankerFailed {
		if rerankerReason == "" {
			rerankerReason = "reranker_down"
		}
		reasons = append(reasons, rerankerReason)
	} else if rerankerReason != "" {
		reasons = append(reasons, rerankerReason)
	}
	for _, g := range groups {
		if g.GetDegraded() {
			reasons = append(reasons, "provider_leg")
			break
		}
	}
	if resultCount == 0 {
		reasons = append(reasons, "zero_result")
	}
	return strings.Join(reasons, ",")
}

// ProviderTelemetry is one provider leg's telemetry projection. DegradeReason
// is a closed category derived from the provider's typed degradation reason or,
// failing that, ProviderResultGroup.Note; raw notes are not persisted because
// they are freeform provider output.
type ProviderTelemetry struct {
	HitCount      int
	LatencyMs     int64
	Degraded      bool
	DegradeReason string
}

// TelemetryRecorder reports write failures to diagnostics only. A dropped
// observation never changes retrieval or the caller's query result.
type TelemetryRecorder interface {
	Record(ctx context.Context, s TelemetrySample) error
}

// hashQuery returns the SHA-256 hex of the trimmed query text. Telemetry stores
// only this hash so the table carries no recoverable user input while still
// letting repeated identical queries be correlated.
func hashQuery(query string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(query)))
	return hex.EncodeToString(sum[:])
}

// buildSample derives the telemetry row from a completed query: the unique set
// of types actually fanned out to, the per-provider leg telemetry, and the
// response-level flags. It does not include the routing latency — the caller
// stamps that from the response so recording time is never counted.
func buildSample(query string, targets []*registryv1.ProviderDescriptor, resp *routingv1.QueryResponse) TelemetrySample {
	providerResults := make(map[string]ProviderTelemetry, len(resp.GetGroups()))
	total := 0
	for _, g := range resp.GetGroups() {
		n := len(g.GetHits())
		degraded := g.GetDegraded()
		reason := ""
		if degraded {
			reason = classifyGroupDegradeReason(g)
		}
		providerResults[g.GetProviderId()] = ProviderTelemetry{
			HitCount:      n,
			LatencyMs:     g.GetLatencyMs(),
			Degraded:      degraded,
			DegradeReason: reason,
		}
		total += n
	}

	return TelemetrySample{
		QueryHash:       hashQuery(query),
		RoutedTypes:     uniqueTypes(targets),
		ProviderResults: providerResults,
		ResultCount:     total,
		Degraded:        resp.GetDegraded(),
		Reranked:        resp.GetReranked(),
		RerankerLeg:     resp.GetRerankerLeg(),
		LatencyMs:       resp.GetLatencyMs(),
	}
}

// classifyGroupDegradeReason prefers the reason the provider itself typed over
// keywords in its free-form note. A provider that answers with a degraded leg
// (its semantic index is unavailable, its deadline passed) is a different
// failure from one that is unreachable or returned an HTTP error, and folding
// the typed answer into "other" hid which one a reading was measuring.
func classifyGroupDegradeReason(g *routingv1.ProviderResultGroup) string {
	if interruptedGroup(g) {
		reason := g.GetDegradations()[0].GetReason()
		if reason != "provider_call_deadline_exhausted" {
			return reason
		}
	}
	for _, degradation := range g.GetDegradations() {
		if reason := classifyTypedDegradeReason(degradation.GetReason()); reason != "" {
			return reason
		}
	}
	return classifyDegradeReason(g.GetNote())
}

// classifyTypedDegradeReason maps a provider-declared degradation reason onto
// the closed telemetry categories. Unrecognised reasons return "" so the note
// classifier still gets a say.
func classifyTypedDegradeReason(reason string) string {
	reason = strings.ToLower(strings.TrimSpace(reason))
	switch {
	case reason == "":
		return ""
	case strings.Contains(reason, "deadline"), strings.Contains(reason, "timeout"):
		return "timeout"
	case strings.Contains(reason, "unavailable"), strings.Contains(reason, "mismatch"):
		return "provider_leg_unavailable"
	default:
		return ""
	}
}

func classifyDegradeReason(note string) string {
	note = strings.ToLower(strings.TrimSpace(note))
	switch {
	case note == "":
		return "other"
	case strings.Contains(note, "timeout"), strings.Contains(note, "deadline exceeded"):
		return "timeout"
	case strings.Contains(note, "unreachable"), strings.Contains(note, "connection refused"),
		strings.Contains(note, "no such host"), strings.Contains(note, "not running"):
		return "unreachable"
	case strings.Contains(note, "http "):
		return "http_error"
	case strings.Contains(note, "reranker_budget_exhausted"):
		return "reranker_budget_exhausted"
	case strings.Contains(note, "reranker_circuit_open"):
		return "reranker_circuit_open"
	case strings.Contains(note, "reranker_down"), strings.Contains(note, "reranker"):
		return "reranker_down"
	default:
		return "other"
	}
}

// uniqueTypes returns the distinct leaf types among the fanned-out targets, in
// first-seen (provider_id) order, so telemetry records what the query routed to
// regardless of explicit vs classifier selection.
func uniqueTypes(targets []*registryv1.ProviderDescriptor) []string {
	seen := make(map[string]struct{}, len(targets))
	out := make([]string, 0, len(targets))
	for _, t := range targets {
		typ := t.GetType()
		if typ == "" {
			continue
		}
		if _, ok := seen[typ]; ok {
			continue
		}
		seen[typ] = struct{}{}
		out = append(out, typ)
	}
	return out
}

// QueryTiming partitions one local routing call into non-overlapping wall
// intervals. Record includes sample construction and the synchronous sink.
// Attempted is false for privacy-excluded queries and disabled sinks.
type QueryTiming struct {
	Setup, Plan, Retrieve, Assemble, Record time.Duration
	Attempted, Dropped                      bool
}

type timingKey struct{}

// WithQueryTiming attaches a single-use destination to one local Query.
// Only the coordinator writes it, synchronously before returning to the caller.
func WithQueryTiming(ctx context.Context, dst *QueryTiming) context.Context {
	return context.WithValue(ctx, timingKey{}, dst)
}

func (r *Router) recordSample(ctx context.Context, sample TelemetrySample, timing QueryTiming, recordStart time.Time) {
	err := r.deps.Recorder.Record(ctx, sample)
	if dst, ok := ctx.Value(timingKey{}).(*QueryTiming); ok && dst != nil {
		timing.Record = r.deps.Now().Sub(recordStart)
		timing.Attempted = true
		timing.Dropped = err != nil
		*dst = timing
	}
}
