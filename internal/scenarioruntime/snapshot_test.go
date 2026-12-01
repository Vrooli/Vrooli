package scenarioruntime

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
)

func TestRegistryStatePathMatchesRepoContract(t *testing.T) {
	want, err := repocontract.RuntimeHomeEntryPathAtRoot("/home", repocontract.HomeKeyRuntimeDB)
	if err != nil {
		t.Fatal(err)
	}
	if got := filepath.Join("/home", registryStatePath); got != want {
		t.Fatalf("registryStatePath = %q, repo contract says %q", got, want)
	}
}

func TestSnapshotDatabaseIsConsistentAndRefusesToOverwrite(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	source := filepath.Join(dir, "runtime.db")
	store, err := NewSQLiteStore(ctx, Config{DBPath: source})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateInstance(ctx, Instance{InstanceID: "snap-fixture", Scenario: "demo"}); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "snapshot.db")
	if err := SnapshotDatabase(ctx, source, dest); err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored, err := NewSQLiteStore(ctx, Config{DBPath: dest, ReadOnly: true})
	if err != nil {
		t.Fatalf("open snapshot: %v", err)
	}
	defer restored.Close()
	var count int
	if err := restored.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM runtime_instances WHERE instance_id = 'snap-fixture'`).Scan(&count); err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	if count != 1 {
		t.Fatalf("snapshot lost the row: count = %d", count)
	}
	if err := SnapshotDatabase(ctx, source, dest); err == nil {
		t.Fatal("snapshot overwrote an existing destination")
	}
	if err := SnapshotDatabase(ctx, filepath.Join(dir, "missing.db"), filepath.Join(dir, "other.db")); err == nil {
		t.Fatal("snapshot accepted a missing source")
	}
	_ = store.Close()
}

// A forced transition snapshots the serving database while the supervisor is
// still live, so the snapshot must wait for a writer instead of failing with
// SQLITE_BUSY the instant it finds one.
func TestSnapshotDatabaseNamesABusyTimeout(t *testing.T) {
	if dsn := snapshotDSN("/tmp/runtime.db"); !strings.Contains(dsn, "busy_timeout(10000)") {
		t.Fatalf("snapshot DSN = %q, want a bounded busy timeout", dsn)
	}
}

func TestSnapshotDatabaseReadsUnderConcurrentWrites(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "runtime.db")
	db, err := sql.Open("sqlite", buildDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, `CREATE TABLE events (id INTEGER PRIMARY KEY AUTOINCREMENT, body TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO events (body) VALUES ('before')`); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			if _, err := db.ExecContext(ctx, `INSERT INTO events (body) VALUES ('during')`); err != nil {
				return
			}
		}
	}()

	for i := 0; i < 5; i++ {
		dest := filepath.Join(dir, "snapshot.db")
		_ = os.Remove(dest)
		if err := SnapshotDatabase(ctx, path, dest); err != nil {
			close(stop)
			wg.Wait()
			t.Fatalf("snapshot %d under a live writer: %v", i, err)
		}
		copied, err := sql.Open("sqlite", buildReadOnlyDSN(dest))
		if err != nil {
			t.Fatal(err)
		}
		var count int
		if err := copied.QueryRowContext(ctx, `SELECT COUNT(*) FROM events`).Scan(&count); err != nil {
			copied.Close()
			t.Fatal(err)
		}
		copied.Close()
		if count < 1 {
			close(stop)
			wg.Wait()
			t.Fatalf("snapshot %d is empty", i)
		}
	}
	close(stop)
	wg.Wait()
}
