package routing

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"connectrpc.com/connect"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/routing"
	routingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/routing/routing_v1connect"
	"google.golang.org/protobuf/proto"

	"ai-gateway/cli/domains/internal/gatewayreq"

	"github.com/vrooli/cli-core/cliapp"
	"google.golang.org/protobuf/encoding/protojson"
)

type handlers struct {
	client     routingconnect.RoutingServiceClient
	sourceHTTP connect.HTTPClient
}

func renderPreview(ctx cliapp.RunContext, message proto.Message) error {
	response, ok := message.(*routingv1.PreviewRouteResponse)
	if !ok {
		return fmt.Errorf("route preview renderer received %T", message)
	}
	results := routeCandidateLines(response.GetCandidates())
	results = append(results, reasonLines(response.GetPolicyReasons())...)
	return cliapp.RenderProtoList(ctx, response, cliapp.ListReport{Summary: []string{fmt.Sprintf("Route preview valid=%t selected=%s fallback=%t.", response.GetValid(), response.GetSelectedProvider(), response.GetFallbackAllowed())}, ResultsHeading: "Route candidates", Results: results, RetrievalHints: []string{"`routing execute --role <role> --input <text>` — execute and record route evidence"}})
}

func renderExecute(ctx cliapp.RunContext, message proto.Message) error {
	response, ok := message.(*routingv1.ExecuteRouteResponse)
	if !ok {
		return fmt.Errorf("route execution renderer received %T", message)
	}
	results := []string{formatEvidence(response.GetEvidence())}
	if output := response.GetOutputText(); output != "" {
		results = append(results, "output: "+output)
	}
	results = append(results, reasonLines(response.GetPolicyReasons())...)
	return cliapp.RenderProtoMutation(ctx, response, cliapp.MutationReport{Result: []string{fmt.Sprintf("Route execution valid=%t.", response.GetValid())}, Changes: results, NextCommand: []string{"`routing evidence list` — inspect recent route evidence"}})
}

func renderMediaSubmit(ctx cliapp.RunContext, message proto.Message) error {
	response, ok := message.(*routingv1.SubmitMediaResponse)
	if !ok {
		return fmt.Errorf("media submit renderer received %T", message)
	}
	execution := response.GetExecution()
	return renderMediaMutation(ctx, "Submitted", execution)
}

func (h *handlers) mediaSubmit(ctx cliapp.RunContext) error {
	request, err := gatewayreq.FromContext(ctx)
	if err != nil {
		return err
	}
	count, err := parseLimit(ctx.Flag("output-count"))
	if err != nil || count < 1 {
		return fmt.Errorf("--output-count must be a positive integer")
	}
	resp, err := h.client.SubmitMedia(context.Background(), connect.NewRequest(&routingv1.SubmitMediaRequest{Request: request, Prompt: ctx.Flag("prompt"), OutputCount: count, IdempotencyKey: ctx.Flag("idempotency-key"), OutputReference: ctx.Flag("output-reference")}))
	if err != nil {
		return cliapp.WrapAPIError("submit media", err, nil)
	}
	return renderMediaMutation(ctx, "Submitted", resp.Msg.GetExecution())
}

func (h *handlers) mediaShow(ctx cliapp.RunContext) error {
	resp, err := h.client.GetMediaExecution(context.Background(), connect.NewRequest(&routingv1.GetMediaExecutionRequest{ExecutionId: ctx.Positional("execution-id")}))
	if err != nil {
		return cliapp.WrapAPIError("show media execution", err, nil)
	}
	return renderMediaList(ctx, resp.Msg.GetExecution())
}

func (h *handlers) mediaWait(ctx cliapp.RunContext) error {
	resp, err := h.client.WaitMediaExecution(context.Background(), connect.NewRequest(&routingv1.WaitMediaExecutionRequest{ExecutionId: ctx.Positional("execution-id")}))
	if err != nil {
		return cliapp.WrapAPIError("wait for media execution", err, nil)
	}
	return renderMediaList(ctx, resp.Msg.GetExecution())
}

func (h *handlers) mediaCancel(ctx cliapp.RunContext) error {
	resp, err := h.client.CancelMediaExecution(context.Background(), connect.NewRequest(&routingv1.CancelMediaExecutionRequest{ExecutionId: ctx.Positional("execution-id")}))
	if err != nil {
		return cliapp.WrapAPIError("cancel media execution", err, nil)
	}
	return renderMediaMutation(ctx, "Cancelled", resp.Msg.GetExecution())
}

