package routing

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/routing"
	routingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/routing/routing_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
)

type profileCaptureClient struct {
	routingconnect.RoutingServiceClient
	request *routingv1.ListRouteEvidenceRequest
	events  []*routingv1.RouteEvidence
}

func (c *profileCaptureClient) ListRouteEvidence(_ context.Context, req *connect.Request[routingv1.ListRouteEvidenceRequest]) (*connect.Response[routingv1.ListRouteEvidenceResponse], error) {
	c.request = req.Msg
	return connect.NewResponse(&routingv1.ListRouteEvidenceResponse{Events: c.events}), nil
}

func TestProfileEvidenceGroupsByRoleCallerAndModelWithNearestRank(t *testing.T) {
	rows := profileEvidence([]*routingv1.RouteEvidence{
		{TaskRole: "chat.small", SelectedResourceRole: "chat.small", Scenario: "agent-manager", Caller: "scenario:agent-manager/api", SelectedModel: "compact", SelectedProvider: "ollama", Status: "succeeded", LatencyMs: 10, ProviderExecutionDurationNs: 10, InputTokens: 10, OutputTokens: 2, CreatedAt: "2026-01-01T00:00:00Z"},
		{TaskRole: "chat.small", SelectedResourceRole: "chat.small", Scenario: "agent-manager", Caller: "scenario:agent-manager/api", SelectedModel: "compact", SelectedProvider: "ollama", Status: "failed", LatencyMs: 20, ProviderExecutionDurationNs: 20, InputTokens: 20, CreatedAt: "2026-01-01T00:00:01Z"},
		{Role: "chat.small", SelectedResourceRole: "chat.small", Scenario: "agent-manager", Caller: "scenario:agent-manager/api", SelectedModel: "compact", SelectedProvider: "ollama", Status: "blocked", ProviderExecutionDurationNs: 100, CreatedAt: "2026-01-01T00:00:02Z"},
		{TaskRole: "chat.small", SelectedResourceRole: "chat.small", Scenario: "web-console", Caller: "scenario:web-console/api", SelectedModel: "compact", SelectedProvider: "ollama", Status: "succeeded", LatencyMs: 30, CreatedAt: "2026-01-01T00:00:02Z"},
		{TaskRole: "chat.small", SelectedResourceRole: "chat.small", Scenario: "agent-manager", Caller: "scenario:agent-manager/api", SelectedModel: "large", SelectedProvider: "ollama", Status: "succeeded", LatencyMs: 7, CreatedAt: "2026-01-01T00:00:03Z"},
		{TaskRole: "chat.small", SelectedResourceRole: "chat.small.v2", Scenario: "agent-manager", Caller: "scenario:agent-manager/api", SelectedModel: "compact", SelectedProvider: "ollama", Status: "succeeded", LatencyMs: 50, CreatedAt: "2026-01-01T00:00:04Z"},
	})
	if len(rows) != 4 {
		t.Fatalf("profile rows = %d, want 4: %v", len(rows), rows)
	}
	if !strings.Contains(rows[0], "role=chat.small resource_role=chat.small scenario=agent-manager caller=scenario:agent-manager/api model=compact provider=ollama n=3 succeeded=1 failed=1 blocked=1 latency_ms[p50=10 p95=20 min=10 max=20 n=2 missing=1]") {
		t.Fatalf("compact profile row missing expected counts/nearest-rank latency: %s", rows[0])
	}
	if !strings.Contains(rows[0], "provider[p50=20 p95=100 n=3 missing=0]") {
		t.Fatalf("provider stage profile missing: %s", rows[0])
	}
	if !strings.Contains(rows[0], "usage_tokens[input=p50=10 p95=20 n=2 missing=1 output=p50=2 p95=2 n=1 missing=2]") {
		t.Fatalf("token usage counts or zero-as-missing signal absent: %s", rows[0])
	}
	if !strings.Contains(rows[1], "resource_role=chat.small scenario=agent-manager caller=scenario:agent-manager/api model=large provider=ollama n=1") {
		t.Fatalf("second model bucket = %s", rows[1])
	}
	if !strings.Contains(rows[2], "resource_role=chat.small scenario=web-console caller=scenario:web-console/api model=compact provider=ollama n=1") {
		t.Fatalf("third caller bucket = %s", rows[2])
	}
	if !strings.Contains(rows[3], "resource_role=chat.small.v2 scenario=agent-manager caller=scenario:agent-manager/api model=compact provider=ollama n=1") {
		t.Fatalf("fourth resource-role bucket = %s", rows[3])
	}
}

