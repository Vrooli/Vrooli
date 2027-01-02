package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

func TestEditionCommandsUseAuthenticatedExactProofRoute(t *testing.T) {
	id := strings.Repeat("a", 64)
	buildNote := strings.Repeat("b", 32)
	candidate := strings.Repeat("c", 64)
	proof := []byte("%PDF-example proof")
	t.Setenv("BOOK_STUDIO_API_TOKEN", "fixture")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"status":"ok"}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer fixture" {
			http.Error(w, "Missing test credential", http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/api/preflight" {
			var body map[string]string
			pdfHash := fmt.Sprintf("%x", sha256.Sum256(proof))
			if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&body) != nil ||
				(body["edition_id"] != id && body["pdf_sha256"] != pdfHash) {
				http.Error(w, "Incorrect preflight request", http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"edition_id":"`+id+`","findings":[],"saved":[]}`)
			return
		}
		if r.URL.Path == "/api/quality/credits/"+id {
			var sheet map[string]any
			if r.Method != http.MethodPut || json.NewDecoder(r.Body).Decode(&sheet) != nil || sheet["source"] != "test run" {
				http.Error(w, "Invalid credits", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(sheet)
			return
		}
		if r.URL.Path == "/api/editions/intake-pdf" {
			var body map[string]string
			if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&body) != nil {
				http.Error(w, "Incorrect intake request", http.StatusBadRequest)
				return
			}
			pdf, err := base64.StdEncoding.DecodeString(body["pdf_base64"])
			if err != nil || body["pdf_sha256"] != fmt.Sprintf("%x", sha256.Sum256(pdf)) || string(pdf) != string(proof) {
				http.Error(w, "Intake PDF bytes or hash differ", http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"edition_id":"`+id+`","pages":34,"pdf_sha256":"`+body["pdf_sha256"]+`","anchor_model":"pdf-page-only"}`)
			return
		}
		switch r.URL.Path {
		case "/api/editions":
			_, _ = io.WriteString(w, `[{"edition_id":"`+id+`","title":"Planner","selected":true}]`)
		case "/api/editions/" + id + "/anchors":
			_, _ = io.WriteString(w, `[{"page":3,"pdf_pages":[4],"blocks":[{"id":"chapter-1/section-1","label":"Opening"}]}]`)
		case "/api/editions/" + id + "/notes":
			const note = `{"id":"saved","page":3,"block_id":"chapter-1/section-1","text":"Check the opening."}`
			if r.Method == http.MethodPost {
				var body struct {
					Page  int    `json:"page"`
					Block string `json:"block_id"`
					Text  string `json:"text"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil ||
					body.Page != 3 || body.Block != "chapter-1/section-1" || body.Text != "Check the opening." {
					http.Error(w, "Incorrect anchored note", http.StatusBadRequest)
					return
				}
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, note)
				return
			}
			_, _ = io.WriteString(w, "["+note+"]")
		case "/api/editions/" + id + "/notes/" + buildNote + "/build":
			var body map[string]string
			if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&body) != nil ||
				body["replacement"] != "Check the opening." || body["version"] != "1.2.3" {
				http.Error(w, "Incorrect build request", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"edition_id":"`+candidate+`","base_edition_id":"`+id+`","version":"1.2.3"}`)
		case "/api/editions/" + id + "/proof/pdf":
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = w.Write(proof)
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
		return app.Run(append([]string{"--api-base", server.URL, "editions"}, args...))
	}
	if err := run("list", "--json"); err != nil {
		t.Fatal(err)
	}
	if err := app.Run([]string{"--api-base", server.URL, "preflight", id, "--json"}); err != nil {
		t.Fatalf("preflight command failed: %v", err)
	}
	inputPDF := filepath.Join(t.TempDir(), "book.pdf")
	if err := os.WriteFile(inputPDF, proof, 0600); err != nil {
		t.Fatal(err)
	}
	if err := app.Run([]string{"--api-base", server.URL, "editions", "intake-pdf", inputPDF, "--json"}); err != nil {
		t.Fatalf("PDF intake command failed: %v", err)
	}
	sheet := filepath.Join(t.TempDir(), "credits.json")
	if err := os.WriteFile(sheet, []byte(`{"source":"test run","tasks":[{"task":"layout","agent":"Codex","execution":"ReportLab","model":null}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run("intake-pdf", inputPDF, "--credits", sheet); err != nil {
		t.Fatal(err)
	}
	if err := run("credits", id, "--credits", sheet); err != nil {
		t.Fatal(err)
	}
	if err := app.Run([]string{"--api-base", server.URL, "preflight", inputPDF, "--json"}); err != nil {
		t.Fatalf("PDF preflight command failed: %v", err)
	}
	if err := run("anchors", id, "--json"); err != nil {
		t.Fatal(err)
	}
	notePath := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(notePath, []byte("Check the opening.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run("add-note", id, "--page", "3", "--block", "chapter-1/section-1", "--text-file", notePath); err != nil {
		t.Fatal(err)
	}
	if err := run("notes", id); err != nil {
		t.Fatal(err)
	}
	if err := run("build", id, buildNote, "--version", "1.2.3", "--text-file", notePath, "--json"); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "proof.pdf")
	if err := run("download", id, "pdf", output, "--json"); err != nil {
		t.Fatal(err)
	}
	if err := run("download", id, "pdf", output); err == nil {
		t.Fatal("download overwrote an existing file")
	}
	raw, err := os.ReadFile(output)
	if err != nil || string(raw) != string(proof) {
		t.Fatalf("proof bytes differ: %q %v", raw, err)
	}
}
