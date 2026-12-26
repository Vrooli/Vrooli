package database

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/storage"
)

func TestCatalogMovesWithCommittedWALAndNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	old, destination := filepath.Join(dir, "old.db"), filepath.Join(dir, "data", "image-tools.db")
	db, err := sql.Open("sqlite", old)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("PRAGMA journal_mode=WAL; CREATE TABLE photo(id TEXT); INSERT INTO photo VALUES('first');"); err != nil {
		t.Fatal(err)
	}
	if err = adoptCatalog(context.Background(), old, destination); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(old); err != nil {
		t.Fatal("original catalog was removed")
	}
	if _, err = db.Exec("INSERT INTO photo VALUES('unrelated')"); err != nil {
		t.Fatal(err)
	}
	if err = adoptCatalog(context.Background(), old, destination); err != nil {
		t.Fatal(err)
	}
	out, err := sql.Open("sqlite", destination)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	var n int
	if err = out.QueryRow("SELECT count(*) FROM photo").Scan(&n); err != nil || n != 1 {
		t.Fatalf("lost committed rows or overwrote canonical copy: count=%d err=%v", n, err)
	}
}

func TestCatalogConfigPreservesPrivateWriterAndReadOnlyBrowser(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_STORAGE_ROOT", root)
	t.Setenv("VROOLI_STORAGE_NAMESPACE", "image-tools_catalogtest")
	ctx := t.Context()
	paths := storage.Paths{DataDir: filepath.Join(root, "test-data")}
	cfg, err := CatalogConfig(ctx, paths)
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if db.Stats().MaxOpenConnections != 1 || !db.HasReadPool() {
		t.Fatal("expected a single writer and a read pool")
	}
	if _, err = os.Stat(filepath.Join(paths.DataDir, "image-tools.db")); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]int{"secure_delete": 1, "synchronous": 2, "foreign_keys": 1} {
		var observed int
		if err = db.QueryRowContext(ctx, "PRAGMA "+key).Scan(&observed); err != nil || observed != want {
			t.Fatalf("writer %s=%d want %d, err %v", key, observed, want, err)
		}
	}
	if _, err = db.ExecContext(ctx, "CREATE TABLE items(id INTEGER); INSERT INTO items VALUES (1)"); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = db.Reader().QueryRowContext(ctx, "SELECT COUNT(*) FROM items").Scan(&count); err != nil || count != 1 {
		t.Fatalf("reader did not observe the commit: count=%d err=%v", count, err)
	}
	if err = db.Reader().QueryRowContext(ctx, "DELETE FROM items RETURNING id").Scan(&count); err == nil {
		t.Fatal("reader deleted an item")
	}
}
