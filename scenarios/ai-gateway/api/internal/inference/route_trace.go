package inference

import (
	"context"
	"sync"
	"time"

	"ai-gateway/internal/providers"
)

// routeTrace collects what the provider walk did for one typed request so its
// route event records the candidate that ran and the time the provider took.
// The walk may try several candidates and, for embeddings, several batches;
// the trace keeps the last candidate tried and sums the time across calls.
type routeTrace struct {
	mu                sync.Mutex
	attempts          int
	candidates        map[string]struct{}
	provider          string
	resourceRole      string
	model             string
	locality          string
	executionNS       int64
	runtimeNS         int64
	admissionNS       int64
	runtimeKnown      bool
	resourceTelemetry []providers.ResourceTelemetryAttempt
}

type routeTraceKey struct{}

func withRouteTrace(ctx context.Context) (context.Context, *routeTrace) {
	trace := &routeTrace{candidates: map[string]struct{}{}}
	return context.WithValue(ctx, routeTraceKey{}, trace), trace
}

// executeTraced runs one provider call and adds it to the request's trace.
// Every typed path that dispatches inference goes through it, so no provider
// call escapes the route record.
func executeTraced(ctx context.Context, adapter providers.Adapter, resolved providers.ResolvedRole, request providers.ExecutionRequest) (providers.ExecutionResult, error) {
	started := time.Now()
	execution, err := adapter.Execute(ctx, request)
	traceAttempt(ctx, adapter.Provider, request.Role, resolved, time.Since(started), execution.Timing)
	return execution, err
}

// traceAttempt adds one provider call to the trace ctx carries, if any. A
// batched call records each request's share against that request's trace.
func traceAttempt(ctx context.Context, provider, resourceRole string, resolved providers.ResolvedRole, took time.Duration, timing providers.ProviderTiming) {
	if trace, _ := ctx.Value(routeTraceKey{}).(*routeTrace); trace != nil {
		trace.attempt(provider, resourceRole, resolved, took, timing)
	}
}

func (t *routeTrace) attempt(provider, resourceRole string, resolved providers.ResolvedRole, took time.Duration, timing providers.ProviderTiming) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.attempts++
	t.candidates[provider+"/"+resourceRole] = struct{}{}
	t.provider, t.resourceRole = provider, resourceRole
	t.model, t.locality = resolved.Model, resolved.Locality
	t.executionNS += max(int64(took), 0)
	if timing.RequestTelemetry != nil {
		t.resourceTelemetry = append(t.resourceTelemetry, providers.ResourceTelemetryAttempt{
			Attempt: int32(t.attempts), Provider: provider, ResourceRole: resourceRole,
			Telemetry: *cloneResourceTelemetry(*timing.RequestTelemetry),
		})
	}
	if timing.RuntimeNS > 0 {
		t.runtimeKnown = true
		t.runtimeNS += timing.RuntimeNS
		t.admissionNS += max(timing.AdmissionWaitNS, 0)
	}
}

// routeTraceSnapshot is a trace's settled values.
type routeTraceSnapshot struct {
	attempts, candidates                    int
	provider, resourceRole, model, locality string
	executionNS, runtimeNS, admissionNS     int64
	runtimeKnown                            bool
	resourceTelemetry                       []providers.ResourceTelemetryAttempt
}

func (t *routeTrace) snapshot() routeTraceSnapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	telemetry := make([]providers.ResourceTelemetryAttempt, len(t.resourceTelemetry))
	for i, sample := range t.resourceTelemetry {
		telemetry[i] = sample
		telemetry[i].Telemetry = *cloneResourceTelemetry(sample.Telemetry)
	}
	return routeTraceSnapshot{
		attempts: t.attempts, candidates: len(t.candidates),
		provider: t.provider, resourceRole: t.resourceRole, model: t.model, locality: t.locality,
		executionNS: t.executionNS, runtimeNS: t.runtimeNS, admissionNS: t.admissionNS, runtimeKnown: t.runtimeKnown,
		resourceTelemetry: telemetry,
	}
}

func cloneResourceTelemetry(sample providers.ResourceRequestTelemetry) *providers.ResourceRequestTelemetry {
	copy := sample
	copy.HostPressureBefore = cloneHostPressure(sample.HostPressureBefore)
	copy.HostPressureAfter = cloneHostPressure(sample.HostPressureAfter)
	return &copy
}

func cloneHostPressure(sample *providers.ResourceHostPressureSample) *providers.ResourceHostPressureSample {
	if sample == nil {
		return nil
	}
	copy := *sample
	if sample.MemTotalBytes != nil {
		v := *sample.MemTotalBytes
		copy.MemTotalBytes = &v
	}
	if sample.MemAvailableBytes != nil {
		v := *sample.MemAvailableBytes
		copy.MemAvailableBytes = &v
	}
	if sample.SwapTotalBytes != nil {
		v := *sample.SwapTotalBytes
		copy.SwapTotalBytes = &v
	}
	if sample.SwapFreeBytes != nil {
		v := *sample.SwapFreeBytes
		copy.SwapFreeBytes = &v
	}
	if sample.CPUSomeAvg10 != nil {
		v := *sample.CPUSomeAvg10
		copy.CPUSomeAvg10 = &v
	}
	if sample.MemorySomeAvg10 != nil {
		v := *sample.MemorySomeAvg10
		copy.MemorySomeAvg10 = &v
	}
	if sample.MemoryFullAvg10 != nil {
		v := *sample.MemoryFullAvg10
		copy.MemoryFullAvg10 = &v
	}
	if sample.IOSomeAvg10 != nil {
		v := *sample.IOSomeAvg10
		copy.IOSomeAvg10 = &v
	}
	if sample.IOFullAvg10 != nil {
		v := *sample.IOFullAvg10
		copy.IOFullAvg10 = &v
	}
	return &copy
}
