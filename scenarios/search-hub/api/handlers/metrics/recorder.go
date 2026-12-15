package metrics

import (
	"context"
	"log"

	internalmetrics "search-hub/internal/metrics"
	internalrouting "search-hub/internal/routing"
)

// TelemetryBridge adapts the metrics SQLite store to the routing domain's
// TelemetryRecorder seam. It lives at the wiring edge precisely so
// internal/metrics never imports internal/routing (and vice versa): the router
// owns the TelemetrySample shape (consumer-defined seam), the store owns the
// Sample shape, and this bridge translates between them.
//
// Record is best-effort by the routing seam's contract — it logs and swallows
// the store error so a telemetry write failure never affects the live query.
type TelemetryBridge struct {
	store  internalmetrics.Store
	logger *log.Logger
}

// NewTelemetryBridge constructs the bridge. Logger defaults to log.Default()
// when nil.
func NewTelemetryBridge(store internalmetrics.Store, logger *log.Logger) *TelemetryBridge {
	if logger == nil {
		logger = log.Default()
	}
	return &TelemetryBridge{store: store, logger: logger}
}

// Compile-time guarantee the bridge satisfies the routing seam.
var _ internalrouting.TelemetryRecorder = (*TelemetryBridge)(nil)

// Record translates the router's TelemetrySample into a metrics.Sample and
// returns the store outcome for the timing observer.
func (b *TelemetryBridge) Record(ctx context.Context, s internalrouting.TelemetrySample) error {
	providerResults := make(map[string]internalmetrics.ProviderResult, len(s.ProviderResults))
	for pid, provider := range s.ProviderResults {
		providerResults[pid] = internalmetrics.ProviderResult{
			HitCount:      provider.HitCount,
			LatencyMs:     provider.LatencyMs,
			Degraded:      provider.Degraded,
			DegradeReason: provider.DegradeReason,
		}
	}
	if err := b.store.Record(ctx, internalmetrics.Sample{
		QueryHash:               s.QueryHash,
		RoutedTypes:             s.RoutedTypes,
		ProviderResults:         providerResults,
		ResultCount:             s.ResultCount,
		Degraded:                s.Degraded,
		Reranked:                s.Reranked,
		AutoRoutedExternal:      s.AutoRoutedExternal,
		Escalated:               s.Escalated,
		LatencyMs:               s.LatencyMs,
		RoutingMode:             s.RoutingMode,
		EligibleProviderCount:   s.EligibleProviderCount,
		SelectedProviderCount:   s.SelectedProviderCount,
		SelectedLeafCount:       s.SelectedLeafCount,
		WidenedLeafCount:        s.WidenedLeafCount,
		FanoutWidthBoundReached: s.FanoutWidthBoundReached,
		WithheldExternalCount:   s.WithheldExternalCount,
		QueuedProviderCount:     s.QueuedProviderCount,
		ClassifierLatencyMs:     s.ClassifierLatencyMs,
		ResolverLatencyMs:       s.ResolverLatencyMs,
		ResolverCacheHits:       s.ResolverCacheHits,
		ResolverCacheMisses:     s.ResolverCacheMisses,
		FanoutLatencyMs:         s.FanoutLatencyMs,
		RerankLatencyMs:         s.RerankLatencyMs,
		RerankCandidateCount:    s.RerankCandidateCount,
		RerankerLeg:             s.RerankerLeg,
		ResponseDegradeReason:   s.ResponseDegradeReason,
	}); err != nil {
		b.logger.Printf("metrics.TelemetryBridge.Record failed (%T)", err)
		return err
	}
	return nil
}
