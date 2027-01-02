package metrics_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	apidb "github.com/vrooli/api-core/database"

	localdb "search-hub/internal/database"
	"search-hub/internal/metrics"

	db "github.com/vrooli/api-core/databasetest"

	"github.com/vrooli/api-core/scheduletest"
)

// newStore returns a SQLite-backed metrics Store with the production schema
// applied — the canonical compose pattern (db.NewSQLite + apidb.EnsureSchemas
// over system + metrics), so tests exercise the same shape main.go ships.
func newStore(t *testing.T) (metrics.Store, *scheduletest.FakeClock) {
	t.Helper()
	d := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), d,
		apidb.SchemaProviderFunc(localdb.SystemSchema),
		apidb.SchemaProviderFunc(metrics.Schema),
	))
	clk := scheduletest.New(time.Date(2026, 6, 3, 12, 0, 0, 0, time.UTC))
	return metrics.NewSQLiteStore(d, clk), clk
}

func TestInsightsEmpty(t *testing.T) {
	store, _ := newStore(t)
	got, err := store.Insights(context.Background(), 0)
	require.NoError(t, err)
	require.Equal(t, int64(0), got.TotalQueries)
	require.Equal(t, int64(0), got.LatencyP50Ms)
	require.Empty(t, got.ProviderUsage)
}

func TestInsightsExcludesLegacyUnscopedResolverCacheSamples(t *testing.T) {
	d := db.NewSQLite(t)
	ctx := context.Background()
	require.NoError(t, apidb.EnsureSchemas(ctx, d,
		apidb.SchemaProviderFunc(localdb.SystemSchema),
		apidb.SchemaProviderFunc(metrics.Schema),
	))
	clock := scheduletest.New(time.Date(2026, 6, 3, 12, 0, 0, 0, time.UTC))
	store := metrics.NewSQLiteStore(d, clock)

	_, err := d.ExecContext(ctx, `INSERT INTO query_telemetry (query_hash, created_at, resolver_cache_hits, resolver_cache_misses) VALUES ('legacy', ?, 100, 100)`, clock.Now().UTC().Format(time.RFC3339Nano))
	require.NoError(t, err)
	require.NoError(t, store.Record(ctx, metrics.Sample{QueryHash: "current", ResolverCacheHits: 2, ResolverCacheMisses: 1}))

	got, err := store.Insights(ctx, 0)
	require.NoError(t, err)
	require.Equal(t, int64(2), got.ResolverCacheHits)
	require.Equal(t, int64(1), got.ResolverCacheMisses)
	require.InDelta(t, 2.0/3.0, got.ResolverCacheHitRate, 1e-9)
}

