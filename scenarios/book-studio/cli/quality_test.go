package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestQualityCommandsUseAuthenticatedRoutes(t *testing.T) {
	edition := strings.Repeat("a", 64)
	finding := strings.Repeat("b", 32)
	t.Setenv("BOOK_STUDIO_API_TOKEN", "fixture")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"status":"ok"}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer fixture" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/api/quality/snapshots" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"count":1,"snapshots":[{"edition_id":"`+edition+`","title":"Book","version":"0.1.0","template_id":"novel","posture":"adaptive","audit_passed":true,"unknown_count":0}]}`)
		case r.URL.Path == "/api/quality/check/"+edition && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"edition_id":"`+edition+`","status":"warn","own_count":0,"shared_count":0}`)
		case r.URL.Path == "/api/quality/causes" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"schema_version":1,"count":1,"open_findings":1,"blockers":0,"causes":[{"key":"class:style-data","label":"Style data","owner":"asset-generation","open_findings":1,"blockers":0,"high_severities":1,"affected_edition_count":2}]}`)
		case r.URL.Path == "/api/quality/verify/"+finding && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"finding_id":"`+finding+`","status":"ready_for_review"}`)
		case r.URL.Path == "/api/quality/compare/"+edition+"/"+strings.Repeat("c", 64) && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"summary":"1 changed feature(s)"}`)
		case r.URL.Path == "/api/quality/findings/"+finding && r.Method == http.MethodPatch:
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, "bad patch", http.StatusBadRequest)
				return
			}
			links, _ := body["linked_editions"].([]any)
			if len(links) != 1 || links[0] != strings.Repeat("c", 64) {
				http.Error(w, "missing linked editions", http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"id":"`+finding+`"}`)
		case r.URL.Path == "/api/quality/findings" && r.Method == http.MethodPost:
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["edition_id"] != edition || body["facet"] != "cover" {
				http.Error(w, "bad finding", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"`+finding+`"}`)
		case r.URL.Path == "/api/quality/findings/"+finding+"/propagation" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"finding_id":"`+finding+`","count":1,"candidates":[{"edition_id":"`+strings.Repeat("c", 64)+`","title":"Other","version":"0.2.0","score":4.5,"why":"shared cover style: x","open_findings":0}]}`)
		case r.URL.Path == "/api/quality/trust" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"totals":{"editions":1,"findings":0,"open_findings":0,"blockers":0},"dimensions":{}}`)
		case r.URL.Path == "/api/quality/sync" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"count":1,"updated":1,"snapshots":[],"verdicts":{"created_count":1,"existing_count":0}}`)
		case r.URL.Path == "/api/quality/import-verdicts" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"schema_version":1,"created_count":1,"existing_count":0}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	app, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) error {
		return app.Run(append([]string{"--api-base", server.URL, "quality"}, args...))
	}
	if err := run("snapshots", "--json"); err != nil {
		t.Fatal(err)
	}
	if err := run("add", edition, "Cover title is too small.", "--facet", "cover", "--severity", "high"); err != nil {
		t.Fatal(err)
	}
	if err := run("update", finding, "--linked-editions", strings.Repeat("c", 64)); err != nil {
		t.Fatal(err)
	}
	if err := run("propagate", finding); err != nil {
		t.Fatal(err)
	}
	if err := run("check", edition); err != nil {
		t.Fatal(err)
	}
	if err := run("causes"); err != nil {
		t.Fatal(err)
	}
	if err := run("verify", finding); err != nil {
		t.Fatal(err)
	}
	if err := run("compare", edition, strings.Repeat("c", 64)); err != nil {
		t.Fatal(err)
	}
	if err := run("trust", "--json"); err != nil {
		t.Fatal(err)
	}
	if err := run("import-verdicts"); err != nil {
		t.Fatal(err)
	}
	if err := run("sync", "--json"); err != nil {
		t.Fatal(err)
	}
}
