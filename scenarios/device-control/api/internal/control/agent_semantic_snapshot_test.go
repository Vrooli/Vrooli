package control

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func TestFreshSemanticSnapshotRequiresSourceAndCurrentUsableTree(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	base := strategy.SemanticSnapshot{Source: "accessibility_event_channel", ObservedAt: now, Elements: []strategy.SemanticElement{{Text: "Settings"}}}
	require.True(t, freshSemanticSnapshot(base, now))

	for _, tc := range []struct {
		name   string
		change func(*strategy.SemanticSnapshot)
	}{
		{name: "missing source", change: func(s *strategy.SemanticSnapshot) { s.Source = "" }},
		{name: "missing timestamp", change: func(s *strategy.SemanticSnapshot) { s.ObservedAt = time.Time{} }},
		{name: "stale timestamp", change: func(s *strategy.SemanticSnapshot) {
			s.ObservedAt = now.Add(-agentSemanticSnapshotMaxAge - time.Nanosecond)
		}},
		{name: "future timestamp", change: func(s *strategy.SemanticSnapshot) { s.ObservedAt = now.Add(time.Nanosecond) }},
		{name: "stale producer receipt", change: func(s *strategy.SemanticSnapshot) { s.FreshnessMS = agentSemanticSnapshotMaxAge.Milliseconds() + 1 }},
		{name: "truncated tree", change: func(s *strategy.SemanticSnapshot) { s.Truncated = true }},
		{name: "empty tree", change: func(s *strategy.SemanticSnapshot) { s.Elements = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := base
			tc.change(&snapshot)
			require.False(t, freshSemanticSnapshot(snapshot, now))
		})
	}
}

func TestRecordSemanticObservationSeparatesActualTransportSources(t *testing.T) {
	metrics := AgentStageMetrics{}
	for _, observation := range []struct {
		source  string
		elapsed time.Duration
	}{
		{source: "uiautomator_dump", elapsed: 11 * time.Millisecond},
		{source: "uiautomator_dump_compressed", elapsed: 17 * time.Millisecond},
		{source: "accessibility_event_channel", elapsed: 23 * time.Millisecond},
		{source: "custom_snapshot", elapsed: 29 * time.Millisecond},
	} {
		recordSemanticObservation(&metrics, strategy.SemanticSnapshot{Source: observation.source}, observation.elapsed)
	}
	require.Equal(t, 4, metrics.SemanticObservationCalls)
	require.Equal(t, 1, metrics.SemanticEventChannelCalls)
	require.Equal(t, 2, metrics.SemanticDumpFallbackCalls)
	require.Equal(t, 1, metrics.SemanticUIAutomatorStandardCalls)
	require.Equal(t, 1, metrics.SemanticUIAutomatorCompressedCalls)
	require.Equal(t, 1, metrics.SemanticOtherSourceCalls)
	require.EqualValues(t, 23_000, metrics.SemanticEventChannelObserveUS)
	require.EqualValues(t, 11_000, metrics.SemanticUIAutomatorStandardObserveUS)
	require.EqualValues(t, 17_000, metrics.SemanticUIAutomatorCompressedObserveUS)
	require.EqualValues(t, 29_000, metrics.SemanticOtherSourceObserveUS)
}
