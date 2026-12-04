package control

import (
	"context"
	"strings"
	"time"

	"device-control/strategy"
)

const agentSemanticSnapshotMaxAge = 500 * time.Millisecond

type semanticSnapshotContextKey struct{}

// semanticSnapshotTargetResolver is an optional adapter seam for resolving a
// target from an already observed accessibility snapshot without taking a
// second screenshot or hierarchy dump.
type semanticSnapshotTargetResolver interface {
	ResolveSemanticSnapshot(context.Context, string, strategy.SemanticSnapshot) ([4]int, error)
}

type freshSemanticObserver interface {
	ObserveSemanticsFresh(context.Context) (strategy.SemanticSnapshot, error)
}

func observeSemanticAfterAction(ctx context.Context, observer strategy.SemanticObserver) (strategy.SemanticSnapshot, error) {
	if fresh, ok := observer.(freshSemanticObserver); ok {
		return fresh.ObserveSemanticsFresh(ctx)
	}
	return observer.ObserveSemantics(ctx)
}

func withAgentSemanticSnapshot(ctx context.Context, snapshot strategy.SemanticSnapshot) context.Context {
	return context.WithValue(ctx, semanticSnapshotContextKey{}, snapshot)
}

func semanticSnapshotFromContext(ctx context.Context) (strategy.SemanticSnapshot, bool) {
	snapshot, ok := ctx.Value(semanticSnapshotContextKey{}).(strategy.SemanticSnapshot)
	if !ok || !freshSemanticSnapshot(snapshot, time.Now()) {
		return strategy.SemanticSnapshot{}, false
	}
	return snapshot, true
}

func freshSemanticSnapshot(snapshot strategy.SemanticSnapshot, now time.Time) bool {
	if snapshot.Truncated || len(snapshot.Elements) == 0 || strings.TrimSpace(snapshot.Source) == "" || snapshot.ObservedAt.IsZero() || snapshot.ObservedAt.After(now) {
		return false
	}
	if now.Sub(snapshot.ObservedAt) > agentSemanticSnapshotMaxAge {
		return false
	}
	return snapshot.FreshnessMS >= 0 && snapshot.FreshnessMS <= agentSemanticSnapshotMaxAge.Milliseconds()
}

func recordSemanticObservation(metrics *AgentStageMetrics, snapshot strategy.SemanticSnapshot, elapsed time.Duration) {
	metrics.SemanticObservationCalls++
	elapsedUS := elapsed.Microseconds()
	switch {
	case strings.Contains(snapshot.Source, "accessibility_event_channel"):
		metrics.SemanticEventChannelCalls++
		metrics.SemanticEventChannelObserveUS += elapsedUS
	case strings.Contains(snapshot.Source, "uiautomator_dump_compressed"):
		metrics.SemanticDumpFallbackCalls++
		metrics.SemanticUIAutomatorCompressedCalls++
		metrics.SemanticUIAutomatorCompressedObserveUS += elapsedUS
	case strings.Contains(snapshot.Source, "uiautomator_dump"):
		metrics.SemanticDumpFallbackCalls++
		metrics.SemanticUIAutomatorStandardCalls++
		metrics.SemanticUIAutomatorStandardObserveUS += elapsedUS
	default:
		metrics.SemanticOtherSourceCalls++
		metrics.SemanticOtherSourceObserveUS += elapsedUS
	}
	if snapshot.FreshnessMS > metrics.ObservationFreshnessMS {
		metrics.ObservationFreshnessMS = snapshot.FreshnessMS
	}
	if metrics.SemanticSource == "" {
		metrics.SemanticSource = snapshot.Source
	}
}

func recordAgentStateObservation(metrics *AgentStageMetrics, transport, path string, fields []string, state strategy.DeviceState, elapsed time.Duration, err error) {
	metrics.StateObservationReads++
	metrics.StateObservationMS += elapsed.Milliseconds()
	if metrics.StateObservationSource == "" {
		metrics.StateObservationSource = strings.TrimSpace(transport)
	} else if metrics.StateObservationSource != strings.TrimSpace(transport) {
		metrics.StateObservationSource = "mixed"
	}
	if metrics.StateObservationPath == "" {
		metrics.StateObservationPath = path
	} else if metrics.StateObservationPath != path {
		metrics.StateObservationPath = "mixed"
	}
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field != "" && !containsString(metrics.StateObservationFields, field) {
			metrics.StateObservationFields = append(metrics.StateObservationFields, field)
		}
	}
	status := "live"
	if err != nil {
		status = "unavailable"
	} else if len(state.Unavailable) > 0 {
		status = "partial"
	}
	if metrics.StateObservationStatus == "" || stateObservationStatusRank(status) > stateObservationStatusRank(metrics.StateObservationStatus) {
		metrics.StateObservationStatus = status
	}
}

func stateObservationStatusRank(status string) int {
	switch status {
	case "unavailable":
		return 3
	case "partial":
		return 2
	case "live":
		return 1
	default:
		return 0
	}
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
