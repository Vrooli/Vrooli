package insights

import (
	metricsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/metrics"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseWindowPreservesDayCompatibility(t *testing.T) {
	got, err := parseWindow("7")
	require.NoError(t, err)
	require.Equal(t, int32(7), got)

	got, err = parseWindow("0")
	require.NoError(t, err)
	require.Zero(t, got)
}

func TestParseWindowAcceptsSubDayDurations(t *testing.T) {
	got, err := parseWindow("15m")
	require.NoError(t, err)
	require.Zero(t, got)

	got, err = parseWindow("2h")
	require.NoError(t, err)
	require.Zero(t, got)
}

func TestParseWindowRejectsThinOrInvalidDurationSyntax(t *testing.T) {
	_, err := parseWindow("30s")
	require.Error(t, err)
	_, err = parseWindow("yesterday")
	require.Error(t, err)
}

func TestEmbeddingReportExposesLossAndIncompleteProfiles(t *testing.T) {
	report := (&handlers{}).embeddingsReport(nil, &metricsv1.EmbeddingTelemetryResponse{Truncated: true, ObserverDroppedTotal: 4, ObserverWriteFailures: 2, Profiles: []*metricsv1.EmbeddingTelemetryProfile{{DurationP95Us: 123}}})
	require.Contains(t, report.Summary[1], "4 observations dropped and 2 writes failed")
	require.Contains(t, report.Summary[2], "truncated")
	require.Contains(t, report.Results[0], "p95 123 µs (partial)")
}

func TestRoutingBucketReportSeparatesSparseSamples(t *testing.T) {
	require.Empty(t, renderRoutingBuckets(nil))
	lines := renderRoutingBuckets([]*metricsv1.RoutingBucket{
		{RoutingMode: "automatic", FanoutBucket: "2-6", Queries: 20, ZeroResultQueries: 10, DegradedQueries: 4, SampleSufficient: true, LatencyP50Ms: 100, LatencyP95Ms: 190},
		{RoutingMode: "recovery", FanoutBucket: "1", Queries: 1},
	})
	require.Contains(t, lines[0], "automatic · fan-out 2-6 · 20 queries, 10 empty, 4 degraded")
	require.Contains(t, lines[0], "p50 100 ms, p95 190 ms")
	require.Contains(t, lines[1], "recovery")
	require.NotContains(t, lines[1], "p95")
	provider := renderUtilization([]*metricsv1.ProviderUtilization{{ProviderId: "example", TimesRouted: 1}}, 10)
	require.NotContains(t, provider[0], "p95")
}