func TestEvidenceProfileReadsMetadataOnlyBoundedWindow(t *testing.T) {
	flags := map[string]string{"scenario": "source-ledger", "limit": "100"}
	flagSchema := []cliapp.Flag{{Name: "scenario"}, {Name: "limit"}, {Name: "input"}}
	stdout := &bytes.Buffer{}
	ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
		Schema: cliapp.ArgSchema{Flags: flagSchema}, Flags: flags, JSON: true, Stdout: stdout,
	})
	client := &profileCaptureClient{events: []*routingv1.RouteEvidence{
		{TaskRole: "embedding.default", SelectedResourceRole: "embedding.default", Scenario: "source-ledger", Caller: "scenario:source-ledger/api", SelectedModel: "nomic-embed-text:latest", SelectedProvider: "ollama", Status: "succeeded", LatencyMs: 1865, CreatedAt: "2026-11-20T19:07:00Z"},
	}}
	if err := (&handlers{client: client}).evidenceProfile(ctx); err != nil {
		t.Fatalf("evidence profile: %v", err)
	}
	if client.request == nil || client.request.GetLimit() != 100 || client.request.GetScenario() != "source-ledger" {
		t.Fatalf("route evidence request = %+v", client.request)
	}
	if !strings.Contains(stdout.String(), "role=embedding.default resource_role=embedding.default scenario=source-ledger caller=scenario:source-ledger/api") || strings.Contains(stdout.String(), "prompt") {
		t.Fatalf("profile output should contain metadata role only: %s", stdout.String())
	}
}

func TestEvidenceProfileRejectsLimitAboveAPIWindow(t *testing.T) {
	ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
		Schema: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "limit"}, {Name: "input"}}}, Flags: map[string]string{"limit": "101"},
	})
	if err := (&handlers{client: &profileCaptureClient{}}).evidenceProfile(ctx); err == nil || !strings.Contains(err.Error(), "100-row maximum") {
		t.Fatalf("profile error = %v, want API limit refusal", err)
	}
}

func TestEvidenceProfileReplaysOneFrozenReceiptWithoutAPICall(t *testing.T) {
	receipt := &routingv1.ListRouteEvidenceResponse{Events: []*routingv1.RouteEvidence{
		{TaskRole: "chat.default", Scenario: "source-ledger", Caller: "scenario:source-ledger/api", SelectedModel: "qwen3.5:9b", SelectedProvider: "ollama", Status: "succeeded", LatencyMs: 25, ProviderRuntimeDurationNs: 17, ProviderAdmissionWaitNs: 3, InputTokens: 123, OutputTokens: 9, CreatedAt: "2026-11-24T12:00:00Z"},
		{TaskRole: "chat.default", Scenario: "agent-manager", Caller: "scenario:agent-manager/api", SelectedModel: "qwen3.5:9b", SelectedProvider: "ollama", Status: "succeeded", LatencyMs: 40, CreatedAt: "2026-11-24T12:00:01Z"},
	}}
	raw, err := protojson.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "route-evidence.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	flags := map[string]string{"input": path, "scenario": "source-ledger", "limit": "100"}
	stdout := &bytes.Buffer{}
	ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
		Schema: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "input"}, {Name: "scenario"}, {Name: "limit"}}},
		Flags:  flags, JSON: true, Stdout: stdout,
	})
	if err := (&handlers{}).evidenceProfile(ctx); err != nil {
		t.Fatalf("offline route evidence profile: %v", err)
	}
	output := stdout.String()
	if !strings.Contains(output, "1 retained route events") || !strings.Contains(output, "caller=scenario:source-ledger/api") {
		t.Fatalf("profile did not use the filtered retained receipt: %s", output)
	}
	if !strings.Contains(output, "provider_runtime[p50=17 p95=17 n=1 missing=0]") || !strings.Contains(output, "admission_wait[p50=3 p95=3 n=1 missing=0]") {
		t.Fatalf("profile dropped observed provider timings: %s", output)
	}
	if !strings.Contains(output, "usage_tokens[input=p50=123 p95=123 n=1 missing=0 output=p50=9 p95=9 n=1 missing=0]") {
		t.Fatalf("profile dropped reported token context: %s", output)
	}
}

