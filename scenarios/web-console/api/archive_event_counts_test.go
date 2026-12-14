package main

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	intsessions "web-console/internal/sessions"
)

func BenchmarkArchiveEventCounts(b *testing.B) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(intsessions.Schema()); err != nil {
		b.Fatal(err)
	}
	const n = 1000
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("archive-%04d", i)
	}
	if _, err = db.Exec(`
 WITH RECURSIVE sessions(i) AS (VALUES(0) UNION ALL SELECT i+1 FROM sessions WHERE i<999)
 INSERT INTO conversation_sessions(session_id) SELECT printf('archive-%04d',i) FROM sessions;
 WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<200)
 INSERT INTO conversation_events(id,session_id,sequence,source,role,text,created_at,delivery_state,tts_state,consumption_state)
 SELECT session_id||i,session_id,i,'test','user','','','','','' FROM conversation_sessions CROSS JOIN seq`); err != nil {
		b.Fatal(err)
	}
	repo := NewSQLConversationRepository(db)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		counts, err := repo.SessionEventCounts(context.Background(), ids)
		if err != nil || len(counts) != n || counts[ids[n-1]] != 200 {
			b.Fatalf("counts=%d err=%v", len(counts), err)
		}
	}
}

func TestArchiveEventCounts(t *testing.T) {
	ctx := context.Background()
	db := setupTestDB(t)
	repo := NewSQLConversationRepository(db)
	// Simulate a database from before the projection was introduced.
	if _, err := db.Exec(`CREATE INDEX idx_conversation_events_session_sequence ON conversation_events(session_id, sequence);
 DROP TRIGGER conversation_count_insert;
 DROP TRIGGER conversation_count_delete;
 DROP TRIGGER conversation_count_move;
 DROP TABLE conversation_event_counts;`); err != nil {
		t.Fatal(err)
	}
	appendCopyTestEvent(t, repo, "old", "first", "1", ConversationRoleUser)
	appendCopyTestEvent(t, repo, "old", "second", "2", ConversationRoleAssistant)
	appendCopyTestEvent(t, repo, "old", "third", "3", ConversationRoleUser)
	if _, err := db.Exec("DELETE FROM conversation_events WHERE id='second'"); err != nil {
		t.Fatal(err)
	}
	check := func(old, new int64) {
		t.Helper()
		counts, err := repo.SessionEventCounts(ctx, []string{"old", "new", "missing"})
		if err != nil || counts["old"] != old || counts["new"] != new || counts["missing"] != 0 {
			t.Fatalf("counts=%v want old=%d new=%d err=%v", counts, old, new, err)
		}
		for _, id := range []string{"old", "new"} {
			actual, err := repo.CountSessionEvents(ctx, id)
			if err != nil || actual != counts[id] {
				t.Fatalf("events in %s = %d, projected %d, err=%v", id, actual, counts[id], err)
			}
		}
	}
	for range 2 {
		if err := initSchema(ctx, db); err != nil {
			t.Fatal(err)
		}
		check(2, 0)
		var indexes int
		if err := db.QueryRow("SELECT COUNT(*) FROM pragma_index_list('conversation_events') WHERE name='idx_conversation_events_session_sequence'").Scan(&indexes); err != nil || indexes != 0 {
			t.Fatalf("redundant sequence indexes=%d err=%v", indexes, err)
		}
	}
	appendCopyTestEvent(t, repo, "new", "early", "replacement", ConversationRoleAssistant)
	if err := repo.CopySession(ctx, "old", "new"); err != nil {
		t.Fatal(err)
	}
	check(2, 3)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec("DELETE FROM conversation_events WHERE session_id='old'"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	check(2, 3)
	if _, err := repo.PruneEvents(ctx, time.Time{}, 1); err != nil {
		t.Fatal(err)
	}
	check(1, 1)
	if _, err := db.Exec("UPDATE conversation_events SET session_id='new',sequence=20 WHERE session_id='old'"); err != nil {
		t.Fatal(err)
	}
	check(0, 2)
	if _, err := db.Exec("DELETE FROM conversation_sessions WHERE session_id='new'"); err != nil {
		t.Fatal(err)
	}
	check(0, 0)
}

func BenchmarkArchiveCountAppend(b *testing.B) {
	for _, projection := range []bool{false, true} {
		b.Run(fmt.Sprintf("counts=%t", projection), func(b *testing.B) {
			db, err := sql.Open("sqlite", ":memory:")
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()
			db.SetMaxOpenConns(1)
			ctx := context.Background()
			if err := initSchema(ctx, db); err != nil {
				b.Fatal(err)
			}
			if !projection {
				if _, err := db.Exec("DROP TRIGGER conversation_count_insert; CREATE INDEX idx_conversation_events_session_sequence ON conversation_events(session_id,sequence)"); err != nil {
					b.Fatal(err)
				}
			}
			repo := NewSQLConversationRepository(db)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := repo.AppendEvent(ctx, ConversationEvent{ID: fmt.Sprint(i), SessionID: "session", Role: ConversationRoleUser, Text: "synthetic request"}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestArchiveEventCountsLegacySequenceIndex(t *testing.T) {
	db := openMigrationDB(t)
	// Some old stores do not have the composite UNIQUE constraint.
	if _, err := db.Exec(`CREATE TABLE conversation_events(id TEXT PRIMARY KEY,session_id TEXT,sequence INTEGER)`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := ensureConversationSequenceIndex(context.Background(), db); err != nil {
			t.Fatal(err)
		}
		var columns string
		if err := db.QueryRow(`SELECT group_concat(name, ',' ORDER BY seqno)
 FROM pragma_index_info('idx_conversation_events_session_sequence')`).Scan(&columns); err != nil || columns != "session_id,sequence" {
			t.Fatalf("legacy index columns=%q, err=%v", columns, err)
		}
	}
}