func (h *handlers) mediaRetry(ctx cliapp.RunContext) error {
	resp, err := h.client.RetryMediaExecution(context.Background(), connect.NewRequest(&routingv1.RetryMediaExecutionRequest{ExecutionId: ctx.Positional("execution-id"), IdempotencyKey: ctx.Flag("idempotency-key")}))
	if err != nil {
		return cliapp.WrapAPIError("retry media execution", err, nil)
	}
	return renderMediaMutation(ctx, "Retried", resp.Msg.GetExecution())
}

func renderMediaMutation(ctx cliapp.RunContext, action string, execution *routingv1.MediaExecution) error {
	if execution.GetErrorCode() == "outcome_unknown" {
		if action == "Cancelled" {
			action = "Unchanged"
		} else if action == "Submitted" {
			action = "Retained"
		}
	}
	return cliapp.RenderProtoMutation(ctx, &routingv1.SubmitMediaResponse{Execution: execution}, cliapp.MutationReport{Result: []string{fmt.Sprintf("%s media execution %s.", action, execution.GetExecutionId())}, Changes: mediaLines(execution)})
}

func renderMediaList(ctx cliapp.RunContext, execution *routingv1.MediaExecution) error {
	return cliapp.RenderProtoList(ctx, &routingv1.GetMediaExecutionResponse{Execution: execution}, cliapp.ListReport{Summary: []string{fmt.Sprintf("Media execution %s.", execution.GetExecutionId())}, ResultsHeading: "Media receipt", Results: mediaLines(execution)})
}

func mediaLines(execution *routingv1.MediaExecution) []string {
	if execution == nil {
		return []string{"(no execution returned)"}
	}
	cost := "unknown"
	if execution.ActualCostUsd != nil {
		cost = fmt.Sprintf("%.4f", execution.GetActualCostUsd())
	}
	lines := []string{fmt.Sprintf("status=%s model=%s actual_cost_usd=%s", execution.GetStatus(), execution.GetResolvedModel(), cost)}
	for _, output := range execution.GetOutputs() {
		lines = append(lines, fmt.Sprintf("output=%s media_type=%s bytes=%d", output.GetReference(), output.GetMediaType(), output.GetBytes()))
	}
	if execution.GetErrorCode() != "" {
		lines = append(lines, "error="+execution.GetErrorCode()+": "+strings.TrimSpace(execution.GetErrorMessage()))
	}
	return lines
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	// ExecuteRoute is bounded by GatewayRequest.timeout_ms.  Keep the CLI
	// transport from imposing a shorter, invisible deadline than that explicit
	// execution contract (notably for local-model cold starts).
	httpClient, baseURL := cliapp.NewConnectHTTPClientWithTimeout(core, 0)
	return &handlers{client: routingconnect.NewRoutingServiceClient(httpClient, baseURL), sourceHTTP: httpClient}
}

func (h *handlers) preview(ctx cliapp.RunContext) error {
	req, err := gatewayreq.FromContext(ctx)
	if err != nil {
		return err
	}
	resp, err := h.client.PreviewRoute(context.Background(), connect.NewRequest(&routingv1.PreviewRouteRequest{Request: req}))
	if err != nil {
		return cliapp.WrapAPIError("preview route", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no route preview")
	}
	results := routeCandidateLines(resp.Msg.GetCandidates())
	results = append(results, reasonLines(resp.Msg.GetPolicyReasons())...)
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Route preview valid=%t selected=%s fallback=%t.", resp.Msg.GetValid(), resp.Msg.GetSelectedProvider(), resp.Msg.GetFallbackAllowed())},
		ResultsHeading: "Route candidates",
		Results:        results,
		RetrievalHints: []string{"`routing execute --role <role> --input <text>` — execute and record route evidence"},
	})
}

