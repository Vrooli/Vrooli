package cooking

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestReplaceSessionsReplacesOneWorkspaceAndClearsStaleOperationReceipts(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	started := time.Date(2026, 11, 30, 18, 0, 0, 0, time.UTC)
	repo := NewSQLiteRepository(db)
	for _, session := range []Session{
		{ID: "old-home", WorkspaceID: "home", RecipeID: "soup", RecipeRevision: 1, MethodID: "stove", Scale: "1", Status: "active", Version: 2, StartedAt: started, UpdatedAt: started},
		{ID: "other-session", WorkspaceID: "other", RecipeID: "rice", RecipeRevision: 1, MethodID: "stove", Scale: "1", Status: "active", Version: 1, StartedAt: started, UpdatedAt: started},
	} {
		if _, err := repo.Create(ctx, session); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO cooking_session_events(workspace_id,session_id,event_id,request_hash,version,created_at) VALUES('home','old-home','finish-retry','hash',2,?)`, started.Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	var oldReceipts int
	if err := db.QueryRow(`SELECT count(*) FROM cooking_session_events WHERE workspace_id='home'`).Scan(&oldReceipts); err != nil || oldReceipts == 0 {
		t.Fatalf("expected the replaced session to have an operation receipt: count=%d err=%v", oldReceipts, err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	restored := Session{ID: "restored-home", RecipeID: "stew", RecipeRevision: 3, MethodID: "oven", Scale: "2", CurrentStepIndex: 1,
		CompletedSteps: []string{"chop"}, Timers: []Timer{{ID: "timer-1", StepID: "simmer", DurationSeconds: 600, StartedAt: started}},
		Status: "active", Version: 4, StartedAt: started, UpdatedAt: started.Add(time.Minute)}
	if err := ReplaceSessions(ctx, tx, "home", []Session{restored}); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	home, err := repo.List(ctx, "home")
	if err != nil || len(home) != 1 || home[0].ID != "restored-home" || home[0].WorkspaceID != "home" || len(home[0].CompletedSteps) != 1 || len(home[0].Timers) != 1 {
		t.Fatalf("restored home sessions=%+v err=%v", home, err)
	}
	other, err := repo.List(ctx, "other")
	if err != nil || len(other) != 1 || other[0].ID != "other-session" {
		t.Fatalf("another workspace changed during restore: sessions=%+v err=%v", other, err)
	}
	var receipts int
	if err := db.QueryRow(`SELECT count(*) FROM cooking_session_events WHERE workspace_id='home'`).Scan(&receipts); err != nil || receipts != 0 {
		t.Fatalf("stale operation receipts survived replacement: count=%d err=%v", receipts, err)
	}
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := ReplaceSessions(ctx, tx, "home", []Session{restored, restored}); err == nil {
		tx.Rollback()
		t.Fatal("duplicate restored session identities were accepted")
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	home, err = repo.List(ctx, "home")
	if err != nil || len(home) != 1 || home[0].ID != "restored-home" {
		t.Fatalf("failed replacement escaped the caller transaction: sessions=%+v err=%v", home, err)
	}
}
