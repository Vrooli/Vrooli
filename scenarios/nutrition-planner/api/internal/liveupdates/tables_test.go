package liveupdates_test

import (
	"context"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	db "github.com/vrooli/api-core/databasetest"

	"nutrition-planner/internal/liveupdates"
	"nutrition-planner/internal/modules"
)

// Every ordinary schema table must be classified exactly once. A new domain
// table is then tracked by default unless its author explicitly records why it
// is write bookkeeping.
func TestEverySchemaTableIsClassifiedForLiveChanges(t *testing.T) {
	ctx := context.Background()
	handle := db.NewSQLite(t)
	require.NoError(t, apidb.ApplySchemas(ctx, handle, modules.AllSchemas()...))

	rows, err := handle.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	require.NoError(t, err)
	defer rows.Close()
	var actual []string
	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		actual = append(actual, name)
	}
	require.NoError(t, rows.Err())

	included, excluded := liveupdates.IncludedTables(), liveupdates.ExcludedTables()
	seen := make(map[string]string, len(included)+len(excluded))
	for kind, tables := range map[string][]string{"included": included, "excluded": excluded} {
		for _, table := range tables {
			require.Empty(t, seen[table], "table %q classified more than once (%s and %s)", table, seen[table], kind)
			seen[table] = kind
		}
	}
	for _, table := range actual {
		require.Contains(t, seen, table, "schema table %q is not classified for live changes", table)
	}
	sorted := append([]string(nil), included...)
	sort.Strings(sorted)
	require.Equal(t, sorted, included, "included tables must stay sorted for deterministic trigger installation")
}