func (h *handlers) execute(ctx cliapp.RunContext) error {
	req, err := gatewayreq.FromContext(ctx)
	if err != nil {
		return err
	}
	resp, err := h.client.ExecuteRoute(context.Background(), connect.NewRequest(&routingv1.ExecuteRouteRequest{
		Request:   req,
		InputText: ctx.Flag("input-text"),
	}))
	if err != nil {
		return cliapp.WrapAPIError("execute route", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no execution response")
	}
	results := []string{formatEvidence(resp.Msg.GetEvidence())}
	if out := resp.Msg.GetOutputText(); out != "" {
		results = append(results, "output: "+out)
	}
	results = append(results, reasonLines(resp.Msg.GetPolicyReasons())...)
	return cliapp.RenderProtoMutation(ctx, resp.Msg, cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("Route execution valid=%t.", resp.Msg.GetValid())},
		Changes: results,
		NextCommand: []string{
			"`routing evidence list` — inspect recent route evidence",
		},
	})
}

func (h *handlers) evidenceList(ctx cliapp.RunContext) error {
	limit, err := parseLimit(ctx.Flag("limit"))
	if err != nil {
		return err
	}
	resp, err := h.client.ListRouteEvidence(context.Background(), connect.NewRequest(&routingv1.ListRouteEvidenceRequest{
		Limit:    limit,
		Scenario: ctx.Flag("scenario"),
	}))
	if err != nil {
		return cliapp.WrapAPIError("list route evidence", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no route evidence list")
	}
	results := make([]string, 0, len(resp.Msg.GetEvents()))
	for _, event := range resp.Msg.GetEvents() {
		results = append(results, formatEvidence(event))
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Found %d route event(s).", len(resp.Msg.GetEvents()))},
		ResultsHeading: "Route evidence",
		Results:        results,
		RetrievalHints: []string{"`routing evidence show <event-id>` — inspect one event"},
	})
}

// evidenceProfile summarizes bounded route evidence by task/resource role,
// caller and model. Per-attempt resource telemetry is grouped separately so a
// failed candidate and its fallback are never merged into one model profile.
func (h *handlers) evidenceProfile(ctx cliapp.RunContext) error {
	limit, err := parseLimit(ctx.Flag("limit"))
	if err != nil {
		return err
	}
	if limit < 1 || limit > 100 {
		return fmt.Errorf("--limit must be between 1 and 100; the route-evidence API has a 100-row maximum")
	}
	events, window, err := routeEvidenceProfileEvents(h.client, ctx.Flag("input"), ctx.Flag("scenario"), limit)
	if err != nil {
		return err
	}
	rows := profileEvidence(events)
	if len(events) == int(limit) {
		window += " (possibly truncated at requested limit)"
	}
	if scenario := strings.TrimSpace(ctx.Flag("scenario")); scenario != "" {
		window += " for scenario " + shortLabel(scenario)
	}
	if len(rows) == 0 {
		return ctx.RenderList(cliapp.ListReport{
			Summary:        []string{"No route evidence in " + window + "."},
			ResultsHeading: "Task/resource role and caller latency profile",
			RetrievalHints: []string{"This profile includes route timing and resource-reported per-attempt telemetry when present. Missing values remain explicit; a bounded retained window is not a fixed quality-suite comparison."},
		})
	}
	return ctx.RenderList(cliapp.ListReport{
		Summary:        []string{"Task/resource role and caller latency/usage profile for " + window + ". Nearest-rank p50/p95 are descriptive of this recent sample."},
		ResultsHeading: "Route and per-attempt resource timing by role/caller/model",
		Results:        rows,
		RetrievalHints: []string{"This is a bounded metadata-only read, not a fixed quality-suite comparison. Resource phases are per-attempt observations; queue and TTFT status can report unavailable, and host signals are aggregate context rather than process attribution."},
	})
}

const maxRouteEvidenceReceiptBytes = 2 << 20

