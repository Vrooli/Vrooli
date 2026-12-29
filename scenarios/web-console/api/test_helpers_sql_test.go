package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/database"

	_ "modernc.org/sqlite"
)

// setupTestDB creates a temporary SQLite database with schema and seed data.
// The database is automatically cleaned up when the test finishes.
func setupTestDB(t *testing.T) *sql.DB {
	t.Helper()

	return setupTestDBAt(t, filepath.Join(t.TempDir(), "test.db"))
}

func openTestSQLite(t *testing.T, dbPath string) *sql.DB {
	t.Helper()
	dsn := "file:" + dbPath + "?_pragma=foreign_keys(ON)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	t.Cleanup(func() { db.Close() })

	return db
}

func setupTestDBAt(t *testing.T, dbPath string) *sql.DB {
	t.Helper()
	db := openTestSQLite(t, dbPath)
	// Load and execute schema
	schemaPath := filepath.Join(findRepoRoot(t), "scenarios", "web-console", "api", "internal", "sessions", "schema.sql")
	schema, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatalf("read schema.sql: %v", err)
	}
	if _, err := db.Exec(string(schema)); err != nil {
		t.Fatalf("exec schema.sql: %v", err)
	}
	if err := ensureNativeEventIdentityIndex(context.Background(), db); err != nil {
		t.Fatalf("ensure native identity test index: %v", err)
	}

	// Load and execute seed
	seedPath := filepath.Join(findRepoRoot(t), "scenarios", "web-console", "api", "internal", "sessions", "seed.sql")
	seed, err := os.ReadFile(seedPath)
	if err != nil {
		t.Fatalf("read seed.sql: %v", err)
	}
	if _, err := db.Exec(string(seed)); err != nil {
		t.Fatalf("exec seed.sql: %v", err)
	}

	return db
}

// findRepoRoot walks up from the current working directory to find the Vrooli
// repo root (identified by the presence of a CLAUDE.md file).
func findRepoRoot(t *testing.T) string {
	t.Helper()

	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}

	for {
		if _, err := os.Stat(filepath.Join(dir, "CLAUDE.md")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not find repo root (no CLAUDE.md found)")
		}
		dir = parent
	}
}

func useIsolatedSessionState(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "session-state")
	t.Setenv("WC_SESSION_STATE_ROOT", root)
	return root
}

// repoSchemaProviders loads schema.sql + seed.sql from the repo, in the same
// order production uses. initSchema itself resolves them relative to the
// running executable, which under `go test` is a binary in a temp build dir.
func repoSchemaProviders(t *testing.T) []database.SchemaProvider {
	t.Helper()
	root := findRepoRoot(t)
	var providers []database.SchemaProvider
	for _, name := range []string{"schema.sql", "seed.sql"} {
		content, err := os.ReadFile(
			filepath.Join(root, "scenarios", "web-console", "api", "internal", "sessions", name),
		)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		text := string(content)
		providers = append(providers, database.SchemaProviderFunc(func() string { return text }))
	}
	return providers
}
