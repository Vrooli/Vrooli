package main

import (
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestQualityCommandsUseAuthenticatedRoutes(t *testing.T) {
	edition := strings.Repeat("a", 64)
	finding := strings.Repeat("b", 32)
	var posted []map[string]any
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
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["edition_id"] != edition {
				http.Error(w, "bad finding", http.StatusBadRequest)
				return
			}
			posted = append(posted, body)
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
	// A message may carry only ratings and marks; facets keep their order.
	if err := run("add", edition, "--facet", "cover,typography", "--ratings", "overall=6, cover=4",
		"--marks", `[{"type":"cover","cover":"v1","point":{"x":0.5,"y":0.25}}]`); err != nil {
		t.Fatal(err)
	}
	if err := run("add", edition, "--ratings", "cover"); err == nil || !strings.Contains(err.Error(), "aspect=score") {
		t.Fatalf("malformed --ratings error = %v", err)
	}
	if len(posted) != 2 {
		t.Fatalf("posted %d findings, want 2: %v", len(posted), posted)
	}
	if facets, _ := posted[0]["facets"].([]any); len(facets) != 1 || facets[0] != "cover" || posted[0]["statement"] != "Cover title is too small." {
		t.Fatalf("text finding body = %v", posted[0])
	}
	message := posted[1]
	facets, _ := message["facets"].([]any)
	ratings, _ := message["ratings"].(map[string]any)
	marks, _ := message["marks"].([]any)
	if _, hasStatement := message["statement"]; hasStatement || len(facets) != 2 || facets[1] != "typography" ||
		ratings["overall"] != float64(6) || ratings["cover"] != float64(4) || len(marks) != 1 {
		t.Fatalf("message body = %v", message)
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
	if err := run("batch", "--limit", "2", "--json"); err != nil {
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

func TestQualityAttachUploadsToRootAttachmentRoute(t *testing.T) {
	edition := strings.Repeat("a", 64)
	content := []byte("review image bytes")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			_, _ = io.WriteString(w, `{"status":"ok"}`)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/api/quality/attachments" || r.URL.Query().Get("edition") != edition {
			http.Error(w, "wrong attachment route", http.StatusNotFound)
			return
		}
		mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "multipart/form-data" {
			http.Error(w, "not multipart", http.StatusBadRequest)
			return
		}
		reader := multipart.NewReader(r.Body, params["boundary"])
		part, err := reader.NextPart()
		if err != nil || part.FormName() != "file" || part.FileName() != "review.png" {
			http.Error(w, "wrong file part", http.StatusBadRequest)
			return
		}
		got, err := io.ReadAll(part)
		if err != nil || string(got) != string(content) {
			http.Error(w, "wrong file content", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":"attachment-1","edition_id":"`+edition+`","name":"review.png","media_type":"image/png","size":18,"sha256":"abc"}`)
	}))
	defer server.Close()

	path := filepath.Join(t.TempDir(), "review.png")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	app, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Run([]string{"--api-base", server.URL, "quality", "attach", edition, "--file", path}); err != nil {
		t.Fatalf("quality attach: %v", err)
	}
}