// routeEvidenceProfileEvents returns one bounded source snapshot. A supplied
// input receipt is decoded locally so raw evidence and its summary can be
// retained and reproduced from the same exact event set.
func routeEvidenceProfileEvents(client routingconnect.RoutingServiceClient, inputPath, scenario string, limit int32) ([]*routingv1.RouteEvidence, string, error) {
	if strings.TrimSpace(inputPath) != "" {
		raw, err := os.ReadFile(inputPath)
		if err != nil {
			return nil, "", fmt.Errorf("read route evidence receipt: %w", err)
		}
		if len(raw) > maxRouteEvidenceReceiptBytes {
			return nil, "", fmt.Errorf("route evidence receipt exceeds %d byte limit", maxRouteEvidenceReceiptBytes)
		}
		var response routingv1.ListRouteEvidenceResponse
		if err := protojson.Unmarshal(raw, &response); err != nil {
			return nil, "", fmt.Errorf("decode route evidence receipt: %w", err)
		}
		events := response.GetEvents()
		if len(events) > 100 {
			return nil, "", fmt.Errorf("route evidence receipt has %d events; maximum is 100", len(events))
		}
		if strings.TrimSpace(scenario) != "" {
			filtered := make([]*routingv1.RouteEvidence, 0, len(events))
			for _, event := range events {
				if event != nil && event.GetScenario() == scenario {
					filtered = append(filtered, event)
				}
			}
			events = filtered
		}
		if len(events) > int(limit) {
			return nil, "", fmt.Errorf("route evidence receipt has %d matching events; requested limit is %d", len(events), limit)
		}
		return events, fmt.Sprintf("%d retained route events", len(events)), nil
	}
	resp, err := client.ListRouteEvidence(context.Background(), connect.NewRequest(&routingv1.ListRouteEvidenceRequest{
		Limit: limit, Scenario: scenario,
	}))
	if err != nil {
		return nil, "", cliapp.WrapAPIError("profile route evidence", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, "", fmt.Errorf("server returned no route evidence profile")
	}
	return resp.Msg.GetEvents(), fmt.Sprintf("latest %d route events", len(resp.Msg.GetEvents())), nil
}

type evidenceProfileKey struct {
	role, resourceRole, scenario, caller, model, provider string
}

type evidenceProfileBucket struct {
	latencies                  []int64
	inputTokens, outputTokens  []int64
	stageNS                    map[string][]int64
	stageMissing               map[string]int
	latencyMissing             int
	succeeded, failed, blocked int
	firstAt, lastAt            string
}

func profileEvidence(events []*routingv1.RouteEvidence) []string {
	buckets := map[evidenceProfileKey]*evidenceProfileBucket{}
	for _, ev := range events {
		if ev == nil {
			continue
		}
		role := ev.GetTaskRole()
		if strings.TrimSpace(role) == "" {
			role = ev.GetRole()
		}
		key := evidenceProfileKey{
			role:         shortLabel(role),
			resourceRole: shortLabel(ev.GetSelectedResourceRole()),
			scenario:     shortLabel(ev.GetScenario()),
			caller:       shortLabel(ev.GetCaller()),
			model:        shortLabel(ev.GetSelectedModel()),
			provider:     shortLabel(ev.GetSelectedProvider()),
		}
		bucket := buckets[key]
		if bucket == nil {
			bucket = &evidenceProfileBucket{stageNS: map[string][]int64{}, stageMissing: map[string]int{}}
			buckets[key] = bucket
		}
		if ev.GetLatencyMs() > 0 {
			bucket.latencies = append(bucket.latencies, ev.GetLatencyMs())
		} else {
			bucket.latencyMissing++
		}
		if ev.GetInputTokens() > 0 {
			bucket.inputTokens = append(bucket.inputTokens, ev.GetInputTokens())
		}
		if ev.GetOutputTokens() > 0 {
			bucket.outputTokens = append(bucket.outputTokens, ev.GetOutputTokens())
		}
		for _, stage := range evidenceStages {
			if value := stage.value(ev); value > 0 {
				bucket.stageNS[stage.name] = append(bucket.stageNS[stage.name], value)
			} else {
				bucket.stageMissing[stage.name]++
			}
		}
		switch strings.ToLower(ev.GetStatus()) {
		case "succeeded":
			bucket.succeeded++
		case "failed":
			bucket.failed++
		case "blocked", "refused":
			bucket.blocked++
		}
		createdAt := ev.GetCreatedAt()
		if bucket.firstAt == "" || createdAt < bucket.firstAt {
			bucket.firstAt = createdAt
		}
		if createdAt > bucket.lastAt {
			bucket.lastAt = createdAt
		}
	}
	keys := make([]evidenceProfileKey, 0, len(buckets))
	for key := range buckets {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].role != keys[j].role {
			return keys[i].role < keys[j].role
		}
		if keys[i].resourceRole != keys[j].resourceRole {
			return keys[i].resourceRole < keys[j].resourceRole
		}
		if keys[i].scenario != keys[j].scenario {
			return keys[i].scenario < keys[j].scenario
		}
		if keys[i].caller != keys[j].caller {
			return keys[i].caller < keys[j].caller
		}
		if keys[i].model != keys[j].model {
			return keys[i].model < keys[j].model
		}
		return keys[i].provider < keys[j].provider
	})
	lines := make([]string, 0, len(keys))
	for _, key := range keys {
		b := buckets[key]
		values := append([]int64(nil), b.latencies...)
		sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
		totalEvents := len(values) + b.latencyMissing
		lines = append(lines, fmt.Sprintf("role=%s resource_role=%s scenario=%s caller=%s model=%s provider=%s n=%d succeeded=%d failed=%d blocked=%d latency_ms[%s] usage_tokens[input=%s output=%s] stages_ns[%s] span=%s..%s",
			labelOrUnknown(key.role), labelOrUnknown(key.resourceRole), labelOrUnknown(key.scenario), labelOrUnknown(key.caller), labelOrUnknown(key.model), labelOrUnknown(key.provider), totalEvents, b.succeeded, b.failed, b.blocked,
			formatLatencyProfile(values, totalEvents), formatUsageTokenProfile(b.inputTokens, totalEvents), formatUsageTokenProfile(b.outputTokens, totalEvents), formatStageProfile(b), b.firstAt, b.lastAt))
	}
	lines = append(lines, profileResourceAttempts(events)...)
	return lines
}