// TestRecordAndAggregate [REQ:REQ-P1-004]
func TestRecordAndAggregate(t *testing.T) {
	store, _ := newStore(t)
	ctx := context.Background()

	// Three queries: one zero-result+degraded, two with hits (one reranked).
	require.NoError(t, store.Record(ctx, metrics.Sample{
		QueryHash:   "h1",
		RoutedTypes: []string{"command"},
		ProviderResults: map[string]metrics.ProviderResult{
			"cli-health.commands": {LatencyMs: 100, Degraded: true, DegradeReason: "timeout"},
		},
		ResultCount: 0,
		Degraded:    true,
		LatencyMs:   100,
	}))
	require.NoError(t, store.Record(ctx, metrics.Sample{
		QueryHash:   "h2",
		RoutedTypes: []string{"command", "record"},
		ProviderResults: map[string]metrics.ProviderResult{
			"cli-health.commands":   {HitCount: 3, LatencyMs: 200},
			"swarm-manager.records": {HitCount: 2, LatencyMs: 500},
		},
		ResultCount:           5,
		Reranked:              true,
		RerankerLeg:           "cross-encoder:bge",
		AutoRoutedExternal:    true,
		LatencyMs:             200,
		RoutingMode:           "automatic",
		EligibleProviderCount: 12,
		SelectedProviderCount: 7,
		WithheldExternalCount: 1,
		QueuedProviderCount:   1,
		ClassifierLatencyMs:   10,
		ResolverLatencyMs:     5,
		ResolverCacheHits:     2,
		ResolverCacheMisses:   1,
		FanoutLatencyMs:       150,
		RerankLatencyMs:       35,
		RerankCandidateCount:  5,
	}))
	require.NoError(t, store.Record(ctx, metrics.Sample{
		QueryHash:   "h3",
		RoutedTypes: []string{"command"},
		ProviderResults: map[string]metrics.ProviderResult{
			"cli-health.commands": {HitCount: 1, LatencyMs: 300},
		},
		ResultCount: 1,
		Escalated:   true,
		LatencyMs:   300,
	}))

	got, err := store.Insights(ctx, 0)
	require.NoError(t, err)
	require.Equal(t, int64(3), got.TotalQueries)
	require.Equal(t, int64(1), got.ZeroResultQueries)
	require.Equal(t, int64(1), got.DegradedQueries)
	require.Equal(t, int64(1), got.RerankedQueries)
	require.Equal(t, int64(1), got.AutoRoutedExternalQueries)
	require.Equal(t, int64(1), got.EscalatedQueries)
	require.Equal(t, int64(2), got.ResolverCacheHits)
	require.Equal(t, int64(1), got.ResolverCacheMisses)
	require.InDelta(t, 2.0/3.0, got.ResolverCacheHitRate, 1e-9)

	// Nearest-rank over [100,200,300]: p50 → idx ceil(1.5)-1=1 → 200; p95 → idx 2 → 300.
	require.Equal(t, int64(0), got.LatencyP50Ms)
	require.Equal(t, int64(0), got.LatencyP95Ms)

	// Provider usage: cli-health routed 3× with 4 hits; swarm-manager routed 1× with 2 hits.
	usage := map[string]metrics.ProviderUsage{}
	for _, u := range got.ProviderUsage {
		usage[u.ProviderID] = u
	}
	require.Equal(t, int64(3), usage["cli-health.commands"].TimesRouted)
	require.Equal(t, int64(4), usage["cli-health.commands"].TotalHits)
	require.Equal(t, int64(0), usage["cli-health.commands"].LatencyP50Ms)
	require.Equal(t, int64(0), usage["cli-health.commands"].LatencyP95Ms)
	require.Equal(t, int64(1), usage["cli-health.commands"].DegradedCount)
	require.InDelta(t, 1.0/3.0, usage["cli-health.commands"].DegradationRate, 1e-9)
	require.Equal(t, []metrics.ProviderDegradationReason{{Reason: "timeout", Count: 1}}, usage["cli-health.commands"].DegradationReasons)
	require.Equal(t, int64(1), usage["swarm-manager.records"].TimesRouted)
	require.Equal(t, int64(2), usage["swarm-manager.records"].TotalHits)
	require.Equal(t, int64(0), usage["swarm-manager.records"].LatencyP95Ms)
	require.Equal(t, "cross-encoder:bge", usage["swarm-manager.records"].ActiveRerankerLeg)

	// The routing bucket is the fleet-scale view: mode + fan-out range with
	// stage latency, not raw query text or an unbounded fan-out cardinality.
	require.Len(t, got.RoutingBuckets, 2)
	byMode := map[string]metrics.RoutingBucket{}
	for _, bucket := range got.RoutingBuckets {
		byMode[bucket.RoutingMode] = bucket
	}
	auto := byMode["automatic"]
	require.Equal(t, "7-12", auto.FanoutBucket)
	require.Equal(t, int64(1), auto.Queries)
	require.Zero(t, auto.LatencyP95Ms, "one observation is below the per-bucket threshold")
	require.Zero(t, auto.ClassifierP95Ms)
	require.Zero(t, auto.FanoutP95Ms)
}

