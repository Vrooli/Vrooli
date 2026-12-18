package providers

import routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/routing"

// ProtoResourceAttempt maps one versioned resource observation into the
// Gateway's typed, persisted evidence contract. A nil source stays absent.
func ProtoResourceAttempt(attempt int32, provider, resourceRole string, source *ResourceRequestTelemetry) *routingv1.ResourceAttemptTelemetry {
	if source == nil {
		return nil
	}
	return &routingv1.ResourceAttemptTelemetry{
		Attempt: attempt, Provider: provider, ResourceRole: resourceRole,
		Operation: source.Operation, Role: source.Role, Model: source.Model,
		RuntimeProfileVersion: int32(source.RuntimeProfileVersion), ContextWindowTokens: int32(source.ContextWindowTokens),
		RequestedMaxTokens: int32(source.RequestedMaxTokens), AdmissionWaitNs: source.AdmissionWaitNS,
		ProviderDurationNs: source.ProviderDurationNS, LoadDurationNs: source.LoadDurationNS,
		PromptEvalCount: int32(source.PromptEvalCount), PromptEvalDurationNs: source.PromptEvalDurationNS,
		EvalCount: int32(source.EvalCount), EvalDurationNs: source.EvalDurationNS, TotalDurationNs: source.TotalDurationNS,
		TtftAvailable: source.TTFTAvailable, TtftDurationNs: source.TTFTDurationNS, TtftStatus: source.TTFTStatus,
		GatewayQueueStatus: source.GatewayQueueStatus, RouteTotalStatus: source.RouteTotalStatus, VramStatus: source.VRAMStatus,
		HostPressureBefore: protoHostPressure(source.HostPressureBefore),
		HostPressureAfter:  protoHostPressure(source.HostPressureAfter),
		ContractVersion:    source.ContractVersion,
	}
}

func protoHostPressure(source *ResourceHostPressureSample) *routingv1.ResourceHostPressureTelemetry {
	if source == nil {
		return nil
	}
	return &routingv1.ResourceHostPressureTelemetry{
		ObservedAt: source.ObservedAt, MemTotalBytes: cloneInt64(source.MemTotalBytes),
		MemAvailableBytes: cloneInt64(source.MemAvailableBytes), SwapTotalBytes: cloneInt64(source.SwapTotalBytes),
		SwapFreeBytes: cloneInt64(source.SwapFreeBytes), CpuSomeAvg10: cloneFloat64(source.CPUSomeAvg10),
		MemorySomeAvg10: cloneFloat64(source.MemorySomeAvg10), MemoryFullAvg10: cloneFloat64(source.MemoryFullAvg10),
		IoSomeAvg10: cloneFloat64(source.IOSomeAvg10), IoFullAvg10: cloneFloat64(source.IOFullAvg10),
	}
}

func cloneInt64(value *int64) *int64 {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneFloat64(value *float64) *float64 {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

// ProtoResourceAttempts maps recorded attempt observations without aggregating
// them. Attempts with no supported resource telemetry have no entry.
func ProtoResourceAttempts(attempts []ResourceTelemetryAttempt) []*routingv1.ResourceAttemptTelemetry {
	if len(attempts) == 0 {
		return nil
	}
	out := make([]*routingv1.ResourceAttemptTelemetry, 0, len(attempts))
	for _, attempt := range attempts {
		mapped := ProtoResourceAttempt(attempt.Attempt, attempt.Provider, attempt.ResourceRole, &attempt.Telemetry)
		if mapped != nil {
			out = append(out, mapped)
		}
	}
	return out
}
