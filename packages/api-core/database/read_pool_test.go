package database_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/storage"
)

// openSplitPool opens a single-writer RoutedDB with a query-only read pool on
// the same WAL database file, the shape a SQLite scenario runs in production.
func openSplitPool(t *testing.T, path string) *database.RoutedDB {
	t.Helper()
	writeDSN, err := storage.SQLiteDSNAt(path, storage.SQLiteTuning{})
	if err != nil {
		t.Fatalf("writer dsn: %v", err)
	}
	readDSN, err := storage.SQLiteReadPoolDSNAt(path, storage.SQLiteTuning{})
	if err != nil {
		t.Fatalf("reader dsn: %v", err)
	}
	r, err := database.Open(context.Background(), database.Config{
		Driver: database.DriverSQLite, DSN: writeDSN, MaxOpenConns: 1, MaxIdleConns: 1, ReadDSN: readDSN, ReadMaxOpenConns: 3,
	})
	if err != nil {
		t.Fatalf("open split pool: %v", err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func TestRoutedReaderSeesCommittedWritesFromTheWriter(t *testing.T) {
	r := openSplitPool(t, filepath.Join(t.TempDir(), "split.db"))
	ctx := context.Background()
	if !r.HasReadPool() {
		t.Fatal("ReadDSN must open a separate read pool")
	}
	if _, err := r.ExecContext(ctx, `CREATE TABLE t (v TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ExecContext(ctx, `INSERT INTO t (v) VALUES ('written')`); err != nil {
		t.Fatal(err)
	}
	var v string
	if err := r.Reader().QueryRowContext(ctx, `SELECT v FROM t`).Scan(&v); err != nil || v != "written" {
		t.Fatalf("reader after commit = %q, %v; want the committed row", v, err)
	}
	if got := r.ReadStats().MaxOpenConnections; got != 3 {
		t.Fatalf("read pool size = %d, want 3", got)
	}
}

func TestRoutedReaderRefusesWrites(t *testing.T) {
	r := openSplitPool(t, filepath.Join(t.TempDir(), "split.db"))
	ctx := context.Background()
	if _, err := r.ExecContext(ctx, `CREATE TABLE t (v TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	// A write that arrives through the read side (here an INSERT ... RETURNING
	// issued as a query) must fail rather than take the write lock.
	var v string
	err := r.Reader().QueryRowContext(ctx, `INSERT INTO t (v) VALUES ('x') RETURNING v`).Scan(&v)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "readonly") {
		t.Fatalf("write through the reader = %v, want a read-only refusal", err)
	}
}

// A long read on the read pool must not hold up the writer or other readers:
// the reason the pool exists.
func TestRoutedReaderRunsBesideAnOpenReadTransaction(t *testing.T) {
	r := openSplitPool(t, filepath.Join(t.TempDir(), "split.db"))
	ctx := context.Background()
	if _, err := r.ExecContext(ctx, `CREATE TABLE t (v INTEGER NOT NULL); INSERT INTO t (v) VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	held, err := r.Reader().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Rollback() //nolint:errcheck
	var n int
	if err := held.QueryRowContext(ctx, `SELECT COUNT(*) FROM t`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("held read = %d, %v", n, err)
	}
	deadline, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := r.ExecContext(deadline, `INSERT INTO t (v) VALUES (2)`); err != nil {
		t.Fatalf("writer blocked behind an open read: %v", err)
	}
	if err := r.Reader().QueryRowContext(deadline, `SELECT COUNT(*) FROM t`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("second reader = %d, %v; want 2 beside the held snapshot", n, err)
	}
}

// Test-mode requests keep reaching the leased test pool through the reader;
// a read pool must never leak primary data into an isolated run.
func TestRoutedReaderFollowsTheTestLease(t *testing.T) {
	dir := t.TempDir()
	primaryPath := filepath.Join(dir, "primary.db")
	testPath := filepath.Join(dir, "test.db")
	seedPool(t, primaryPath, "primary")
	seedPool(t, testPath, "test")
	r := openSplitPool(t, primaryPath)
	if err := r.InstallTestPool(context.Background(), testPath, "lease-reader", 0); err != nil {
		t.Fatalf("install: %v", err)
	}
	read := func(ctx context.Context) string {
		var v string
		if err := r.Reader().QueryRowContext(ctx, `SELECT v FROM t LIMIT 1`).Scan(&v); err != nil {
			t.Fatalf("reader scan: %v", err)
		}
		return v
	}
	if got := read(context.Background()); got != "primary" {
		t.Fatalf("production read = %q, want primary", got)
	}
	if got := read(database.WithTestMode(context.Background())); got != "test" {
		t.Fatalf("test-mode read = %q, want test", got)
	}
}

func TestRoutedReaderWithoutReadPoolUsesThePrimary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "single.db")
	seedPool(t, path, "only")
	r, err := openSQLitePool(t, path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if r.HasReadPool() {
		t.Fatal("no ReadDSN must mean no read pool")
	}
	var v string
	if err := r.Reader().QueryRowContext(context.Background(), `SELECT v FROM t`).Scan(&v); err != nil || v != "only" {
		t.Fatalf("reader without pool = %q, %v", v, err)
	}
}
