package sqlite_test

import (
	"context"
	"database/sql/driver"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/database/sqlite"
	"github.com/vrooli/api-core/storage"
)

func init() {
	sqlite.MustRegisterDeterministicScalar("fixture_label", 1, func(args []driver.Value) (driver.Value, error) {
		if args[0] == nil {
			return nil, errors.New("missing fixture label")
		}
		return "label: " + args[0].(string), nil
	})
}

func openFixture(t *testing.T, path string) *database.RoutedDB {
	t.Helper()
	write, err := storage.SQLiteDSNAt(path, storage.SQLiteTuning{})
	if err != nil {
		t.Fatal(err)
	}
	read, err := storage.SQLiteReadPoolDSNAt(path, storage.SQLiteTuning{})
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(t.Context(), database.Config{
		Driver: database.DriverSQLite, DSN: write, ReadDSN: read, MaxOpenConns: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestDeterministicScalarReachesWriterAndReader(t *testing.T) {
	ctx := t.Context()
	db := openFixture(t, filepath.Join(t.TempDir(), "active.db"))
	if _, err := db.ExecContext(ctx, "CREATE TABLE items(name TEXT); CREATE INDEX idx ON items(fixture_label(name)); INSERT INTO items VALUES ('file');"); err != nil {
		t.Fatal(err)
	}
	var label string
	if err := db.Reader().QueryRowContext(ctx, "SELECT fixture_label(name) FROM items").Scan(&label); err != nil || label != "label: file" {
		t.Fatalf("reader label %q, error %v", label, err)
	}
	if err := db.Reader().QueryRowContext(ctx, "SELECT fixture_label(NULL)").Scan(&label); err == nil {
		t.Fatal("scalar errors must reach the caller")
	}
}

func TestSnapshotPreservesCommittedWALAndRefusesReplacement(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	dir := "copy-#-percent%"
	if runtime.GOOS != "windows" {
		dir += "?"
	}
	source := filepath.Join(root, "active.db")
	destination := filepath.Join(root, dir, "saved.db")
	db := openFixture(t, source)
	if _, err := db.ExecContext(ctx, "CREATE TABLE items(name TEXT); INSERT INTO items VALUES ('committed');"); err != nil {
		t.Fatal(err)
	}
	if wal, err := os.Stat(source + "-wal"); err != nil || wal.Size() == 0 {
		t.Fatalf("expected committed pages in WAL, err=%v", err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "INSERT INTO items VALUES ('pending')"); err != nil {
		t.Fatal(err)
	}
	if err = sqlite.Snapshot(ctx, source, destination); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = sqlite.Snapshot(ctx, source, destination); !errors.Is(err, os.ErrExist) {
		t.Fatalf("expected no-clobber publishing, got %v", err)
	}
	entries, err := os.ReadDir(filepath.Dir(destination))
	if err != nil || len(entries) != 1 {
		t.Fatalf("snapshot left partial files: %v %v", entries, err)
	}
	if file, err := os.Stat(destination); err != nil || runtime.GOOS != "windows" && file.Mode().Perm() != 0600 {
		t.Fatalf("expected a private snapshot: %v %v", file, err)
	}
	saved := openFixture(t, destination)
	for pool, want := range map[*database.RoutedDB]int{saved: 1, db: 2} {
		var count int
		if err = pool.QueryRowContext(ctx, "SELECT COUNT(*) FROM items").Scan(&count); err != nil || count != want {
			t.Fatalf("count=%d expected=%d err=%v", count, want, err)
		}
	}
}

func TestFailedSnapshotNeverPublishes(t *testing.T) {
	root := t.TempDir()
	source, dest := filepath.Join(root, "source.db"), filepath.Join(root, "saved.db")
	if err := sqlite.Snapshot(t.Context(), source, dest); err == nil {
		t.Fatal("accepted missing source")
	}
	if _, err := os.Stat(source); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing source changed: %v", err)
	}
	if err := os.WriteFile(source, []byte("the wrong format"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := sqlite.Snapshot(t.Context(), source, dest); err == nil {
		t.Fatal("accepted damaged source")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := sqlite.Snapshot(ctx, source, dest); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 1 || entries[0].Name() != "source.db" {
		t.Fatalf("published a partial snapshot: %v, err=%v", entries, err)
	}
}

func TestSnapshotKeepsNonDefaultPageSize(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	source, dest := filepath.Join(root, "source.db"), filepath.Join(root, "dest.db")
	// This older catalog uses 8 KiB pages. Open the empty file before any
	// journal mode is chosen so SQLite can set its page size.
	if err := os.WriteFile(source, nil, 0600); err != nil {
		t.Fatal(err)
	}
	dsn, err := storage.SQLiteSnapshotDSNAt(source)
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.ExecContext(ctx, "PRAGMA page_size=8192; PRAGMA journal_mode=WAL; CREATE TABLE items (v INTEGER); INSERT INTO items VALUES (42);"); err != nil {
		t.Fatal(err)
	}
	if err = sqlite.Snapshot(ctx, source, dest); err != nil {
		t.Fatal(err)
	}
	copy := openFixture(t, dest)
	var size int
	if err = copy.QueryRowContext(ctx, "PRAGMA page_size").Scan(&size); err != nil || size != 8192 {
		t.Fatalf("copied page size = %d, expected 8192, err %v", size, err)
	}
}
