package providers

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProtoResourceAttemptPreservesContractAndHostMissingness(t *testing.T) {
	mem := int64(16_000_000_000)
	cpu := 0.5
	source := &ResourceRequestTelemetry{
		ContractVersion: "ollama.resource.gateway.v1", Operation: "generate", Role: "chat.small", Model: "qwen3.5:4b",
		RuntimeProfileVersion: 2, ContextWindowTokens: 8192, RequestedMaxTokens: 256, AdmissionWaitNS: 11,
		ProviderDurationNS: 22, LoadDurationNS: 33, PromptEvalCount: 44, PromptEvalDurationNS: 55,
		EvalCount: 66, EvalDurationNS: 77, TotalDurationNS: 88, TTFTAvailable: true, TTFTDurationNS: 89,
		TTFTStatus: "unavailable_buffered", GatewayQueueStatus: "outside_resource_scope",
		RouteTotalStatus: "outside_resource_scope", VRAMStatus: "not_collected_by_resource",
		HostPressureBefore: &ResourceHostPressureSample{ObservedAt: "2026-11-25T00:00:00Z", MemAvailableBytes: &mem},
		HostPressureAfter:  &ResourceHostPressureSample{ObservedAt: "2026-11-25T00:00:01Z", CPUSomeAvg10: &cpu},
	}
	got := ProtoResourceAttempt(2, ProviderOllama, "chat.small", source)
	require.Equal(t, int32(2), got.GetAttempt())
	require.Equal(t, ProviderOllama, got.GetProvider())
	require.Equal(t, "chat.small", got.GetResourceRole())
	require.Equal(t, "generate", got.GetOperation())
	require.Equal(t, "ollama.resource.gateway.v1", got.GetContractVersion())
	require.Equal(t, int32(8192), got.GetContextWindowTokens())
	require.Equal(t, int64(33), got.GetLoadDurationNs())
	require.Equal(t, int32(44), got.GetPromptEvalCount())
	require.Equal(t, int64(77), got.GetEvalDurationNs())
	require.True(t, got.GetTtftAvailable())
	require.Equal(t, int64(89), got.GetTtftDurationNs())
	require.Equal(t, "unavailable_buffered", got.GetTtftStatus())
	require.NotNil(t, got.GetHostPressureBefore().MemAvailableBytes)
	require.Nil(t, got.GetHostPressureBefore().MemTotalBytes)
	require.NotNil(t, got.GetHostPressureAfter().CpuSomeAvg10)
	require.Nil(t, got.GetHostPressureAfter().MemorySomeAvg10)

	got.GetHostPressureBefore().MemAvailableBytes = nil
	require.NotNil(t, source.HostPressureBefore.MemAvailableBytes, "protobuf mapping must not alias mutable provider data")
}
