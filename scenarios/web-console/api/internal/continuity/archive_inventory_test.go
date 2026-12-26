package continuity

import (
	"context"
	"testing"
)

func TestListArchiveOnly(t *testing.T) {
	db := newContinuityTestDB(t, ":memory:")
	execContinuitySQL(t, db, []string{
		`CREATE TABLE sessions(id TEXT PRIMARY KEY)`,
		`CREATE TABLE conversation_catalog(session_id TEXT PRIMARY KEY,agent_type TEXT,agent_session_id TEXT,current_title TEXT,cwd TEXT,created_at TEXT,last_activity_at TEXT,lifecycle_state TEXT)`,
		`WITH RECURSIVE ids(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM ids WHERE n<153)
 INSERT INTO conversation_catalog SELECT n,'claude','thread-'||n,'Title '||n,'/work','2026-01-01T00:00:00Z','2026-01-02T00:00:00Z',
 CASE WHEN n=2 THEN 'deleted' ELSE 'recoverable' END FROM ids`,
		`INSERT INTO sessions VALUES('1')`,
	})
	rows, err := NewSQLCatalogStore(db).ListArchiveOnly(context.Background())
	if err != nil || len(rows) != 151 {
		t.Fatalf("got %d rows: %v", len(rows), err)
	}
	for _, row := range rows {
		if row.SessionID == "1" || row.SessionID == "2" || row.AgentSessionID != "thread-"+row.SessionID || row.CurrentTitle != "Title "+row.SessionID || !row.LastActivityAt.After(row.CreatedAt) {
			t.Fatalf("unexpected row %+v", row)
		}
	}
}
