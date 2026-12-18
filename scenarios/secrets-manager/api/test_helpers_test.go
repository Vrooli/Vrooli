package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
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