type resourceAttemptProfileKey struct {
	role, operation, scenario, caller, resourceRole, model, provider string
	runtimeProfileVersion                                            int32
}

type resourceAttemptProfileBucket struct {
	total            int
	metrics          map[string][]int64
	missing          map[string]int
	statuses         map[string]map[string]int
	hostMetrics      map[string][]int64
	hostFloatMetrics map[string][]float64
	hostMissing      map[string]int
}

func profileResourceAttempts(events []*routingv1.RouteEvidence) []string {
	buckets := make(map[resourceAttemptProfileKey]*resourceAttemptProfileBucket)
	for _, event := range events {
		if event == nil {
			continue
		}
		role := event.GetTaskRole()
		if strings.TrimSpace(role) == "" {
			role = event.GetRole()
		}
		for _, attempt := range event.GetResourceAttempts() {
			if attempt == nil {
				continue
			}
			key := resourceAttemptProfileKey{
				role: shortLabel(role), operation: shortLabel(attempt.GetOperation()),
				scenario: shortLabel(event.GetScenario()), caller: shortLabel(event.GetCaller()),
				resourceRole: shortLabel(attempt.GetResourceRole()), model: shortLabel(attempt.GetModel()),
				provider: shortLabel(attempt.GetProvider()), runtimeProfileVersion: attempt.GetRuntimeProfileVersion(),
			}
			bucket := buckets[key]
			if bucket == nil {
				bucket = &resourceAttemptProfileBucket{
					metrics: map[string][]int64{}, missing: map[string]int{},
					statuses: map[string]map[string]int{}, hostMetrics: map[string][]int64{}, hostFloatMetrics: map[string][]float64{}, hostMissing: map[string]int{},
				}
				buckets[key] = bucket
			}
			bucket.total++
			bucket.addMetric("context_window_tokens", int64(attempt.GetContextWindowTokens()), attempt.GetContextWindowTokens() > 0)
			bucket.addMetric("max_output_tokens", int64(attempt.GetRequestedMaxTokens()), attempt.GetRequestedMaxTokens() > 0)
			bucket.addMetric("load_ns", attempt.GetLoadDurationNs(), attempt.GetLoadDurationNs() > 0)
			bucket.addMetric("admission_wait_ns", attempt.GetAdmissionWaitNs(), attempt.GetAdmissionWaitNs() > 0)
			bucket.addMetric("provider_ns", attempt.GetProviderDurationNs(), attempt.GetProviderDurationNs() > 0)
			bucket.addMetric("prefill_ns", attempt.GetPromptEvalDurationNs(), attempt.GetPromptEvalDurationNs() > 0)
			bucket.addMetric("decode_ns", attempt.GetEvalDurationNs(), attempt.GetEvalDurationNs() > 0)
			bucket.addMetric("total_ns", attempt.GetTotalDurationNs(), attempt.GetTotalDurationNs() > 0)
			bucket.addMetric("ttft_ns", attempt.GetTtftDurationNs(), attempt.GetTtftAvailable())
			bucket.addStatus("ttft", attempt.GetTtftStatus())
			bucket.addStatus("gateway_queue", attempt.GetGatewayQueueStatus())
			bucket.addStatus("route_total", attempt.GetRouteTotalStatus())
			bucket.addStatus("vram", attempt.GetVramStatus())
			before, after := attempt.GetHostPressureBefore(), attempt.GetHostPressureAfter()
			if before != nil {
				bucket.addHostIntMetric("mem_available_before_bytes", before.MemAvailableBytes)
			} else {
				bucket.addHostIntMetric("mem_available_before_bytes", nil)
			}
			if after != nil {
				bucket.addHostIntMetric("mem_available_after_bytes", after.MemAvailableBytes)
				bucket.addHostFloatMetric("cpu_some_after_avg10", after.CpuSomeAvg10)
				bucket.addHostFloatMetric("memory_some_after_avg10", after.MemorySomeAvg10)
				bucket.addHostFloatMetric("io_some_after_avg10", after.IoSomeAvg10)
			} else {
				bucket.addHostIntMetric("mem_available_after_bytes", nil)
				bucket.addHostFloatMetric("cpu_some_after_avg10", nil)
				bucket.addHostFloatMetric("memory_some_after_avg10", nil)
				bucket.addHostFloatMetric("io_some_after_avg10", nil)
			}
		}
	}
	keys := make([]resourceAttemptProfileKey, 0, len(buckets))
	for key := range buckets {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		left := []string{a.role, a.operation, a.scenario, a.caller, a.provider, a.resourceRole, a.model}
		right := []string{b.role, b.operation, b.scenario, b.caller, b.provider, b.resourceRole, b.model}
		for index := range left {
			if left[index] != right[index] {
				return left[index] < right[index]
			}
		}
		return a.runtimeProfileVersion < b.runtimeProfileVersion
	})
	lines := make([]string, 0, len(keys))
	for _, key := range keys {
		bucket := buckets[key]
		metricNames := []string{"context_window_tokens", "max_output_tokens", "load_ns", "admission_wait_ns", "provider_ns", "prefill_ns", "decode_ns", "total_ns", "ttft_ns"}
		metrics := make([]string, 0, len(metricNames))
		for _, name := range metricNames {
			metrics = append(metrics, name+"="+formatObservedMetric(bucket.metrics[name], bucket.missing[name], bucket.total))
		}
		statuses := []string{"ttft", "gateway_queue", "route_total", "vram"}
		statusParts := make([]string, 0, len(statuses))
		for _, name := range statuses {
			statusParts = append(statusParts, name+"="+formatStatusCounts(bucket.statuses[name]))
		}
		hostIntNames := []string{"mem_available_before_bytes", "mem_available_after_bytes"}
		hostParts := make([]string, 0, 5)
		for _, name := range hostIntNames {
			hostParts = append(hostParts, name+"="+formatObservedMetric(bucket.hostMetrics[name], bucket.hostMissing[name], bucket.total))
		}
		hostFloatNames := []string{"cpu_some_after_avg10", "memory_some_after_avg10", "io_some_after_avg10"}
		for _, name := range hostFloatNames {
			hostParts = append(hostParts, name+"="+formatObservedFloatMetric(bucket.hostFloatMetrics[name], bucket.hostMissing[name], bucket.total))
		}
		lines = append(lines, fmt.Sprintf("resource_attempt role=%s operation=%s scenario=%s caller=%s provider=%s resource_role=%s model=%s runtime_profile=%d n=%d phases[%s] status[%s] host[%s]",
			labelOrUnknown(key.role), labelOrUnknown(key.operation), labelOrUnknown(key.scenario), labelOrUnknown(key.caller),
			labelOrUnknown(key.provider), labelOrUnknown(key.resourceRole), labelOrUnknown(key.model), key.runtimeProfileVersion,
			bucket.total, strings.Join(metrics, ","), strings.Join(statusParts, ","), strings.Join(hostParts, ",")))
	}
	return lines
}

