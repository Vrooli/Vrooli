package telemetry

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRequestTelemetryPreservesContractAndMissingHostSignals(t *testing.T) {
	raw := `{"contract_version":"ollama.resource.gateway.v1","operation":"generate","role":"chat.small","model":"qwen3.5:4b","runtime_profile_version":1,"context_window_tokens":4096,"admission_wait_ns":17,"provider_duration_ns":99,"ttft_available":false,"ttft_status":"unavailable_buffered","gateway_queue_status":"outside_resource_scope","route_total_status":"outside_resource_scope","vram_status":"not_collected_by_resource","host_pressure_before":{"observed_at":"2026-11-25T12:00:00Z","mem_available_bytes":2048}}`
	var got RequestTelemetry
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if got.ContractVersion != OllamaGatewayContractVersion || got.Operation != OperationGenerate || got.Role != "chat.small" || got.Model != "qwen3.5:4b" || got.ContextWindowTokens != 4096 || got.AdmissionWaitNS != 17 || got.ProviderDurationNS != 99 || got.TTFTAvailable {
		t.Fatalf("telemetry identity/timing mismatch: %+v", got)
	}
	if got.HostPressureBefore == nil || got.HostPressureBefore.MemAvailableBytes == nil || *got.HostPressureBefore.MemAvailableBytes != 2048 || got.HostPressureBefore.MemTotalBytes != nil || got.HostPressureAfter != nil {
		t.Fatalf("missing host signals were not preserved: %+v", got)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "mem_total_bytes") || strings.Contains(string(encoded), "host_pressure_after") {
		t.Fatalf("absent signals were encoded as zero/present: %s", encoded)
	}
}
