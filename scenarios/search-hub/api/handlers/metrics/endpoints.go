package metrics

import (
	coremodule "github.com/vrooli/api-core/module"
	"search-hub/internal/module"

	measuresconnect "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/measures/measures_v1connect"
	metricsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/metrics/metrics_v1connect"
)

// Endpoints is the machine-readable description of the metrics module's public
// surface. The Connect-RPC method path references the generated *Procedure
// constant, so adding or renaming an RPC in metrics.proto breaks this file at
// compile time. The global parity test (TestProtoConnectParity in
// api/internal/modules/registry_test.go) walks the proto FileDescriptor and
// asserts every rpc has exactly one entry here.
var Endpoints = []module.EndpointDescriptor{
	{
		ID:          "metrics_insights",
		Path:        metricsconnect.MetricsServiceInsightsProcedure,
		Method:      "POST",
		Summary:     "Federation telemetry insights",
		Description: "Aggregates per-query telemetry over an optional recent duration window (for example 15m or 2h; bare integers remain day counts) into federation-health signals. The response includes auditable bounds, sample sufficiency, windowed and recent-N latency percentiles, resolver-cache hit rate, report-only registry hygiene, and per-provider utilization. Only recorded queries contribute. Routing mode and fan-out buckets separate automatic, scoped, exhaustive, evaluation, recovery and unknown traffic.",
		Category:    "metrics",
		Request: &module.Schema{
			Type: "object",
			Properties: map[string]string{
				"window_days": "int32 — legacy day window (0 = all-time)",
				"window":      "string — duration such as 15m or 2h; bare integer means days",
			},
		},
		Response: &module.Schema{
			Type: "object",
			Properties: map[string]string{
				"routing_buckets":         "RoutingBucket[] — counts, zero results, degradation and latency by routing mode and selected provider count",
				"total_queries":           "int64 — queries recorded in the window",
				"zero_result_queries":     "int64 — queries that returned no results",
				"zero_result_rate":        "double — zero_result_queries / total_queries",
				"degraded_queries":        "int64 — queries where a provider degraded",
				"reranked_queries":        "int64 — queries that produced a unified rerank",
				"latency_p50_ms":          "int64 — median latency",
				"latency_p95_ms":          "int64 — p95 latency",
				"resolver_cache_hits":     "int64 — query-scoped shared Go port-cache hits, including cached stopped-target results",
				"resolver_cache_misses":   "int64 — query-scoped shared Go port-cache misses that evaluate local discovery authorities",
				"resolver_cache_hit_rate": "double — hits / (hits + misses)",
				"retirement_candidates":   "array<ProviderRetirementCandidate> — report-only zero-yield candidates",
				"group_advisories":        "array<ProviderGroupAdvisory> — report-only concentration warnings",
				"providers":               "array<ProviderUtilization> — per-provider routed/hit totals + under_utilized flag",
				"window_from":             "string — inclusive RFC3339Nano lower bound",
				"window_to":               "string — exclusive RFC3339Nano upper bound",
				"sample_count":            "int64 — telemetry rows in the window",
				"minimum_sample_count":    "int64 — evidence threshold for stable percentiles",
				"sample_sufficient":       "bool — whether the window meets the evidence threshold",
				"recent_sample_count":     "int64 — rows in the rolling recent-N view",
				"recent_latency_p50_ms":   "int64 — recent-N median when stable",
				"recent_latency_p95_ms":   "int64 — recent-N p95 when stable",
			},
		},
		Errors: []module.ErrorDesc{
			{Status: 500, Code: "internal", Description: "Telemetry or registry read failure"},
		},
		Examples: []module.Example{
			{Name: "All-time insights", Curl: "curl http://localhost:${API_PORT}/vrooli.search_hub.v1.metrics.MetricsService/Insights -H 'Content-Type: application/json' -d '{}'"},
			{Name: "Last 7 days", Curl: "curl http://localhost:${API_PORT}/vrooli.search_hub.v1.metrics.MetricsService/Insights -H 'Content-Type: application/json' -d '{\"window_days\":7}'"},
		},
	},
	{
		ID:          "metrics_embedding_telemetry",
		Path:        metricsconnect.MetricsServiceEmbeddingTelemetryProcedure,
		Method:      "POST",
		Summary:     "Read bounded embedding telemetry",
		Description: "Returns metadata-only query/document embedding observations in [from,to), plus grouped nearest-rank p50/p95 summaries, retained-window bounds and process-local observer loss counters. This rolling window is not a complete evidence archive.",
		Category:    "metrics",
		Request: &module.Schema{Type: "object", Properties: map[string]string{
			"from": "string — inclusive RFC3339Nano bound", "to": "string — exclusive RFC3339Nano bound", "limit": "int32 — optional row cap; default 1000, maximum 10000",
		}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{
			"observations": "array<EmbeddingTelemetryObservation> — redacted role/model/duration/count/failure rows",
			"truncated":    "bool — more than limit rows matched", "retained_from": "string — oldest currently retained timestamp, empty if none",
			"retained_to":             "string — newest currently retained timestamp, empty if none",
			"observer_dropped_total":  "uint64 — process-local dropped observer events since API start",
			"observer_write_failures": "uint64 — process-local failed writes since API start",
			"profiles":                "array<EmbeddingTelemetryProfile> — nearest-rank p50/p95 and sample/failure counts grouped by kind, role and model; complete=false when response is truncated",
		}},
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_argument", Description: "Invalid timestamp bounds"},
			{Status: 412, Code: "failed_precondition", Description: "Embedding telemetry is unavailable"},
			{Status: 500, Code: "internal", Description: "Telemetry read failure"},
		},
	},
	{
		ID:            "metrics_measures_declarations",
		Path:          "/measures/declarations",
		Method:        "GET",
		Summary:       "List declared search-hub metrics measures",
		Description:   "Measures-go registry declarations harvested by measures-health and the central measures index.",
		Category:      "measures",
		RESTException: module.WithTextErrors(coremodule.OpsRESTException("measures-go serves a framework-neutral harvest endpoint consumed without a generated client.")),
	},
	{
		ID:          "metrics_measure_federated_latency",
		Path:        measuresconnect.MeasuresServiceFederatedLatencyProcedure,
		Method:      "POST",
		Summary:     "Federated latency measure",
		Description: "Returns p95 and p50 federated query latency over a canonical time window, backed by query_telemetry.",
		Category:    "measures",
		Request: &module.Schema{
			Type:       "object",
			Properties: map[string]string{"window": "vrooli.measures.v1.TimeWindow (optional; defaults to this_week)"},
		},
		Response: &module.Schema{
			Type: "object",
			Properties: map[string]string{
				"p95_ms": "int64 — p95 federated query latency",
				"p50_ms": "int64 — p50 federated query latency",
			},
		},
	},
	{
		ID:          "metrics_measure_degraded_query_rate",
		Path:        measuresconnect.MeasuresServiceDegradedQueryRateProcedure,
		Method:      "POST",
		Summary:     "Degraded query rate measure",
		Description: "Returns degraded_queries / total_queries over a canonical time window.",
		Category:    "measures",
		Request: &module.Schema{
			Type:       "object",
			Properties: map[string]string{"window": "vrooli.measures.v1.TimeWindow (optional; defaults to this_week)"},
		},
		Response: &module.Schema{
			Type: "object",
			Properties: map[string]string{
				"rate":             "double — degraded query rate",
				"degraded_queries": "int64 — degraded query count",
				"total_queries":    "int64 — total query count",
			},
		},
	},
	{
		ID:          "metrics_measure_provider_degradation_rate",
		Path:        measuresconnect.MeasuresServiceProviderDegradationRateProcedure,
		Method:      "POST",
		Summary:     "Provider degradation rate measure",
		Description: "Returns degraded provider legs / routed provider legs over a canonical time window, optionally scoped to provider_id.",
		Category:    "measures",
		Request: &module.Schema{
			Type: "object",
			Properties: map[string]string{
				"window":      "vrooli.measures.v1.TimeWindow (optional; defaults to this_week)",
				"provider_id": "string — optional provider id scope",
			},
		},
		Response: &module.Schema{
			Type: "object",
			Properties: map[string]string{
				"rate":           "double — provider degradation rate",
				"degraded_count": "int64 — degraded provider-leg count",
				"times_routed":   "int64 — routed provider-leg count",
			},
		},
	},
	{
		ID:            "metrics_measures_execute",
		Path:          "/measures/execute",
		Method:        "POST",
		Summary:       "Execute a declared search-hub metrics measure",
		Description:   "Measures-go registry execution endpoint used by measures-health behavioral probes and search-hub federation.",
		Category:      "measures",
		RESTException: module.WithTextErrors(coremodule.OpsJSONRESTException("measures-go serves a uniform JSON execution endpoint shared across scenarios.")),
	},
}
