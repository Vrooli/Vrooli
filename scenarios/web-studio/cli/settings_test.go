package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSettingsAndReviewPayloadCLI(t *testing.T) {
	old := apiOverride
	defer func() { apiOverride = old }()
	seen := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen[r.Method+" "+r.URL.Path] = true
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/reviews":
			fmt.Fprint(w, `{"reviews":[],"summary":{}}`)
		case "GET /api/v1/settings/reviews", "GET /api/v1/settings/notifications":
			fmt.Fprint(w, `{"settings":{}}`)
		case "PUT /api/v1/settings/reviews":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["enabled"] != true || body["sessions"] != float64(2) || body["minutesPerItem"] != float64(5) || body["maxMinutes"] != float64(30) {
				t.Errorf("review settings body=%v err=%v", body, err)
			}
			fmt.Fprint(w, `{"settings":{}}`)
		case "PUT /api/v1/settings/notifications":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["created"] != true || body["updated"] != false || body["decisions"] != true {
				t.Errorf("notification settings body=%v err=%v", body, err)
			}
			fmt.Fprint(w, `{"created":true}`)
		case "GET /api/v1/review-payload":
			if r.URL.Query().Get("folder") != "/tmp/work folder" || r.URL.Query().Get("work") != "deliverable-1" {
				t.Errorf("review payload query=%s", r.URL.RawQuery)
			}
			fmt.Fprint(w, `{"items":[]}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.RequestURI())
		}
	}))
	defer srv.Close()
	commands := [][]string{
		{"reviews", "--json", "--api-url", srv.URL},
		{"settings", "reviews", "get", "--api-url", srv.URL},
		{"settings", "reviews", "set", "--enabled", "--notifications", "--sessions", "2", "--minutes-per-item", "5", "--max-minutes", "30", "--api-url", srv.URL},
		{"settings", "notifications", "get", "--api-url", srv.URL},
		{"settings", "notifications", "set", "--created", "--decisions", "--updated=false", "--api-url", srv.URL},
		{"review-payload", "/tmp/work folder", "--work", "deliverable-1", "--json", "--api-url", srv.URL},
	}
	for _, args := range commands {
		if err := run(args); err != nil {
			t.Fatalf("run(%v): %v", args, err)
		}
	}
	for _, route := range []string{"GET /api/v1/reviews", "GET /api/v1/settings/reviews", "PUT /api/v1/settings/reviews", "GET /api/v1/settings/notifications", "PUT /api/v1/settings/notifications", "GET /api/v1/review-payload"} {
		if !seen[route] {
			t.Errorf("command did not call %s", route)
		}
	}
}

func TestSettingsCLIRequiresCompleteValues(t *testing.T) {
	if err := cmdSettings([]string{"reviews", "set", "--enabled", "--notifications"}); err == nil {
		t.Fatal("expected missing review schedule values to fail")
	}
	if err := cmdSettings([]string{"notifications", "set", "--created"}); err == nil {
		t.Fatal("expected missing notification values to fail")
	}
}
