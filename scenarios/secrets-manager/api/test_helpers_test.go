package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
)

func newJSONFixtureRequest(t *testing.T, method, path string, body any) *http.Request {
	t.Helper()
	var payload bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&payload).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	request := httptest.NewRequestWithContext(t.Context(), method, path, &payload)
	request.Header.Set("Content-Type", "application/json")
	return request
}

func openDesktopTestDatabase(t *testing.T) *database.RoutedDB {
	t.Helper()
	t.Setenv("APP_DATA_DIR", t.TempDir())
	db, err := openDesktopDatabase(t.Context())
	if err != nil {
		t.Fatalf("open desktop test database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// setupTestLogger initializes the logger for testing
func setupTestLogger() func() {
	// Initialize the package-level logger if not already initialized
	if logger == nil {
		logger = NewLogger("test")
	}
	// Save original logger output and redirect to discard during tests
	originalOutput := log.Writer()
	log.SetOutput(io.Discard)
	return func() {
		log.SetOutput(originalOutput)
	}
}

func liveRepoRoot(t *testing.T) string {
	t.Helper()
	if root, ok := findRepoRootFrom(filepath.Clean(mustGetwd(t))); ok {
		return root
	}
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	if root, ok := findRepoRootFrom(filepath.Dir(filename)); ok {
		return root
	}
	t.Fatalf("could not locate repository root from %q", filename)
	return ""
}

func mustGetwd(t *testing.T) string {
	t.Helper()
	workingDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}
	return workingDir
}

func findRepoRootFrom(start string) (string, bool) {
	current, err := filepath.Abs(start)
	if err != nil {
		return "", false
	}
	for {
		if _, err := os.Stat(filepath.Join(current, ".vrooli", "repo-contract.json")); err == nil {
			return current, true
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", false
		}
		current = parent
	}
}

func newContractFixtureRepo(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	repoRoot := liveRepoRoot(t)

	contractData, err := os.ReadFile(filepath.Join(repoRoot, ".vrooli", "repo-contract.json"))
	if err != nil {
		t.Fatalf("read repo contract: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".vrooli"), 0o755); err != nil {
		t.Fatalf("mkdir .vrooli: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, ".vrooli", "repo-contract.json"), contractData, 0o644); err != nil {
		t.Fatalf("write repo contract: %v", err)
	}

	for _, dir := range []string{"templates", "scenarios", "resources", "packages", "cmd", "internal"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/secrets-manager-test\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}

	return root
}

func openPostgresTestDatabase(t *testing.T) *database.RoutedDB {
	t.Helper()

	connStr := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if connStr == "" {
		t.Skip("TEST_DATABASE_URL not set; database integration tests require an isolated PostgreSQL database")
	}

	db, err := sql.Open("postgres", connStr)
	if err != nil {
		t.Fatalf("open TEST_DATABASE_URL: %v", err)
	}

	routed := database.NewFromPrimary(db)
	t.Cleanup(func() { _ = routed.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping TEST_DATABASE_URL: %v", err)
	}

	if err := ensurePostgresSchema(ctx, routed); err != nil {
		t.Fatalf("initialize TEST_DATABASE_URL schema: %v", err)
	}
	return routed
}
