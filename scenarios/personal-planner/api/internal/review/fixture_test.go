package review

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"personal-planner/internal/estimates"
	"personal-planner/internal/focus"
	"personal-planner/internal/goals"
	"personal-planner/internal/work"
)

// openPlannerDB opens an isolated database with the real schemas Review
// reads: Focus actuals, Work, Goals, Review and the estimates settings.
func openPlannerDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_")))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	for _, schema := range []string{focus.Schema(), work.Schema(), goals.Schema(), Schema(), estimates.Schema(),
		`CREATE TABLE IF NOT EXISTS calendar_allocations (id TEXT PRIMARY KEY, work_item_id TEXT NOT NULL DEFAULT '', local_date TEXT, duration_minutes INTEGER, state TEXT)`} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

// tableFingerprint reports SQLite's count of rows changed on the fixture's
// single connection, so a read can be shown to write nothing.
func tableFingerprint(t *testing.T, db *sql.DB) int64 {
	t.Helper()
	var changes int64
	if err := db.QueryRow(`SELECT total_changes()`).Scan(&changes); err != nil {
		t.Fatal(err)
	}
	return changes
}