func TestRerankerFallbackLegAndDegradationPersistToInsights(t *testing.T) {
	store, _ := newStore(t)
	ctx := context.Background()
	require.NoError(t, store.Record(ctx, metrics.Sample{
		QueryHash: "cpu-query-hash",
		ProviderResults: map[string]metrics.ProviderResult{
			"cli-health.commands": {HitCount: 2, LatencyMs: 12},
		},
		ResultCount:           2,
		Degraded:              true,
		Reranked:              true,
		RerankerLeg:           "llm:test",
		ResponseDegradeReason: "reranker_degraded_to_llm",
		LatencyMs:             18,
		RerankLatencyMs:       1,
		RerankCandidateCount:  2,
	}))

	insights, err := store.Insights(ctx, 0)
	require.NoError(t, err)
	require.Equal(t, int64(1), insights.TotalQueries)
	require.Equal(t, int64(1), insights.DegradedQueries)
	require.Equal(t, int64(1), insights.RerankedQueries)
	require.Len(t, insights.ProviderUsage, 1)
	require.Equal(t, "llm:test", insights.ProviderUsage[0].ActiveRerankerLeg)
}

func TestSharedSubstrateDegradationIsNotChargedToProviders(t *testing.T) {
	store, _ := newStore(t)
	ctx := context.Background()
	require.NoError(t, store.Record(ctx, metrics.Sample{
		QueryHash: "substrate",
		ProviderResults: map[string]metrics.ProviderResult{
			"provider.cross-encoder": {Degraded: true, DegradeReason: "reranker_down"},
			"provider.corpus":        {Degraded: true, DegradeReason: "timeout"},
		},
		Degraded:  true,
		LatencyMs: 100,
	}))

	got, err := store.Insights(ctx, 0)
	require.NoError(t, err)
	usage := map[string]metrics.ProviderUsage{}
	for _, item := range got.ProviderUsage {
		usage[item.ProviderID] = item
	}
	require.Zero(t, usage["provider.cross-encoder"].DegradedCount)
	require.Empty(t, usage["provider.cross-encoder"].DegradationReasons)
	require.Equal(t, int64(1), usage["provider.corpus"].DegradedCount)
	require.Equal(t, []metrics.ProviderDegradationReason{{Reason: "timeout", Count: 1}}, usage["provider.corpus"].DegradationReasons)
	require.Equal(t, int64(1), got.SubstrateDegradedLegs)
	require.Equal(t, []metrics.ProviderDegradationReason{{Reason: "reranker_down", Count: 1}}, got.SubstrateDegradationReasons)
}

func TestSelectionSubstrateDegradationUsesCurrentVocabulary(t *testing.T) {
	store, _ := newStore(t)
	require.NoError(t, store.Record(context.Background(), metrics.Sample{
		QueryHash:             "selection-substrate",
		ResponseDegradeReason: "reranker_down,zero_result",
		Degraded:              true,
	}))

	got, err := store.Insights(context.Background(), 0)
	require.NoError(t, err)
	require.Equal(t, []metrics.ProviderDegradationReason{{Reason: "reranker_down", Count: 1}}, got.SubstrateDegradationReasons)
	for _, reason := range got.SubstrateDegradationReasons {
		require.NotEqual(t, "reranker_absent", reason.Reason)
	}
}