func (bucket *resourceAttemptProfileBucket) addMetric(name string, value int64, known bool) {
	if !known {
		bucket.missing[name]++
		return
	}
	bucket.metrics[name] = append(bucket.metrics[name], value)
}

func (bucket *resourceAttemptProfileBucket) addStatus(name, value string) {
	if value == "" {
		value = "unreported"
	}
	if bucket.statuses[name] == nil {
		bucket.statuses[name] = map[string]int{}
	}
	bucket.statuses[name][shortLabel(value)]++
}

func (bucket *resourceAttemptProfileBucket) addHostIntMetric(name string, value *int64) {
	if value == nil {
		bucket.hostMissing[name]++
		return
	}
	bucket.hostMetrics[name] = append(bucket.hostMetrics[name], *value)
}

func (bucket *resourceAttemptProfileBucket) addHostFloatMetric(name string, value *float64) {
	if value == nil {
		bucket.hostMissing[name]++
		return
	}
	bucket.hostFloatMetrics[name] = append(bucket.hostFloatMetrics[name], *value)
}

func formatObservedMetric(values []int64, missing, total int) string {
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	if len(values) == 0 {
		return fmt.Sprintf("unavailable(%d/%d)", missing, total)
	}
	return fmt.Sprintf("p50=%d p95=%d n=%d missing=%d", nearestRank(values, 50), nearestRank(values, 95), len(values), missing)
}

