package sessions

import (
	"context"
	"database/sql"
	"os"
	"strconv"
	"strings"
	"testing"

	"web-console/internal/continuity"
	"web-console/internal/sessionstore"
)

// Isolate projection cost from SQL and filesystem performance. All cases
// have the same number of saved panes and different recovery depths.
func BenchmarkArchiveInventory(b *testing.B) {
	for _, depth := range []int{1, 10, 1000} {
		b.Run("depth-"+strconv.Itoa(depth), func(b *testing.B) {
			store := sessionstore.NewInMemory()
			ctx := context.Background()
			for i := range 1000 {
				row := sessionstore.Metadata{ID: strconv.Itoa(i), Status: sessionstore.StatusDismissed, AgentType: sessionstore.AgentNone}
				if (i+1)%depth != 0 {
					row.RecoveredInto = strconv.Itoa(i + 1)
				}
				if err := store.Save(ctx, row); err != nil {
					b.Fatal(err)
				}
			}
			a := Adapter{Store: store}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				rows, err := a.ListArchived(ctx)
				if err != nil || len(rows) != 1000/depth {
					b.Fatalf("got %d rows: %v", len(rows), err)
				}
			}
		})
	}
}

// This fixture includes per-launch data that should never have to cross
// the SQLite boundary just to show a list of sessions.
func BenchmarkSQLArchiveInventory(b *testing.B) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	schema, err := os.ReadFile("../../internal/sessions/schema.sql")
	if err != nil {
		b.Fatal(err)
	}
	if _, err = db.Exec(string(schema)); err != nil {
		b.Fatal(err)
	}
	if _, err = db.Exec(`WITH RECURSIVE seq(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM seq WHERE n<1000)
 INSERT INTO sessions(id,status,agent_type,agent_session_id,launch_descriptor_json,display_label,archived_at)
 SELECT 'pane-'||n,'dismissed','claude','thread-'||n,?, 'Conversation '||n,'2026-01-01T00:00:00Z' FROM seq`, `{"detail":"`+strings.Repeat("x", 2048)+`"}`); err != nil {
		b.Fatal(err)
	}
	a := Adapter{Store: sessionstore.NewSQL(db), AgentHistoryPresent: func(sessionstore.Metadata) bool { return true }}
	b.Run("count", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if n, err := a.CountArchived(context.Background()); err != nil || n != 1000 {
				b.Fatalf("count %d: %v", n, err)
			}
		}
	})
	b.Run("list", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			rows, err := a.ListArchived(context.Background())
			if err != nil || len(rows) != 1000 || rows[0].RestoreState != RestoreStateReopenable {
				b.Fatalf("got %d rows: %v", len(rows), err)
			}
		}
	})
}

