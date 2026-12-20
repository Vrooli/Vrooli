package files

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFullIndexReportsOnlyCommittedChanges(t *testing.T) {
	root := t.TempDir()
	svc := newService(t, root, nil)
	ctx := t.Context()
	db := svc.store.db
	var pages int
	require.NoError(t, db.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pages))
	var cap int
	require.NoError(t, db.QueryRowContext(ctx, fmt.Sprintf("PRAGMA max_page_count=%d", pages)).Scan(&cap))
	require.Equal(t, pages, cap)
	write(t, root, "a.md", "zircon first")
	write(t, root, "b.md", strings.Repeat("zircon second\n", 12000))
	report, _, err := svc.Sync(ctx, "", "", 0)
	require.ErrorContains(t, err, "database or disk is full")
	require.Zero(t, report.Changed, "failed batch rolled back")
	for _, table := range []string{"files", "chunks", "chunks_fts"} {
		var n int
		require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n))
		require.Zero(t, n)
	}
	res, err := svc.Search(ctx, Query{Text: "zircon"})
	require.Error(t, err)
	require.Empty(t, res.Hits)
	_, err = db.ExecContext(ctx, "PRAGMA max_page_count=10000")
	require.NoError(t, err)
	report, _, err = svc.Sync(ctx, "", "", 0)
	require.NoError(t, err)
	require.Equal(t, 2, report.Changed)
	require.Zero(t, search(t, svc, Query{Text: "zircon"}).Sync.Changed)
}

func TestIndexMigrationRejectsFutureOrMalformedCacheAtomically(t *testing.T) {
	for _, tc := range []struct{ name, setup string }{
		{"journal", "CREATE TABLE entries(id TEXT PRIMARY KEY)"},
		{"wrongPrimaryKey", strings.Replace(schema, "id INTEGER PRIMARY KEY", "id TEXT PRIMARY KEY", 1)},
		{"future", "PRAGMA user_version=999"},
		{"incomplete", "CREATE TABLE files(corpus TEXT, path TEXT)"},
		{"missingFTS", schema + "PRAGMA user_version=1; DROP TABLE chunks_fts"},
		{"malformed", schema + "ALTER TABLE files DROP COLUMN read_limit; ALTER TABLE chunks DROP COLUMN heading"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "cache.db"))
			require.NoError(t, err)
			defer db.Close()
			db.SetMaxOpenConns(1)
			ctx := t.Context()
			_, err = db.ExecContext(ctx, tc.setup)
			require.NoError(t, err)
			snapshot := func() string {
				var state string
				require.NoError(t, db.QueryRowContext(ctx, "SELECT user_version || ':' || coalesce((SELECT group_concat(sql) FROM sqlite_schema),'') FROM pragma_user_version").Scan(&state))
				return state
			}
			before := snapshot()
			_, err = NewService(ctx, db, nil, nil, nil)
			require.Error(t, err)
			require.Equal(t, before, snapshot())
		})
	}
}
