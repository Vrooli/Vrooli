package opencodearchive

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWatchSkipsStableProjectionAndRepairsCache(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "open.db")
	root := t.TempDir()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	exec("PRAGMA journal_mode=WAL")
	exec("CREATE TABLE session_message(id TEXT,session_id TEXT,seq INTEGER,type TEXT,data TEXT)")
	exec("CREATE TABLE session_part(message_id TEXT,session_id TEXT,ordinal INTEGER,data TEXT)")
	exec(`INSERT INTO session_message VALUES ('u','ses_a',1,'user','{"text":"first"}')`)
	var watch Watch
	defer watch.Close()
	snap := filepath.Join(root, SessionFilename("ses_a"))
	check := func(want string) {
		t.Helper()
		n, err := watch.Refresh(ctx, path, root)
		if err != nil || n != 1 || !watch.intact(root) {
			t.Fatalf("projection count %d, error %v", n, err)
		}
		b, err := os.ReadFile(snap)
		if err != nil || !strings.Contains(string(b), want) {
			t.Fatalf("snapshot %s, error %v", b, err)
		}
	}
	check("first")
	// A full refresh removes stale temporary files. An idle check touches none.
	tmp := filepath.Join(root, ".opencode-archive-probe.tmp")
	if err := os.WriteFile(tmp, nil, 0600); err != nil {
		t.Fatal(err)
	}
	check("first")
	if _, err := os.Stat(tmp); err != nil {
		t.Fatal("unchanged source triggered a full projection")
	}
	exec(`UPDATE session_message SET data='{"text":"other"}'`)
	check("other")
	if err := os.Remove(snap); err != nil {
		t.Fatal(err)
	}
	check("other")
	if err := os.WriteFile(snap, []byte("truncated"), 0600); err != nil {
		t.Fatal(err)
	}
	check("other")
	exec("DELETE FROM session_message")
	if n, err := watch.Refresh(ctx, path, root); n != 0 || err != nil {
		t.Fatalf("delete %d %v", n, err)
	}
	if _, err := os.Stat(snap); !os.IsNotExist(err) {
		t.Fatalf("stale projection: %v", err)
	}
}
