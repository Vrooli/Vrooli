package main

import (
	"testing"

	"github.com/vrooli/scenarios/api-library/api/internal/testutil"
)

func TestUpdateAPIVersionCreatesOneDetailedHistoryRow(t *testing.T) {
	env := setupTestEnvironment(t)
	api := setupTestAPI(t, env.DB, "Version History")

	response := callHandler(t, env.Router.ServeHTTP, testutil.Request{
		Method: "POST",
		Path:   "/api/v1/apis/" + api.API.ID + "/versions",
		Body: map[string]any{
			"version":          "2.0.0",
			"change_summary":   "Reworked authentication",
			"breaking_changes": true,
		},
	})
	if response.Code != 204 {
		t.Fatalf("version update status = %d, want 204: %s", response.Code, response.Body.String())
	}

	var count int
	var version, summary string
	var breaking bool
	err := env.DB.QueryRow(`
		SELECT count(*), max(version), max(change_summary), bool_or(breaking_changes)
		FROM api_versions WHERE api_id = $1
	`, api.API.ID).Scan(&count, &version, &summary, &breaking)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 || version != "2.0.0" || summary != "Reworked authentication" || !breaking {
		t.Fatalf("history = count:%d version:%q summary:%q breaking:%t", count, version, summary, breaking)
	}

	// Repeating the current version must be idempotent and add no history row.
	response = callHandler(t, env.Router.ServeHTTP, testutil.Request{
		Method: "POST",
		Path:   "/api/v1/apis/" + api.API.ID + "/versions",
		Body: map[string]any{
			"version":          "2.0.0",
			"change_summary":   "Should be ignored",
			"breaking_changes": false,
		},
	})
	if response.Code != 204 {
		t.Fatalf("idempotent version update status = %d, want 204", response.Code)
	}
	if err := env.DB.QueryRow("SELECT count(*) FROM api_versions WHERE api_id = $1", api.API.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("idempotent update history count = %d, want 1", count)
	}
}