func TestInsightsWindowFiltersOldRows(t *testing.T) {
	store, clk := newStore(t)
	ctx := context.Background()

	// An old query (10 days ago) and a recent one (now).
	clk.SetNow(time.Date(2026, 5, 24, 12, 0, 0, 0, time.UTC))
	require.NoError(t, store.Record(ctx, metrics.Sample{
		QueryHash: "old",
		ProviderResults: map[string]metrics.ProviderResult{
			"cli-health.commands": {HitCount: 1, LatencyMs: 50},
		},
		ResultCount: 1,
		LatencyMs:   50,
	}))
	clk.SetNow(time.Date(2026, 6, 3, 12, 0, 0, 0, time.UTC))
	require.NoError(t, store.Record(ctx, metrics.Sample{
		QueryHash: "new",
		ProviderResults: map[string]metrics.ProviderResult{
			"ui-health.surfaces": {HitCount: 2, LatencyMs: 150},
		},
		ResultCount: 2,
		LatencyMs:   150,
	}))

	// 7-day window excludes the 10-day-old row.
	got, err := store.Insights(ctx, 7)
	require.NoError(t, err)
	require.Equal(t, int64(1), got.TotalQueries)
	require.Len(t, got.ProviderUsage, 1)
	require.Equal(t, "ui-health.surfaces", got.ProviderUsage[0].ProviderID)

	// All-time sees both.
	all, err := store.Insights(ctx, 0)
	require.NoError(t, err)
	require.Equal(t, int64(2), all.TotalQueries)
	require.Len(t, all.ProviderUsage, 2)
}

func TestInsightsRangeFiltersExactWindow(t *testing.T) {
	store, clk := newStore(t)
	ctx := context.Background()

	clk.SetNow(time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC))
	require.NoError(t, store.Record(ctx, metrics.Sample{
		QueryHash: "before",
		ProviderResults: map[string]metrics.ProviderResult{
			"slow.provider": {LatencyMs: 100, Degraded: true, DegradeReason: "timeout"},
		},
		ResultCount: 0,
		Degraded:    true,
		LatencyMs:   100,
	}))
	clk.SetNow(time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC))
	require.NoError(t, store.Record(ctx, metrics.Sample{
		QueryHash: "inside",
		ProviderResults: map[string]metrics.ProviderResult{
			"slow.provider": {LatencyMs: 400, Degraded: true, DegradeReason: "timeout"},
		},
		ResultCount: 1,
		Degraded:    true,
		LatencyMs:   400,
	}))
	clk.SetNow(time.Date(2026, 6, 30, 12, 0, 0, 0, time.UTC))
	require.NoError(t, store.Record(ctx, metrics.Sample{
		QueryHash: "after",
		ProviderResults: map[string]metrics.ProviderResult{
			"slow.provider": {LatencyMs: 900},
		},
		ResultCount: 1,
		LatencyMs:   900,
	}))

	got, err := store.InsightsRange(ctx,
		time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 6, 20, 0, 0, 0, 0, time.UTC),
	)
	require.NoError(t, err)
	require.Equal(t, int64(1), got.TotalQueries)
	require.Equal(t, int64(0), got.LatencyP95Ms)
	require.Len(t, got.ProviderUsage, 1)
	require.Equal(t, int64(1), got.ProviderUsage[0].DegradedCount)
	require.Equal(t, []metrics.ProviderDegradationReason{{Reason: "timeout", Count: 1}}, got.ProviderUsage[0].DegradationReasons)
}

// TestLatencyPercentilesBecomeStableAtMinimumSampleCount [REQ:REQ-P1-004]
func TestLatencyPercentilesBecomeStableAtMinimumSampleCount(t *testing.T) {
	store, clk := newStore(t)
	ctx := context.Background()
	for i := 0; i < int(metrics.MinimumStableSamples); i++ {
		require.NoError(t, store.Record(ctx, metrics.Sample{
			QueryHash: fmt.Sprintf("stable-%d", i),
			ProviderResults: map[string]metrics.ProviderResult{
				"stable.provider": {HitCount: 1, LatencyMs: int64(100 + i*10)},
			},
			ResultCount: 1,
			LatencyMs:   int64(100 + i*10),
		}))
		clk.Advance(time.Second)
	}

	got, err := store.Insights(ctx, 0)
	require.NoError(t, err)
	require.True(t, got.SampleSufficient)
	require.Equal(t, metrics.MinimumStableSamples, got.SampleCount)
	require.Equal(t, int64(140), got.LatencyP50Ms)
	require.Equal(t, int64(190), got.LatencyP95Ms)
	require.Equal(t, metrics.MinimumStableSamples, got.RecentSampleCount)
	require.Equal(t, int64(140), got.RecentLatencyP50Ms)
	require.Equal(t, int64(190), got.RecentLatencyP95Ms)
	require.Equal(t, int64(140), got.ProviderUsage[0].LatencyP50Ms)
	require.Equal(t, int64(190), got.ProviderUsage[0].LatencyP95Ms)
}