func formatObservedFloatMetric(values []float64, missing, total int) string {
	sort.Float64s(values)
	if len(values) == 0 {
		return fmt.Sprintf("unavailable(%d/%d)", missing, total)
	}
	return fmt.Sprintf("p50=%.4g p95=%.4g n=%d missing=%d", nearestRankFloat(values, 50), nearestRankFloat(values, 95), len(values), missing)
}

func nearestRankFloat(sortedValues []float64, percentile int) float64 {
	if len(sortedValues) == 0 {
		return 0
	}
	index := (len(sortedValues)*percentile+99)/100 - 1
	return sortedValues[index]
}

func formatStatusCounts(counts map[string]int) string {
	if len(counts) == 0 {
		return "unreported"
	}
	keys := make([]string, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s:%d", key, counts[key]))
	}
	return strings.Join(parts, "|")
}

func formatLatencyProfile(values []int64, total int) string {
	if len(values) == 0 {
		return fmt.Sprintf("unavailable(%d/%d)", total, total)
	}
	return fmt.Sprintf("p50=%d p95=%d min=%d max=%d n=%d missing=%d", nearestRank(values, 50), nearestRank(values, 95), values[0], values[len(values)-1], len(values), total-len(values))
}

// formatUsageTokenProfile reports only positive provider-reported token counts;
// route evidence uses zero when unavailable, so zeros remain explicit missingness.
func formatUsageTokenProfile(values []int64, total int) string {
	if len(values) == 0 {
		return fmt.Sprintf("unavailable(%d/%d)", total, total)
	}
	sorted := append([]int64(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	return fmt.Sprintf("p50=%d p95=%d n=%d missing=%d", nearestRank(sorted, 50), nearestRank(sorted, 95), len(sorted), total-len(sorted))
}

// evidenceStages are the recorded route timings, in reporting order: the
// gateway's own stages, the resource command, what the resource measured
// inside it, and the overhead outside provider work.
var evidenceStages = []struct {
	name  string
	value func(*routingv1.RouteEvidence) int64
}{
	{"prepare", (*routingv1.RouteEvidence).GetPreparationDurationNs},
	{"plan", (*routingv1.RouteEvidence).GetRoutePlanDurationNs},
	{"role", (*routingv1.RouteEvidence).GetRoleResolutionDurationNs},
	{"eligibility", (*routingv1.RouteEvidence).GetEligibilityDurationNs},
	{"capacity", (*routingv1.RouteEvidence).GetCapacityAdmissionDurationNs},
	{"provider", (*routingv1.RouteEvidence).GetProviderExecutionDurationNs},
	{"provider_runtime", (*routingv1.RouteEvidence).GetProviderRuntimeDurationNs},
	{"admission_wait", (*routingv1.RouteEvidence).GetProviderAdmissionWaitNs},
	{"overhead", (*routingv1.RouteEvidence).GetOverheadDurationNs},
}

func formatStageProfile(bucket *evidenceProfileBucket) string {
	parts := make([]string, 0, len(evidenceStages))
	for _, stage := range evidenceStages {
		name := stage.name
		values := append([]int64(nil), bucket.stageNS[name]...)
		if len(values) == 0 {
			parts = append(parts, fmt.Sprintf("%s=unavailable(%d/%d)", name, bucket.stageMissing[name], bucket.stageMissing[name]))
			continue
		}
		sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
		parts = append(parts, fmt.Sprintf("%s[p50=%d p95=%d n=%d missing=%d]", name, nearestRank(values, 50), nearestRank(values, 95), len(values), bucket.stageMissing[name]))
	}
	return strings.Join(parts, ",")
}

func nearestRank(sortedValues []int64, percentile int) int64 {
	if len(sortedValues) == 0 {
		return 0
	}
	index := (len(sortedValues)*percentile+99)/100 - 1
	if index < 0 {
		index = 0
	}
	if index >= len(sortedValues) {
		index = len(sortedValues) - 1
	}
	return sortedValues[index]
}

func shortLabel(value string) string {
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.TrimSpace(value))
	value = strings.Join(strings.Fields(value), " ")
	runes := []rune(value)
	if len(runes) > 80 {
		return string(runes[:80])
	}
	return string(runes)
}

func labelOrUnknown(value string) string {
	if value == "" {
		return "unknown"
	}
	return value
}

func (h *handlers) evidenceShow(ctx cliapp.RunContext) error {
	id := ctx.Positional("event-id")
	resp, err := h.client.GetRouteEvidence(context.Background(), connect.NewRequest(&routingv1.GetRouteEvidenceRequest{EventId: id}))
	if err != nil {
		return cliapp.WrapAPIError(fmt.Sprintf("show route evidence %q", id), err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.GetEvent() == nil {
		return fmt.Errorf("server returned no route evidence event")
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Fetched route event %s.", resp.Msg.GetEvent().GetEventId())},
		ResultsHeading: "Route evidence",
		Results:        []string{formatEvidence(resp.Msg.GetEvent())},
	})
}

func (h *handlers) health(ctx cliapp.RunContext) error {
	resp, err := h.client.ListProviderHealth(context.Background(), connect.NewRequest(&routingv1.ListProviderHealthRequest{}))
	if err != nil {
		return cliapp.WrapAPIError("list provider health", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no provider health")
	}
	items := resp.Msg.GetItems()
	results := make([]string, 0, len(items))
	for _, ph := range items {
		results = append(results, fmt.Sprintf(
			"%s role=%s kind=%s state=%s effective=%s consecutive_failures=%d last_failure_class=%s cooldown_until=%s",
			ph.GetProvider(), ph.GetRole(), ph.GetKind().String(), ph.GetState(), ph.GetEffectiveState(),
			ph.GetConsecutiveFailures(), ph.GetLastFailureClass(), ph.GetCooldownUntil()))
	}
	summary := fmt.Sprintf("Found %d provider-health record(s).", len(items))
	if len(items) == 0 {
		summary = "No provider circuit-breaker state recorded (all providers healthy)."
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{
		Summary:        []string{summary},
		ResultsHeading: "Provider health",
		Results:        results,
		RetrievalHints: []string{"An `open`/`half_open` effective state explains why a provider is suppressed or probing."},
	})
}

func parseLimit(value string) (int32, error) {
	if value == "" {
		return 20, nil
	}
	n, err := strconv.ParseInt(value, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("--limit must be an integer: %w", err)
	}
	return int32(n), nil
}

func routeCandidateLines(candidates []*routingv1.RouteCandidate) []string {
	lines := make([]string, 0, len(candidates))
	for _, c := range candidates {
		lines = append(lines, fmt.Sprintf("%s role=%s locality=%s selected=%t fallback=%t reasons=%v", c.GetProvider(), c.GetRole(), c.GetLocality(), c.GetSelected(), c.GetFallbackEligible(), c.GetReasons()))
	}
	return lines
}

func reasonLines(reasons []string) []string {
	lines := make([]string, 0, len(reasons))
	for _, reason := range reasons {
		lines = append(lines, "policy: "+reason)
	}
	return lines
}

func formatEvidence(ev *routingv1.RouteEvidence) string {
	if ev == nil {
		return "(no evidence)"
	}
	return fmt.Sprintf("%s status=%s scenario=%s caller=%s operation=%s role=%s provider=%s model=%s locality=%s fallback=%t latency_ms=%d redacted=%t/%t",
		ev.GetEventId(), ev.GetStatus(), ev.GetScenario(), ev.GetCaller(), ev.GetOperation(), ev.GetRole(), ev.GetSelectedProvider(), ev.GetSelectedModel(), ev.GetSelectedLocality(), ev.GetFallbackUsed(), ev.GetLatencyMs(), ev.GetPromptRedacted(), ev.GetResponseRedacted())
}
