package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/database"
)

func TestVulnerabilityStatusUsesSharedJSONResponse(t *testing.T) {
	db, err := database.Open(context.Background(), database.Config{
		Driver: database.DriverSQLite,
		DSN:    "file:" + filepath.Join(t.TempDir(), "security-handlers.sqlite"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if _, err := db.ExecContext(context.Background(), `CREATE TABLE security_vulnerabilities (
		id TEXT PRIMARY KEY, status TEXT NOT NULL, assigned_to TEXT, resolved_at TEXT
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(context.Background(), `INSERT INTO security_vulnerabilities(id, status) VALUES($1, $2)`, "v-1", "open"); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/security/vulnerabilities/v-1/status", strings.NewReader(`{"status":"resolved","assigned_to":"analyst"}`))
	req = mux.SetURLVars(req, map[string]string{"id": "v-1"})
	resp := httptest.NewRecorder()
	NewSecurityHandlers(db, nil).VulnerabilityStatus(resp, req)

	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", resp.Code, resp.Body.String())
	}
	if got := resp.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", got)
	}
	var body struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.ID != "v-1" || body.Status != "resolved" {
		t.Fatalf("body = %+v, want id v-1 and status resolved", body)
	}
}
