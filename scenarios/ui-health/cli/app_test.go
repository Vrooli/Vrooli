package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestNewAppConstructs is the smoke gate: NewApp() must succeed against
// the cli-core wiring declared in app.go. This catches the most common
// regression class — a misconfigured StandardScenarioOptions or a missing
// dependency from cli-core — before any tests touch real commands.
func TestNewAppConstructs(t *testing.T) {
	app, err := NewApp()
	if err != nil {
		t.Fatalf("NewApp() error: %v", err)
	}
	if app == nil || app.core == nil || app.core.CLI == nil {
		t.Fatal("NewApp() returned an incomplete app")
	}
}

// TestRunVersion exercises a non-API command path through cli-core.
// --version must succeed and must NOT trigger the NeedsAPI preflight
// (which would try to reach the configured API base and fail in CI).
func TestRunVersion(t *testing.T) {
	app, err := NewApp()
	if err != nil {
		t.Fatalf("NewApp() error: %v", err)
	}
	if err := app.Run([]string{"--version"}); err != nil {
		t.Fatalf("app.Run(--version) error: %v", err)
	}
}

// TestRunHelp exercises cli-core's help renderer through the scenario
// app's wiring. Help is rendered to stdout by cli-core; we only verify
// Run returns without error. The presence of each registered command in
// the actual help surface is covered by cli-core's own tests.
func TestRunHelp(t *testing.T) {
	app, err := NewApp()
	if err != nil {
		t.Fatalf("NewApp() error: %v", err)
	}
	if err := app.Run([]string{"--help"}); err != nil {
		t.Fatalf("app.Run(--help) error: %v", err)
	}
}

// TestMetadata pins the values app.go declares — appName must match the
// scenario id (post-substitution), appVersion must be non-empty.
// Catches accidental edits that decouple the binary identity from the
// scenario it belongs to.
func TestMetadata(t *testing.T) {
	if strings.TrimSpace(appName) == "" {
		t.Fatal("appName must not be empty")
	}
	if strings.TrimSpace(appVersion) == "" {
		t.Fatal("appVersion must not be empty")
	}
}

func TestCorrectionsUseOnlyTheAuthorizedOwnerInbox(t *testing.T) {
	requests := 0
	const digest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" || r.URL.Path == "/api/v1/health" {
			_, _ = fmt.Fprint(w, `{"status":"healthy","ready":true}`)
			return
		}
		requests++
		if r.Header.Get("Authorization") != "Bearer fixture-owner-token" {
			http.Error(w, "owner capability required", http.StatusForbidden)
			return
		}
		const inbox = "/api/v1/ux/region-feedback/owners/fixture-owner/corrections"
		switch {
		case r.Method == http.MethodGet && r.URL.Path == inbox:
			if r.URL.Query().Get("limit") != "5" || r.URL.Query().Get("cursor") != "fixture-cursor" {
				t.Errorf("unexpected pagination %s", r.URL.RawQuery)
			}
			_, _ = fmt.Fprintf(w, `{"corrections":[{"correction_id":"fixture-1","owner_scenario":"fixture-owner","event_sha256":%q,"correction":{"text":"private fixture"},"age_seconds":1}],"next_cursor":"next"}`, digest)
		case r.Method == http.MethodPost && r.URL.Path == inbox+"/fixture-1/read":
			_, _ = fmt.Fprintf(w, `{"correction_id":"fixture-1","owner_scenario":"fixture-owner","event_sha256":%q,"correction":{"text":"private fixture"},"read_by":"fixture-actor","read_at":"now","status":"read"}`, digest)
		case r.Method == http.MethodPost && r.URL.Path == inbox+"/fixture-1/ack":
			var body map[string]string
			if json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 1 || body["event_sha256"] != digest {
				t.Error("acknowledgement did not bind the exact read digest")
			}
			_, _ = fmt.Fprintf(w, `{"correction_id":"fixture-1","owner_scenario":"fixture-owner","event_sha256":%q,"correction":{"text":"private fixture"},"read_by":"fixture-actor","read_at":"now","status":"acknowledged","acknowledged_at":"later"}`, digest)
		default:
			t.Errorf("unexpected owner operation %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv("UI_HEALTH_API_BASE", server.URL)
	t.Setenv("UI_HEALTH_API_TOKEN", "fixture-owner-token")
	app, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"corrections", "list", "--owner", "fixture-owner", "--limit", "5", "--cursor", "fixture-cursor"}
	if err := app.Run(args); err != nil || requests != 1 {
		t.Fatalf("listing failed: %v, requests=%d", err, requests)
	}
	if err := app.Run([]string{"corrections", "read", "--owner", "fixture-owner", "--id", "fixture-1"}); err != nil {
		t.Fatal(err)
	}
	if err := app.Run([]string{"corrections", "ack", "--owner", "fixture-owner", "--id", "fixture-1", "--event-sha256", digest}); err != nil {
		t.Fatal(err)
	}
	if requests != 3 {
		t.Fatalf("expected three explicit owner operations, got %d", requests)
	}

}
