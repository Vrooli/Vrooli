package metrics

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

type providerQueryCounter struct {
	*sql.DB
	queries int
}

func (c *providerQueryCounter) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	c.queries++
	return c.DB.QueryContext(ctx, q, args...)
}

func (c *providerQueryCounter) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	c.queries++
	return c.DB.QueryRowContext(ctx, q, args...)
}

func providerFixture(t testing.TB, providers, samples int) *providerQueryCounter {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	_, err = db.Exec(`WITH RECURSIVE ids(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM ids WHERE n < ?)
 INSERT INTO query_telemetry(id,query_hash,created_at) SELECT n,'test','2026-01-01T00:00:00Z' FROM ids`, samples)
	require.NoError(t, err)
	_, err = db.Exec(`WITH RECURSIVE providers(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM providers WHERE n < ?)
 INSERT INTO query_telemetry_provider(query_id,provider_id,hit_count,latency_ms,degraded,degrade_reason,reranker_leg)
 SELECT id,printf('provider-%03d',n),n,?+1-id,id<=5,
 CASE id WHEN 1 THEN 'timeout' WHEN 2 THEN 'error' WHEN 3 THEN 'query_cancelled' WHEN 4 THEN 'error' ELSE '' END,
 printf('leg-%d',id) FROM query_telemetry CROSS JOIN providers`, providers, samples)
	require.NoError(t, err)
	return &providerQueryCounter{DB: db}
}

func BenchmarkProviderUsage(b *testing.B) {
	for _, tc := range []struct {
		name string
		p, n int
	}{{"wide", 100, 20}, {"deep", 10, 1000}} {
		b.Run(tc.name, func(b *testing.B) {
			db := providerFixture(b, tc.p, tc.n)
			s := insightReader{db: db}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				usage, err := s.providerUsage(context.Background(), telemetryFilter{})
				if err != nil || len(usage) != tc.p {
					b.Fatal(err, len(usage))
				}
			}
			b.ReportMetric(float64(db.queries)/float64(b.N), "queries/op")
		})
	}
}

func TestProviderUsageConstantQueries(t *testing.T) {
	db := providerFixture(t, 100, 21)
	s := insightReader{db: db}
	usage, err := s.providerUsage(context.Background(), telemetryFilter{})
	require.NoError(t, err)
	require.Equal(t, 2, db.queries)
	require.Len(t, usage, 100)
	require.Equal(t, ProviderUsage{
		ProviderID: "provider-001", TimesRouted: 21, TotalHits: 21, LatencyP50Ms: 11, LatencyP95Ms: 20,
		ActiveRerankerLeg: "leg-21", DegradedCount: 4, DegradationRate: 4.0 / 21,
		DegradationReasons: []ProviderDegradationReason{{Reason: "error", Count: 2}, {Reason: "timeout", Count: 1}},
	}, usage[0])
	require.Equal(t, "provider-100", usage[99].ProviderID)
	require.Equal(t, int64(2100), usage[99].TotalHits)
}

func TestProviderUsageWindowLatestEmptyLeg(t *testing.T) {
	db := providerFixture(t, 1, 10)
	_, err := db.Exec(`UPDATE query_telemetry SET created_at='2026-01-02T00:00:00Z' WHERE id=2;
 UPDATE query_telemetry_provider SET reranker_leg='' WHERE query_id=10`)
	require.NoError(t, err)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	filter := (&sqliteStore{}).rangeFilter(start, start.AddDate(0, 0, 1))
	reader := insightReader{db: db}
	usage, err := reader.providerUsage(context.Background(), filter)
	require.NoError(t, err)
	require.Equal(t, 2, db.queries)
	require.Len(t, usage, 1)
	require.Empty(t, usage[0].ActiveRerankerLeg)
	require.Equal(t, int64(9), usage[0].TimesRouted)
	require.Zero(t, usage[0].LatencyP95Ms)
	require.Equal(t, []ProviderDegradationReason{{Reason: "error", Count: 1}, {Reason: "timeout", Count: 1}}, usage[0].DegradationReasons)
}