func TestMigrateAddsProviderTelemetryColumns(t *testing.T) {
	d := db.NewSQLite(t)
	ctx := context.Background()
	require.NoError(t, apidb.EnsureSchemas(ctx, d,
		apidb.SchemaProviderFunc(localdb.SystemSchema),
		apidb.SchemaProviderFunc(func() string {
			return `
CREATE TABLE IF NOT EXISTS query_telemetry (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  query_hash TEXT NOT NULL,
  routed_types TEXT NOT NULL DEFAULT '',
  result_count INTEGER NOT NULL DEFAULT 0,
  zero_result INTEGER NOT NULL DEFAULT 0,
  degraded INTEGER NOT NULL DEFAULT 0,
  reranked INTEGER NOT NULL DEFAULT 0,
  auto_routed_external INTEGER NOT NULL DEFAULT 0,
  escalated INTEGER NOT NULL DEFAULT 0,
  latency_ms INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS query_telemetry_provider (
  query_id INTEGER NOT NULL REFERENCES query_telemetry(id) ON DELETE CASCADE,
  provider_id TEXT NOT NULL,
  hit_count INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (query_id, provider_id)
);`
		}),
	))

	require.NoError(t, metrics.Migrate(ctx, d))
	require.NoError(t, metrics.Migrate(ctx, d), "migration is idempotent")
	require.NoError(t, apidb.EnsureSchemas(ctx, d,
		apidb.SchemaProviderFunc(localdb.SystemSchema),
		apidb.SchemaProviderFunc(metrics.Schema),
	))
}

func TestCapacityAndCancellationAttributedToRouter(t *testing.T) {
	store, _ := newStore(t)
	ctx := t.Context()
	require.NoError(t, store.Record(ctx, metrics.Sample{
		QueryHash:             "capacity",
		ResponseDegradeReason: "reranker_capacity_exhausted,reranker_capacity_exhausted,routing_index_capacity_exhausted",
		ProviderResults: map[string]metrics.ProviderResult{
			"waiting": {Degraded: true, DegradeReason: "provider_queue_deadline_exhausted"},
			"stopped": {Degraded: true, DegradeReason: "query_cancelled"},
			"owner":   {Degraded: true, DegradeReason: "timeout"},
		}, Degraded: true,
	}))
	got, err := store.Insights(ctx, 1)
	require.NoError(t, err)
	require.Len(t, got.ProviderUsage, 3)
	for _, owner := range got.ProviderUsage {
		if owner.ProviderID == "owner" {
			require.EqualValues(t, 1, owner.DegradedCount)
		} else {
			require.Zero(t, owner.DegradedCount)
		}
	}
	require.EqualValues(t, 4, got.SubstrateDegradedLegs)
	require.Len(t, got.SubstrateDegradationReasons, 4)
}

