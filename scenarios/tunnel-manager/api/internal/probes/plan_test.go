package probes

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/scheduletest"
)

// newestByRanking says what the newest probes are by reading all of them.
const newestByRanking = `SELECT id FROM (SELECT id, subdomain, kind, ROW_NUMBER() OVER (
	PARTITION BY subdomain, kind ORDER BY created_at DESC, id DESC) AS n FROM probes) WHERE n = 1 ORDER BY subdomain, kind`

func history(t *testing.T) (*sql.DB, *sqliteRepository) {
	t.Helper()
	db := databasetest.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), db, apidb.SchemaProviderFunc(Schema)))
	return db, &sqliteRepository{db: db, clock: scheduletest.New(time.Now())}
}

func ids(t *testing.T, db *sql.DB, query string, args ...any) []string {
	t.Helper()
	rows, err := db.Query(query, args...)
	require.NoError(t, err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		cells := make([]any, len(must(rows.Columns())))
		var id string
		cells[0] = &id
		for i := 1; i < len(cells); i++ {
			cells[i] = new(any)
		}
		require.NoError(t, rows.Scan(cells...))
		out = append(out, id)
	}
	require.NoError(t, rows.Err())
	return out
}

func must(columns []string, err error) []string {
	if err != nil {
		panic(err)
	}
	return columns
}

func TestTheNewestProbesAreThoseARankingFinds(t *testing.T) {
	db, repo := history(t)
	require.Empty(t, ids(t, db, latestPerRouteKindSQL), "no history yet")
	random := rand.New(rand.NewSource(1))
	start := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	for i := range 3000 {
		sub := []string{"", "a", "a-b", "a.b", "B", "zz", "gone"}[random.Intn(7)]
		kind := []ProbeKind{ProbeKindInternal, ProbeKindExternal, "older kind"}[random.Intn(3)]
		if sub == "zz" {
			kind = ProbeKindExternal
		}
		// Few moments, so that many probes share the newest one.
		_, err := repo.PersistWithoutPrune(context.Background(), ProbeResult{ID: fmt.Sprintf("%08x", random.Uint32()), Subdomain: sub, Kind: kind,
			Status: ProbeStatusUp, CreatedAt: start.Add(time.Duration(random.Intn(40)) * 500 * time.Millisecond), StatusCode: i})
		require.NoError(t, err)
	}
	want := ids(t, db, newestByRanking)
	require.Len(t, want, 6*3+1)
	require.Equal(t, want, ids(t, db, latestPerRouteKindSQL))

	cutoff := start.Add(7 * time.Second)
	left := ids(t, db, "SELECT id FROM probes WHERE created_at >= ? ORDER BY id", cutoff.Format(probeTimeFormat))
	require.NoError(t, repo.PruneBefore(context.Background(), cutoff))
	require.Equal(t, left, ids(t, db, "SELECT id FROM probes ORDER BY id"))
}

// The history grows by millions, and one reading of all of it holds the only
// connection for many seconds.
func TestNeitherReadingNorPruningGoesThroughTheHistory(t *testing.T) {
	db, _ := history(t)
	for name, query := range map[string]string{"latest": latestPerRouteKindSQL, "prune": pruneSQL} {
		var args []any
		if name == "prune" {
			args = append(args, "2026")
		}
		rows, err := db.Query("EXPLAIN QUERY PLAN "+query, args...)
		require.NoError(t, err)
		for rows.Next() {
			var id, parent, unused int
			var step string
			require.NoError(t, rows.Scan(&id, &parent, &unused, &step))
			for _, history := range []string{"SCAN probes", "SCAN p", "SCAN q", "SCAN r"} {
				require.False(t, step == history || strings.HasPrefix(step, history+" "), "%s: %s", name, step)
			}
		}
		require.NoError(t, rows.Err())
		require.NoError(t, rows.Close())
	}
}