func TestArchiveOnlyChecksNativeHistoryForEligibleStoredRows(t *testing.T) {
	ctx := context.Background()
	store := sessionstore.NewInMemory()
	for _, id := range []string{"paid", "live", "duplicate", "eligible", "missing"} {
		m := sessionstore.Metadata{ID: id, Backend: "standard", AgentType: sessionstore.AgentOpenCode, AgentSessionID: "ses_" + id, Status: sessionstore.StatusAwaitingRecovery}
		switch id {
		case "paid":
			m.BusinessAccountID = "account"
		case "live":
			m.Status = sessionstore.StatusLive
		case "duplicate":
			m.AgentSessionID = "ses_live"
		case "missing":
			m.AgentSessionID = ""
		}
		if err := store.Save(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	a := Adapter{Store: store, ContinuityCatalog: adapterCatalogStub{records: []continuity.CatalogRecord{
		{SessionID: "catalog", AgentType: "opencode", AgentSessionID: "ses_external"},
	}}, OpenCodeHistory: func(_ context.Context, rows []sessionstore.Metadata) map[string]int {
		if len(rows) != 1 || rows[0].ID != "eligible" {
			t.Fatalf("unexpected native lookup for %d rows", len(rows))
		}
		return map[string]int{"eligible": 2}
	}}
	archived, err := a.ListArchived(ctx)
	if err != nil || len(archived) != 5 {
		t.Fatalf("archive: %d %v", len(archived), err)
	}
	for _, row := range archived {
		if (row.RestoreState == RestoreStateReopenable) != (row.ID == "eligible") {
			t.Fatalf("unexpected eligibility: %+v", row)
		}
	}
	interrupted, err := a.ListRecoverable(ctx)
	if err != nil || len(interrupted) != 4 {
		t.Fatalf("interrupted: %d %v", len(interrupted), err)
	}
	for _, row := range interrupted {
		if row.Recoverable != (row.ID == "eligible") {
			t.Fatalf("unexpected eligibility: %+v", row)
		}
	}
}

func TestInventoryCountsSkipProviderHistory(t *testing.T) {
	ctx := context.Background()
	store := sessionstore.NewInMemory()
	for _, row := range []sessionstore.Metadata{
		{ID: "old", Status: sessionstore.StatusDismissed, RecoveredInto: "interrupted"},
		{ID: "interrupted", Status: sessionstore.StatusAwaitingRecovery, Backend: "standard", AgentType: sessionstore.AgentOpenCode, AgentSessionID: "ses_original"},
		{ID: "archive", Status: sessionstore.StatusDismissed, AgentType: sessionstore.AgentClaude, AgentSessionID: "original"},
		{ID: "live", Status: sessionstore.StatusLive},
	} {
		if err := store.Save(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	a := Adapter{Store: store, ContinuityCatalog: adapterCatalogStub{records: []continuity.CatalogRecord{
		{SessionID: "live"}, {SessionID: "old"}, {SessionID: "external"}, {SessionID: "deleted", LifecycleState: continuity.StateDeleted},
	}}, AgentHistoryPresent: func(sessionstore.Metadata) bool { t.Fatal("count inspected files"); return false },
		OpenCodeHistory: func(context.Context, []sessionstore.Metadata) map[string]int {
			t.Fatal("count inspected native database")
			return nil
		}}
	if n, err := a.CountArchived(ctx); err != nil || n != 3 {
		t.Fatalf("archive %d %v", n, err)
	}
	if n, err := a.CountRecoverable(ctx); err != nil || n != 1 {
		t.Fatalf("interrupted %d %v", n, err)
	}
}

func TestOpenCodeInventoryRequiresMatchingInstalledMajor(t *testing.T) {
	ctx := t.Context()
	store := sessionstore.NewInMemory()
	for _, id := range []string{"old", "current"} {
		if err := store.Save(ctx, sessionstore.Metadata{ID: id, AgentType: sessionstore.AgentOpenCode, AgentSessionID: "ses_" + id, Backend: "standard", Status: sessionstore.StatusAwaitingRecovery}); err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	versions := map[int]bool{2: true}
	a := Adapter{Store: store, InstalledOpenCodeMajors: func() map[int]bool { calls++; return versions }, OpenCodeHistory: func(context.Context, []sessionstore.Metadata) map[string]int {
		return map[string]int{"old": 1, "current": 2}
	}}
	rows, err := a.ListArchived(ctx)
	if err != nil || len(rows) != 2 || calls != 1 {
		t.Fatalf("archive %v calls=%d err=%v", rows, calls, err)
	}
	for _, row := range rows {
		if (row.RestoreState == RestoreStateReopenable) != (row.ID == "current") || (row.ID == "old" && !strings.Contains(row.RestoreStateReason, "Install OpenCode 1")) {
			t.Fatalf("archive: %+v", row)
		}
	}
	for _, installed := range []map[int]bool{versions, {}, nil, {1: true, 2: true}} {
		versions = installed
		before := calls
		list, err := a.ListRecoverable(ctx)
		if err != nil || len(list) != 2 || calls != before+1 {
			t.Fatalf("interrupted %v calls=%d err=%v", list, calls, err)
		}
		for _, row := range list {
			major := 1
			if row.ID == "current" {
				major = 2
			}
			if row.Recoverable != (versions == nil || versions[major]) {
				t.Fatalf("installed %v: %+v", versions, row)
			}
		}
	}
}
