package calendar

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

// Every work item names a source row, old rows included: the registered app
// its origin names, else Planner's own tasks. An unknown origin prefix or a
// store without the origin column never invents a row.
func TestWorkSourceIDsNameEveryWorkItem(t *testing.T) {
	open := func(t *testing.T, statements ...string) *sql.DB {
		t.Helper()
		db, err := sql.Open("sqlite", "file:work-sources-"+t.Name()+"?mode=memory&cache=shared")
		require.NoError(t, err)
		db.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = db.Close() })
		for _, statement := range statements {
			_, err := db.Exec(statement)
			require.NoError(t, err)
		}
		return db
	}
	t.Run("current store", func(t *testing.T) {
		db := open(t,
			`CREATE TABLE work_items (id TEXT PRIMARY KEY, origin_ref TEXT NOT NULL DEFAULT '')`,
			`INSERT INTO work_items(id,origin_ref) VALUES ('mine',''),('portfolio','portfolio:e1'),('unknown','someapp:x'),('requested','content-desk:w2')`,
		)
		got, err := WorkSourceIDs(t.Context(), db, []string{"mine", "portfolio", "unknown", "requested", "missing"})
		require.NoError(t, err)
		require.Equal(t, map[string]string{
			"mine": SourcePlannerTasks, "portfolio": AppSourceID(PortfolioApp), "unknown": SourcePlannerTasks,
			"requested": AppSourceID("content-desk"), "missing": SourcePlannerTasks,
		}, got)
	})
	t.Run("store before origins", func(t *testing.T) {
		db := open(t, `CREATE TABLE work_items (id TEXT PRIMARY KEY)`, `INSERT INTO work_items(id) VALUES ('old')`)
		got, err := WorkSourceIDs(t.Context(), db, []string{"old"})
		require.NoError(t, err)
		require.Equal(t, map[string]string{"old": SourcePlannerTasks}, got)
	})
}