func TestRouteEvidenceProfileReceiptBoundsAndPreservesMissingTiming(t *testing.T) {
	path := filepath.Join(t.TempDir(), "route-evidence.json")
	oversized := bytes.Repeat([]byte(" "), maxRouteEvidenceReceiptBytes+1)
	if err := os.WriteFile(path, oversized, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := routeEvidenceProfileEvents(nil, path, "", 100); err == nil || !strings.Contains(err.Error(), "byte limit") {
		t.Fatalf("oversized receipt error = %v", err)
	}

	receipt := &routingv1.ListRouteEvidenceResponse{Events: make([]*routingv1.RouteEvidence, 101)}
	for i := range receipt.Events {
		receipt.Events[i] = &routingv1.RouteEvidence{TaskRole: "chat.default"}
	}
	raw, err := protojson.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := routeEvidenceProfileEvents(nil, path, "", 100); err == nil || !strings.Contains(err.Error(), "maximum is 100") {
		t.Fatalf("over-limit receipt error = %v", err)
	}

	receipt.Events = receipt.Events[:1]
	raw, err = protojson.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	events, _, err := routeEvidenceProfileEvents(nil, path, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	rows := profileEvidence(events)
	if len(rows) != 1 || !strings.Contains(rows[0], "latency_ms[unavailable(1/1)]") || !strings.Contains(rows[0], "provider_runtime=unavailable(1/1)") || !strings.Contains(rows[0], "admission_wait=unavailable(1/1)") {
		t.Fatalf("unobserved provider timings should stay unavailable: %v", rows)
	}
}

func TestProfileEvidenceDoesNotReportBlockedZeroLatencyAsMeasurement(t *testing.T) {
	rows := profileEvidence([]*routingv1.RouteEvidence{{TaskRole: "rerank.llm_fallback", Status: "blocked", LatencyMs: 0}})
	if len(rows) != 1 || !strings.Contains(rows[0], "blocked=1 latency_ms[unavailable(1/1)]") {
		t.Fatalf("blocked event without a duration should remain unavailable: %v", rows)
	}
}

func TestProfileEvidenceReportsPerAttemptPhasesAndMissingnessWithoutMergingFallback(t *testing.T) {
	memAvailable := int64(32_000_000_000)
	cpuPressure := 0.5
	rows := profileEvidence([]*routingv1.RouteEvidence{
		{
			TaskRole: "chat.small", Scenario: "agent-manager", Caller: "scenario:agent-manager/api",
			SelectedProvider: "openrouter", SelectedModel: "remote-v1", Status: "succeeded", FallbackUsed: true, LatencyMs: 120,
			ResourceAttempts: []*routingv1.ResourceAttemptTelemetry{
				{
					Attempt: 1, Provider: "ollama", ResourceRole: "chat.small", Operation: "generate", Role: "chat.small", Model: "qwen3.5:4b",
					RuntimeProfileVersion: 2, ContextWindowTokens: 4096, RequestedMaxTokens: 128, AdmissionWaitNs: 1000,
					ProviderDurationNs: 90_000_000, LoadDurationNs: 9_000_000, PromptEvalDurationNs: 12_000_000,
					EvalDurationNs: 47_000_000, TotalDurationNs: 72_000_000, TtftStatus: "unavailable_buffered",
					GatewayQueueStatus: "outside_resource_scope", RouteTotalStatus: "outside_resource_scope", VramStatus: "not_collected_by_resource",
					HostPressureBefore: &routingv1.ResourceHostPressureTelemetry{MemAvailableBytes: &memAvailable},
					HostPressureAfter:  &routingv1.ResourceHostPressureTelemetry{CpuSomeAvg10: &cpuPressure},
				},
				{
					Attempt: 2, Provider: "openrouter", ResourceRole: "chat.remote", Operation: "generate", Role: "chat.small", Model: "remote-v1",
					ProviderDurationNs: 100_000_000, TotalDurationNs: 100_000_000, GatewayQueueStatus: "outside_resource_scope",
				},
			},
		},
		{
			TaskRole: "chat.small", Scenario: "agent-manager", Caller: "scenario:agent-manager/api",
			SelectedProvider: "ollama", SelectedModel: "qwen3.5:4b", Status: "succeeded", LatencyMs: 100,
			ResourceAttempts: []*routingv1.ResourceAttemptTelemetry{{
				Attempt: 1, Provider: "ollama", ResourceRole: "chat.small", Operation: "generate", Role: "chat.small", Model: "qwen3.5:4b",
				RuntimeProfileVersion: 2, ContextWindowTokens: 4096, RequestedMaxTokens: 128, ProviderDurationNs: 100_000_000,
				EvalDurationNs: 50_000_000, TotalDurationNs: 80_000_000, TtftAvailable: true, TtftDurationNs: 15_000_000,
				TtftStatus: "observed", GatewayQueueStatus: "outside_resource_scope",
			}},
		},
	})
	if len(rows) != 4 {
		t.Fatalf("expected two route rows and two distinct resource-attempt rows, got %d: %v", len(rows), rows)
	}
	ollamaRow := rows[2]
	if !strings.Contains(ollamaRow, "resource_attempt role=chat.small operation=generate") || !strings.Contains(ollamaRow, "provider=ollama resource_role=chat.small model=qwen3.5:4b runtime_profile=2 n=2") {
		t.Fatalf("Ollama attempt identity was not kept separate: %s", ollamaRow)
	}
	for _, expected := range []string{
		"load_ns=p50=9000000 p95=9000000 n=1 missing=1",
		"admission_wait_ns=p50=1000 p95=1000 n=1 missing=1",
		"prefill_ns=p50=12000000 p95=12000000 n=1 missing=1",
		"decode_ns=p50=47000000 p95=50000000 n=2 missing=0",
		"ttft_ns=p50=15000000 p95=15000000 n=1 missing=1",
		"gateway_queue=outside_resource_scope:2",
		"mem_available_before_bytes=p50=32000000000 p95=32000000000 n=1 missing=1",
		"cpu_some_after_avg10=p50=0.5 p95=0.5 n=1 missing=1",
	} {
		if !strings.Contains(ollamaRow, expected) {
			t.Fatalf("Ollama per-attempt profile missing %q: %s", expected, ollamaRow)
		}
	}
	if !strings.Contains(rows[3], "provider=openrouter resource_role=chat.remote model=remote-v1 runtime_profile=0 n=1") {
		t.Fatalf("fallback attempt must remain a separate provider/model profile: %s", rows[3])
	}
}

func TestProfileEvidenceSanitizesUnboundedLabels(t *testing.T) {
	rows := profileEvidence([]*routingv1.RouteEvidence{{
		TaskRole: "chat.small\nforged", SelectedModel: "model\tname", SelectedProvider: "ollama",
		Status: "succeeded", LatencyMs: 5,
	}})
	if len(rows) != 1 || strings.ContainsAny(rows[0], "\r\n\t") {
		t.Fatalf("profile row contains control characters: %q", rows)
	}
	if !strings.Contains(rows[0], "role=chat.small forged") || !strings.Contains(rows[0], "model=model name") {
		t.Fatalf("profile row did not normalize labels: %s", rows[0])
	}
}
