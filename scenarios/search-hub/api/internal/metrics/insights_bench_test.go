package metrics_test

import (
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/vrooli/api-core/scheduletest"
	_ "modernc.org/sqlite"

	"search-hub/internal/metrics"
)

// Isolate the query rollup from provider cardinality. Mode and fan-out vary
// independently, and every 17th recorded query is degraded.
func BenchmarkInsightsWindow(b *testing.B) {
	for _, n := range []int{100, 10000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			db, err := sql.Open("sqlite", ":memory:")
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()
			db.SetMaxOpenConns(1)
			if _, err = db.Exec(metrics.Schema()); err != nil {
				b.Fatal(err)
			}
			_, err = db.Exec(`WITH RECURSIVE t(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM t WHERE i<?)
 INSERT INTO query_telemetry(query_hash,created_at,routing_mode,selected_provider_count,degraded,latency_ms,classifier_latency_ms,resolver_latency_ms,fanout_latency_ms,rerank_latency_ms)
 SELECT 'hashed','2026-12-10T00:00:00Z',CASE i%3 WHEN 0 THEN 'explicit_scoped' WHEN 1 THEN 'automatic' ELSE 'recovery' END,
 i%31,i%17=0,i%211,i%13,i%29,i%113,i%47 FROM t`, n)
			if err != nil {
				b.Fatal(err)
			}
			store := metrics.NewSQLiteStore(db, scheduletest.New(time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				got, err := store.Insights(b.Context(), 7)
				if err != nil || got.TotalQueries != int64(n) || got.DegradedQueries != int64(n/17) {
					b.Fatal(got, err)
				}
			}
		})
	}
}