// TestRecordRollsBackIncompleteProviderSet [REQ:REQ-P1-003]
func TestRecordRollsBackIncompleteProviderSet(t *testing.T) {
	ctx := t.Context()
	d := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(ctx, d, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(metrics.Schema)))
	store := metrics.NewSQLiteStore(d, scheduletest.New(time.Unix(100, 0)))
	_, err := d.ExecContext(ctx, `CREATE TRIGGER reject_second BEFORE INSERT ON query_telemetry_provider
 WHEN EXISTS (SELECT 1 FROM query_telemetry_provider WHERE query_id=NEW.query_id)
 BEGIN SELECT RAISE(ABORT,'second observation rejected'); END`)
	require.NoError(t, err)
	sample := metrics.Sample{QueryHash: "hashed", RoutingMode: "automatic", SelectedProviderCount: 2, ProviderResults: map[string]metrics.ProviderResult{"first": {}, "second": {}}}
	require.ErrorContains(t, store.Record(ctx, sample), "second observation rejected")
	var queries, providers int
	require.NoError(t, d.QueryRowContext(ctx, "SELECT (SELECT COUNT(*) FROM query_telemetry),(SELECT COUNT(*) FROM query_telemetry_provider)").Scan(&queries, &providers))
	require.Zero(t, queries)
	require.Zero(t, providers)
	_, err = d.ExecContext(ctx, "DROP TRIGGER reject_second")
	require.NoError(t, err)
	require.NoError(t, store.Record(ctx, sample))
	got, err := store.Insights(ctx, 0)
	require.NoError(t, err)
	require.EqualValues(t, 1, got.TotalQueries)
	require.Len(t, got.ProviderUsage, 2)
}

// TestRoutingBucketsSeparateZeroAndRejectUnboundedLabels [REQ:REQ-P1-004]
func TestRoutingBucketsSeparateZeroAndRejectUnboundedLabels(t *testing.T) {
	ctx := t.Context()
	d := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(ctx, d, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(metrics.Schema)))
	store := metrics.NewSQLiteStore(d, scheduletest.New(time.Unix(100, 0)))
	for _, mode := range []string{"automatic", "automatic_fallback", "explicit_scoped", "explicit_all", "background_evaluation", "routing_evaluation", "recovery", "private query\x00tail"} {
		for n := 0; n <= 1; n++ {
			require.NoError(t, store.Record(ctx, metrics.Sample{RoutingMode: mode, SelectedProviderCount: n}))
		}
	}
	var leaked int
	require.NoError(t, d.QueryRowContext(ctx, "SELECT count(*) FROM query_telemetry WHERE routing_mode LIKE 'private%'").Scan(&leaked))
	require.Zero(t, leaked)
	_, err := d.ExecContext(ctx, "INSERT INTO query_telemetry(query_hash,routing_mode,created_at) VALUES ('legacy','legacy arbitrary','1970-01-01T00:01:40Z')")
	require.NoError(t, err)
	got, err := store.Insights(ctx, 0)
	require.NoError(t, err)
	require.Len(t, got.RoutingBuckets, 16)
	for _, bucket := range got.RoutingBuckets {
		require.Contains(t, []string{"0", "1"}, bucket.FanoutBucket)
		if bucket.RoutingMode == "unknown" && bucket.FanoutBucket == "0" {
			require.EqualValues(t, 2, bucket.Queries)
		} else {
			require.EqualValues(t, 1, bucket.Queries)
		}
	}
}

func TestInsightsFractionalWindowAndRecentOrder(t *testing.T) {
	store, clock := newStore(t)
	start := clock.Now()
	for i := 0; i <= 11; i++ {
		clock.SetNow(start.Add(time.Duration(i) * time.Nanosecond))
		sample := metrics.Sample{LatencyMs: int64(100 - i), RoutingMode: "automatic", SelectedProviderCount: 1, RerankerLeg: fmt.Sprint(i), ProviderResults: map[string]metrics.ProviderResult{"one": {HitCount: 1}}}
		require.NoError(t, store.Record(t.Context(), sample))
	}
	got, err := store.InsightsRange(t.Context(), start, start.Add(11*time.Nanosecond))
	require.NoError(t, err)
	require.EqualValues(t, 11, got.TotalQueries)
	require.Len(t, got.RoutingBuckets, 1)
	require.EqualValues(t, 11, got.RoutingBuckets[0].Queries)
	require.EqualValues(t, 100, got.LatencyP95Ms)
	require.EqualValues(t, 99, got.RecentLatencyP95Ms)
	require.EqualValues(t, 11, got.ProviderUsage[0].TimesRouted)
	require.Equal(t, "10", got.ProviderUsage[0].ActiveRerankerLeg)
}
