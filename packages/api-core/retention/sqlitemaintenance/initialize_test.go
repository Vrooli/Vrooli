package sqlitemaintenance

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/storage"
	_ "modernc.org/sqlite"
)

func TestInitializeBeforeSchemaPersistsIncrementalMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fresh.db")
	db := openInitializationDB(t, path)
	if err := Initialize(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TABLE events (id INTEGER PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	assertInitializationMode(t, openInitializationDB(t, path), 2)
}

func TestInitializeLeavesExistingModeAndRows(t *testing.T) {
	db := openInitializationDB(t, filepath.Join(t.TempDir(), "existing.db"))
	if _, err := db.Exec("CREATE TABLE events (id INTEGER PRIMARY KEY); INSERT INTO events VALUES (42)"); err != nil {
		t.Fatal(err)
	}
	if err := Initialize(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	assertInitializationMode(t, db, 0)
	var id int
	if err := db.QueryRow("SELECT id FROM events").Scan(&id); err != nil || id != 42 {
		t.Fatalf("existing row = %d, err = %v", id, err)
	}
}

func openInitializationDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	dsn, err := storage.SQLiteDSNAt(path, storage.SQLiteTuning{})
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func assertInitializationMode(t *testing.T, db *sql.DB, want int) {
	t.Helper()
	var got int
	if err := db.QueryRow("PRAGMA auto_vacuum").Scan(&got); err != nil || got != want {
		t.Fatalf("auto_vacuum = %d, err = %v, want %d", got, err, want)
	}
}
