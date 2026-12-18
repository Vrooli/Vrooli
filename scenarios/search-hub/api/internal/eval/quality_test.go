package eval

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func qualityDatabase(t testing.TB) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO eval_suites(suite_id,provider_id,descriptor,created_at,updated_at)
 VALUES('primary','docs','{"suiteId":"primary","providerId":"docs"}','0','0')`)
	require.NoError(t, err)
	return db
}

// A fleet evaluation can append many federated results between direct runs.
// Exercise the full reader, including protobuf decoding and scope binding.
func BenchmarkQualityHistory(b *testing.B) {
	for _, count := range []int{0, 100, 2000} {
		b.Run(fmt.Sprintf("federated-%d", count), func(b *testing.B) {
			db := qualityDatabase(b)
			_, err := db.Exec(`INSERT INTO eval_runs(run_id,suite_id,created_at,result)
 VALUES('pass','primary','0','{"runId":"pass","suiteId":"primary","tier":"provider_direct"}')`)
			require.NoError(b, err)
			_, err = db.Exec(`WITH RECURSIVE history(i) AS (
 SELECT 1 WHERE ?>0 UNION ALL SELECT i+1 FROM history WHERE i<?)
 INSERT INTO eval_runs(run_id,suite_id,created_at,result)
 SELECT i,'primary','1',json_object('tier','federated','runId',CAST(i AS TEXT),'suiteId','primary','results',json_array(json_object('caseId',?))) FROM history`, count, count, strings.Repeat("x", 4096))
			require.NoError(b, err)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				got, err := ReadProviderQuality(b.Context(), db, []string{"docs"})
				if err != nil || len(got["docs"]) != 1 || len(got["docs"][0].Runs) != 1 || got["docs"][0].Runs[0].GetRunId() != "pass" {
					b.Fatalf("direct history lost: %v %v", got, err)
				}
			}
		})
	}
}

func TestDirectHistoryUpgrade(t *testing.T) {
	db := qualityDatabase(t)
	_, err := db.Exec(`DROP INDEX idx_eval_runs_direct_history;
 INSERT INTO eval_runs(run_id,suite_id,created_at,result) VALUES
 ('direct','primary','0','{"runId":"direct","suiteId":"primary","tier":"provider_direct"}'),
 ('other','primary','1','{"tier":"federated"}'),
 ('damaged','primary','2','{');`)
	require.NoError(t, err)
	for range 2 {
		_, err = db.Exec(Schema())
		require.NoError(t, err)
	}
	got, err := ReadProviderQuality(t.Context(), db, []string{"docs"})
	require.NoError(t, err)
	require.NotContains(t, got, "docs", "migration must retain unreadable evidence")
	_, err = db.Exec("DELETE FROM eval_runs WHERE run_id='damaged'")
	require.NoError(t, err)
	got, err = ReadProviderQuality(t.Context(), db, []string{"docs"})
	require.NoError(t, err)
	require.Len(t, got["docs"], 1)
	require.Len(t, got["docs"][0].Runs, 1)
	require.Equal(t, "direct", got["docs"][0].Runs[0].RunId)
	rows, err := db.Query("EXPLAIN QUERY PLAN "+providerQualitySQL, `["docs"]`)
	require.NoError(t, err)
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		require.NoError(t, rows.Scan(&id, &parent, &unused, &detail))
		plan = append(plan, detail)
	}
	require.NoError(t, rows.Err())
	require.Contains(t, strings.Join(plan, " "), "idx_eval_runs_direct_history")
}

func BenchmarkQualityInsert(b *testing.B) {
	for _, tier := range []string{"federated", "provider_direct"} {
		for _, indexed := range []bool{false, true} {
			b.Run(fmt.Sprintf("%s/index-%t", tier, indexed), func(b *testing.B) {
				db := qualityDatabase(b)
				if !indexed {
					_, err := db.Exec("DROP INDEX idx_eval_runs_direct_history")
					require.NoError(b, err)
				}
				stmt, err := db.Prepare(`INSERT INTO eval_runs(run_id,suite_id,created_at,result) VALUES(?,'primary','0',?)`)
				require.NoError(b, err)
				defer stmt.Close()
				payload := fmt.Sprintf(`{"tier":"%s","results":[{"caseId":"%s"}]}`, tier, strings.Repeat("x", 4096))
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if _, err := stmt.Exec(i, payload); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
