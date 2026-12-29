package storage

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func TestSQLiteLiveReadOnlyDSNAtReadsCommittedWALAndRejectsWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "live.db")
	writerDSN, err := SQLiteDSNAt(path, SQLiteTuning{})
	if err != nil {
		t.Fatalf("SQLiteDSNAt: %v", err)
	}
	writer, err := sql.Open("sqlite", writerDSN)
	if err != nil {
		t.Fatalf("open writer: %v", err)
	}
	defer writer.Close()
	if _, err := writer.Exec(`CREATE TABLE entries (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatalf("create table: %v", err)
	}
	if _, err := writer.Exec(`INSERT INTO entries VALUES (7)`); err != nil {
		t.Fatalf("insert row: %v", err)
	}
	walInfo, err := os.Stat(path + "-wal")
	if err != nil || walInfo.Size() == 0 {
		t.Fatalf("writer should retain committed rows in WAL, stat=%v err=%v", walInfo, err)
	}

	readerDSN, err := SQLiteLiveReadOnlyDSNAt(path)
	if err != nil {
		t.Fatalf("SQLiteLiveReadOnlyDSNAt: %v", err)
	}
	for _, want := range []string{"mode=ro", "query_only(1)", "busy_timeout(10000)"} {
		if !strings.Contains(readerDSN, want) {
			t.Fatalf("expected %q in %s", want, readerDSN)
		}
	}
	if strings.Contains(readerDSN, "immutable=1") || strings.Contains(readerDSN, "nolock=1") {
		t.Fatalf("live read-only pool must participate in SQLite locking: %s", readerDSN)
	}
	reader, err := sql.Open("sqlite", readerDSN)
	if err != nil {
		t.Fatalf("open reader: %v", err)
	}
	defer reader.Close()
	var id int
	if err := reader.QueryRow(`SELECT id FROM entries`).Scan(&id); err != nil || id != 7 {
		t.Fatalf("read committed WAL row = %d, err=%v", id, err)
	}
	if _, err := reader.Exec(`INSERT INTO entries VALUES (8)`); err == nil {
		t.Fatal("read-only pool accepted a write")
	}
}

func TestSQLiteLiveReadOnlyDSNAtDoesNotCreateMissingPaths(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "absent", "owner.db")
	dsn, err := SQLiteLiveReadOnlyDSNAt(missing)
	if err != nil {
		t.Fatalf("build read-only DSN: %v", err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("sql.Open should be lazy: %v", err)
	}
	defer db.Close()
	if err := db.Ping(); err == nil {
		t.Fatal("read-only DSN unexpectedly opened a missing database")
	}
	if _, err := os.Stat(filepath.Dir(missing)); err == nil {
		t.Fatal("building or opening the read-only DSN created a directory")
	}
	if _, err := SQLiteLiveReadOnlyDSNAt("file:/tmp/owner.db?mode=ro"); err == nil {
		t.Fatal("expected an assembled DSN to be rejected")
	}
}

func TestSQLiteReadOnlyDSNAtReadsCommittedWALAndRejectsWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owner.db")
	writerDSN, err := SQLiteDSNAt(path, SQLiteTuning{})
	if err != nil {
		t.Fatal(err)
	}
	writer, err := sql.Open("sqlite", writerDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	if _, err := writer.Exec(`CREATE TABLE entries (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Exec(`INSERT INTO entries VALUES (7)`); err != nil {
		t.Fatal(err)
	}
	w, err := os.Stat(path + "-wal")
	if err != nil || w.Size() == 0 {
		t.Fatalf("expected committed WAL content, stat=%v err=%v", w, err)
	}
	readerDSN, err := SQLiteReadOnlyDSNAt(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(readerDSN, "immutable=1") || strings.Contains(readerDSN, "nolock=1") {
		t.Fatalf("live WAL inspection must read current data under normal locks: %s", readerDSN)
	}
	reader, err := sql.Open("sqlite", readerDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	var id int
	if err := reader.QueryRow(`SELECT id FROM entries`).Scan(&id); err != nil || id != 7 {
		t.Fatalf("read committed WAL row: id=%d err=%v", id, err)
	}
	if _, err := reader.Exec(`INSERT INTO entries VALUES (8)`); err == nil {
		t.Fatal("read-only inspection accepted a write")
	}
}

func TestSQLiteDSNAtOpensPathsWithURIQueryAndFragmentCharacters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "literal?#.db")
	dsn, err := SQLiteDSNAt(path, SQLiteTuning{})
	if err != nil {
		t.Fatalf("SQLiteDSNAt: %v", err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open special-character path: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE entries (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatalf("write special-character path: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO entries VALUES (1)`); err != nil {
		t.Fatalf("insert special-character path: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("SQLite did not create the requested path %q: %v", path, err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	for name, build := range map[string]func(string) (string, error){
		"live read-only": SQLiteLiveReadOnlyDSNAt,
		"inspection":     SQLiteReadOnlyDSNAt,
	} {
		t.Run(name, func(t *testing.T) {
			readerDSN, err := build(path)
			if err != nil {
				t.Fatalf("build DSN: %v", err)
			}
			reader, err := sql.Open("sqlite", readerDSN)
			if err != nil {
				t.Fatalf("open reader: %v", err)
			}
			defer reader.Close()
			var count int
			if err := reader.QueryRow(`SELECT count(*) FROM entries`).Scan(&count); err != nil || count != 1 {
				t.Fatalf("read special-character path with DSN %q: count=%d err=%v", readerDSN, count, err)
			}
		})
	}
}

func TestSQLiteSecureDeleteIsOptIn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalog.db")
	defaults, err := SQLiteDSNAt(path, SQLiteTuning{})
	if err != nil || strings.Contains(defaults, "secure_delete") {
		t.Fatalf("default changed: %s, %v", defaults, err)
	}
	dsn, err := SQLiteDSNAt(path, SQLiteTuning{SecureDelete: true, Synchronous: "FULL"})
	if err != nil || !strings.Contains(dsn, "_pragma=secure_delete(ON)") {
		t.Fatalf("missing secure_delete: %s, %v", dsn, err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for key, want := range map[string]int{"secure_delete": 1, "synchronous": 2} {
		var value int
		if err := db.QueryRow("PRAGMA " + key).Scan(&value); err != nil || value != want {
			t.Fatalf("%s=%d expected %d err=%v", key, value, want, err)
		}
	}
}
