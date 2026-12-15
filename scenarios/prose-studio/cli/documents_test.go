package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExportWaitsForSelectedDraftAndInspectsActualBytes(t *testing.T) {
	const pdf = "%PDF-1.4\nfixture bytes"
	var reads, renders, matches int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health", "/api/v1/health":
			io.WriteString(w, `{"status":"healthy"}`)
		case "/api/v1/studio/runs/job":
			if r.Method != "GET" {
				t.Error("unexpected run mutation")
			}
			reads++
			if reads == 1 {
				io.WriteString(w, `{"id":"job","status":"queued"}`)
				return
			}
			io.WriteString(w, `{"id":"job","status":"done","drafts":["First","Second"],"situation":{"id":"my-resume","readerProfile":"resume"},"material":{"opening":{"id":"abc","title":"Dev","company":"Studio","description":"Go and SQL"}}}`)
		case "/api/v1/formats/export":
			renders++
			var input map[string]string
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input["text"] != "Second" || input["style"] != "resume" || input["format"] != "pdf" {
				t.Errorf("unexpected export %#v", input)
			}
			w.Header().Set("Content-Type", "application/pdf")
			io.WriteString(w, pdf)
		case "/api/v1/formats/import":
			f, _, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
				return
			}
			defer f.Close()
			raw, err := io.ReadAll(f)
			if err != nil || string(raw) != pdf || r.URL.Query().Get("view") != "reader" {
				t.Error("did not inspect exported bytes")
			}
			if r.PostFormValue("draft") != "Second" {
				t.Error("expected selected draft for comparison")
			}
			io.WriteString(w, `{"text":"Reader copy","draftComparison":{"matches":false,"position":1,"draft":"Second","reader":"Reader"}}`)
		case "/api/v1/inspection/resume/match":
			var pair map[string]string
			want := "Go and SQL"
			if matches == 1 {
				want = "Python"
			}
			if err := json.NewDecoder(r.Body).Decode(&pair); err != nil || len(pair) != 2 || pair["resume"] != "Reader copy" || pair["job"] != want {
				t.Errorf("wrong comparison %#v", pair)
			}
			matches++
			io.WriteString(w, `{"score":50}`)
		case "/api/v1/inspection/analyze", "/api/v1/inspection/resume/parse":
			var input map[string]any
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input["text"] != "Reader copy" || input["consentExternal"] != nil {
				t.Error("wrong text or consent")
			}
			io.WriteString(w, `{"readerText":"Reader copy","wordCount":2}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	out := filepath.Join(t.TempDir(), "letter.pdf")
	run := func(extra ...string) error {
		app, err := NewApp()
		if err != nil {
			return err
		}
		return app.Run(append([]string{"--api-base", server.URL, "write", "export", "job", "--version", "2", "--wait", "--timeout", "5s", "--out", out}, extra...))
	}
	require.NoError(t, run())
	data, err := os.ReadFile(out)
	require.NoError(t, err)
	require.Equal(t, pdf, string(data))
	info, err := os.Stat(out)
	require.NoError(t, err)
	require.Zero(t, info.Mode().Perm()&0077)
	require.ErrorContains(t, run(), "already exists")
	require.Equal(t, 2, reads)
	require.Equal(t, 1, renders)
	require.Equal(t, 1, matches)
	override := filepath.Join(t.TempDir(), "role.txt")
	require.NoError(t, os.WriteFile(override, []byte("Python"), 0600))
	out = filepath.Join(t.TempDir(), "override.pdf")
	require.NoError(t, run("--job-file", override))
	require.Equal(t, 2, matches)
}

func TestReviewIsLocalAndIsolatesSelectedDraft(t *testing.T) {
	var requests []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health", "/api/v1/health":
			io.WriteString(w, `{"status":"healthy"}`)
		case "/api/v1/studio/runs/job":
			io.WriteString(w, `{"id":"job","status":"done","drafts":["private","**Second**"],"request":{"message":"private"},"situation":{"id":"custom","readerProfile":"cover-letter"},"material":{"opening":{"description":"private"}}}`)
		case "/api/v1/inspection/analyze":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			requests = append(requests, body)
			io.WriteString(w, `{"wordCount":1,"providers":[{"name":"demo","available":true}]}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	run := func(args ...string) error {
		app, err := NewApp()
		require.NoError(t, err)
		return app.Run(append([]string{"--api-base", server.URL, "write", "review", "job", "--version", "2"}, args...))
	}
	require.Error(t, run("--detector", "demo"))
	require.Error(t, run("--consent-external"))
	require.Error(t, run("--wait", "--consent-external", "--detector", "demo"))
	require.Empty(t, requests)
	require.NoError(t, run("--wait"))
	require.NoError(t, run("--detector", "demo", "--detector", "other", "--consent-external", "--json"))
	require.NoError(t, run())
	local := map[string]any{"draft": "**Second**", "situation": "cover-letter", "consentExternal": false, "detectors": []any{}}
	require.Equal(t, []map[string]any{local, {"draft": "**Second**", "situation": "cover-letter", "consentExternal": true, "detectors": []any{"demo", "other"}}, local}, requests)
}
