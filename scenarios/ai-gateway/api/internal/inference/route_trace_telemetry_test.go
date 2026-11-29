package inference

import (
	"context"
	"testing"

	"ai-gateway/internal/providers"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

type telemetryCommandRunner struct {
	stdout  string
	command providers.Command
}

func (r *telemetryCommandRunner) Run(_ context.Context, command providers.Command) (providers.Result, error) {
	r.command = command
	return providers.Result{Stdout: r.stdout}, nil
}

func TestNormalOllamaAttemptCarriesCompleteResourceTelemetryIntoTrace(t *testing.T) {
	runner := &telemetryCommandRunner{stdout: `{"response":"ok","admission_wait_ns":1200,"provider_duration_ns":91000000,"request_telemetry":{"contract_version":"ollama.resource.gateway.v1","operation":"generate","role":"chat.small","model":"qwen3.5:4b","runtime_profile_version":1,"context_window_tokens":4096,"requested_max_tokens":128,"admission_wait_ns":1200,"provider_duration_ns":91000000,"load_duration_ns":9000000,"prompt_eval_count":17,"prompt_eval_duration_ns":12000000,"eval_count":31,"eval_duration_ns":47000000,"total_duration_ns":72000000,"ttft_available":false,"ttft_status":"unavailable_buffered","gateway_queue_status":"outside_resource_scope","route_total_status":"outside_resource_scope","vram_status":"not_collected_by_resource","host_pressure_before":{"observed_at":"2026-11-25T12:00:00Z","mem_available_bytes":32000000000,"swap_free_bytes":7000000000,"cpu_some_avg10":0.4},"host_pressure_after":{"observed_at":"2026-11-25T12:00:01Z","mem_available_bytes":31000000000,"swap_free_bytes":7000000000,"cpu_some_avg10":0.5}}}`}
	adapter := providers.Adapter{Provider: providers.ProviderOllama, CommandName: "resource-ollama", Locality: "local", Runner: runner}
	request := providers.ExecutionRequest{
		Kind: sharedv1.RequestKind_REQUEST_KIND_TEXT_GENERATION, Role: "chat.small",
		ExpectedModel: "qwen3.5:4b", InputText: "hello",
	}
	resolved := providers.ResolvedRole{Role: "chat.small", Model: "qwen3.5:4b", Locality: "local"}
	ctx, trace := withRouteTrace(context.Background())
	result, err := executeTraced(ctx, adapter, resolved, request)
	if err != nil {
		t.Fatalf("executeTraced: %v", err)
	}
	if runner.command.Name != "resource-ollama" || len(runner.command.Args) < 3 || runner.command.Args[0] != "gateway" || runner.command.Args[1] != "generate" {
		t.Fatalf("normal adapter path did not invoke the resource gateway: %+v", runner.command)
	}
	if result.Timing.RequestTelemetry == nil {
		t.Fatal("adapter discarded the typed request telemetry envelope")
	}
	snapshot := trace.snapshot()
	if snapshot.attempts != 1 || snapshot.runtimeNS != 91_000_000 || snapshot.admissionNS != 1_200 || len(snapshot.resourceTelemetry) != 1 {
		t.Fatalf("trace summary = %+v", snapshot)
	}
	got := snapshot.resourceTelemetry[0]
	telemetry := got.Telemetry
	if got.Attempt != 1 || got.Provider != providers.ProviderOllama || got.ResourceRole != "chat.small" || telemetry.Operation != "generate" || telemetry.Role != "chat.small" || telemetry.Model != "qwen3.5:4b" || telemetry.ContextWindowTokens != 4096 || telemetry.RequestedMaxTokens != 128 || telemetry.LoadDurationNS != 9_000_000 || telemetry.PromptEvalCount != 17 || telemetry.PromptEvalDurationNS != 12_000_000 || telemetry.EvalCount != 31 || telemetry.EvalDurationNS != 47_000_000 || telemetry.TotalDurationNS != 72_000_000 || telemetry.TTFTAvailable || telemetry.TTFTStatus != "unavailable_buffered" || telemetry.HostPressureBefore == nil || telemetry.HostPressureAfter == nil || telemetry.HostPressureAfter.CPUSomeAvg10 == nil || *telemetry.HostPressureAfter.CPUSomeAvg10 != 0.5 {
		t.Fatalf("normal gateway trace lost telemetry fields: %+v", got)
	}
	*result.Timing.RequestTelemetry.HostPressureBefore.MemAvailableBytes = 1
	if *snapshot.resourceTelemetry[0].Telemetry.HostPressureBefore.MemAvailableBytes != 32_000_000_000 {
		t.Fatal("trace snapshot aliases mutable adapter telemetry")
	}
}
