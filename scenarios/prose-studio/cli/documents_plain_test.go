package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func runProseCLI(t *testing.T, base, input string, args ...string) (string, error) {
	t.Helper()
	app, err := NewApp()
	require.NoError(t, err)
	outR, outW, err := os.Pipe()
	require.NoError(t, err)
	oldOut := os.Stdout
	os.Stdout = outW
	var oldIn *os.File
	var inFile *os.File
	if input != "" {
		inFile, err = os.CreateTemp(t.TempDir(), "stdin")
		require.NoError(t, err)
		_, err = inFile.WriteString(input)
		require.NoError(t, err)
		_, err = inFile.Seek(0, 0)
		require.NoError(t, err)
		oldIn = os.Stdin
		os.Stdin = inFile
	}
	runErr := app.Run(append([]string{"--api-base", base}, args...))
	if oldIn != nil {
		os.Stdin = oldIn
		require.NoError(t, inFile.Close())
	}
	require.NoError(t, outW.Close())
	os.Stdout = oldOut
	out, err := io.ReadAll(outR)
	require.NoError(t, err)
	require.NoError(t, outR.Close())
	return string(out), runErr
}

func serveDocumentHealth(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/health" && r.URL.Path != "/api/v1/health" {
		return false
	}
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"status":"healthy"}`)
	return true
}

func writeTestJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func TestExportRawTextFormatsInspectExactBytes(t *testing.T) {
	for _, tc := range []struct {
		name, ext, format string
		upload            bool
	}{
		{"txt", ".txt", "txt", false},
		{"md", ".md", "md", true},
	} {
		for _, viaStdin := range []bool{false, true} {
			name := tc.name
			if viaStdin {
				name += "-stdin"
			}
			t.Run(name, func(t *testing.T) {
				testRawTextExport(t, tc.ext, tc.format, viaStdin, tc.upload)
			})
		}
	}
}

func testRawTextExport(t *testing.T, ext, format string, viaStdin, upload bool) {
	t.Helper()
	draft := "  # Heading\n**Literal** [link](https://example.org)\n"
	stripped := strings.TrimSpace(draft)
	var exports, imports, analyses, statuses int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serveDocumentHealth(w, r) {
			return
		}
		switch r.URL.Path {
		case "/api/v1/studio/runs/job":
			if viaStdin {
				t.Error("stdin export read run status")
			}
			statuses++
			writeTestJSON(w, map[string]any{"id": "job", "status": "done", "drafts": []string{draft}})
		case "/api/v1/formats/export":
			exports++
			var input map[string]string
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input["format"] != format || input["text"] != draft {
				t.Errorf("unexpected export %#v", input)
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			io.WriteString(w, draft)
		case "/api/v1/formats/import":
			imports++
			if !upload {
				t.Error("plain .txt inspection must not upload")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			f, _, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
				return
			}
			raw, _ := io.ReadAll(f)
			_ = f.Close()
			if string(raw) != draft || r.URL.Query().Get("view") != "reader" || r.PostFormValue("draft") != "" {
				t.Error("raw Markdown was not inspected as returned bytes")
			}
			writeTestJSON(w, map[string]any{"text": stripped})
		case "/api/v1/inspection/analyze":
			analyses++
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			want := draft
			if upload {
				want = stripped
			}
			if body["text"] != want || body["consentExternal"] != nil {
				t.Errorf("wrong reader text %#v", body)
			}
			writeTestJSON(w, map[string]any{"readerText": stripped, "wordCount": 4})
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	out := filepath.Join(t.TempDir(), "export"+ext)
	args := []string{"write", "export", "-", "--out", out, "--json"}
	input := ""
	if !viaStdin {
		args = []string{"write", "export", "job", "--version", "1", "--wait", "--timeout", "5s", "--out", out, "--json"}
	} else {
		input = draft
	}
	stdout, err := runProseCLI(t, server.URL, input, args...)
	require.NoError(t, err)
	data, err := os.ReadFile(out)
	require.NoError(t, err)
	require.Equal(t, []byte(draft), data)
	info, err := os.Stat(out)
	require.NoError(t, err)
	require.Zero(t, info.Mode().Perm()&0077)
	var report map[string]any
	require.NoError(t, json.Unmarshal([]byte(stdout), &report))
	comparison, ok := report["draftComparison"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, true, comparison["matches"])
	analysis, ok := report["analysis"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, stripped, analysis["readerText"])
	require.Equal(t, float64(len(draft)), report["bytes"])
	require.Equal(t, 1, exports)
	require.Equal(t, 1, analyses)
	if upload {
		require.Equal(t, 1, imports)
	} else {
		require.Zero(t, imports)
	}
	if viaStdin {
		require.Zero(t, statuses)
	} else {
		require.Equal(t, 1, statuses)
	}
}

func TestCleanTextExportInspectsReturnedCopy(t *testing.T) {
	draft := "**Bold** and [link](https://example.org)\n\nNext"
	clean := "Bold and link\n\nNext\n"
	var exports, imports, analyses int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serveDocumentHealth(w, r) {
			return
		}
		switch r.URL.Path {
		case "/api/v1/studio/runs/job":
			writeTestJSON(w, map[string]any{"id": "job", "status": "done", "drafts": []string{draft}})
		case "/api/v1/formats/export":
			exports++
			var input map[string]string
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input["format"] != "plain" || input["text"] != draft {
				t.Errorf("clean export must request plain format %#v", input)
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			io.WriteString(w, clean)
		case "/api/v1/formats/import":
			imports++
			t.Error("clean .txt inspection must not upload")
			w.WriteHeader(http.StatusBadRequest)
		case "/api/v1/inspection/analyze":
			analyses++
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["text"] != clean || body["consentExternal"] != nil {
				t.Errorf("clean export must inspect returned bytes %#v", body)
			}
			writeTestJSON(w, map[string]any{"readerText": strings.TrimSpace(clean), "wordCount": 4})
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	out := filepath.Join(t.TempDir(), "clean.txt")
	args := []string{"write", "export", "job", "--wait", "--timeout", "5s", "--out", out, "--clean", "--json"}
	stdout, err := runProseCLI(t, server.URL, "", args...)
	require.NoError(t, err)
	data, err := os.ReadFile(out)
	require.NoError(t, err)
	require.Equal(t, clean, string(data))
	var report map[string]any
	require.NoError(t, json.Unmarshal([]byte(stdout), &report))
	_, hasComparison := report["draftComparison"]
	require.False(t, hasComparison, "a clean copy is not source-equivalent")
	analysis, ok := report["analysis"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, strings.TrimSpace(clean), analysis["readerText"])
	require.Equal(t, 1, exports)
	require.Equal(t, 1, analyses)
	require.Zero(t, imports)
	_, err = runProseCLI(t, server.URL, "", args...)
	require.ErrorContains(t, err, "already exists")
	require.Equal(t, 1, exports)
}

func TestExportRawTextMismatchRejectedPrivately(t *testing.T) {
	const secret = "CONFIDENTIAL DRAFT PHRASE"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serveDocumentHealth(w, r) {
			return
		}
		switch r.URL.Path {
		case "/api/v1/studio/runs/job":
			writeTestJSON(w, map[string]any{"id": "job", "status": "done", "drafts": []string{secret}})
		case "/api/v1/formats/export":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			io.WriteString(w, "changed text")
		default:
			t.Errorf("mismatched bytes must not be inspected: %s", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	out := filepath.Join(t.TempDir(), "draft.txt")
	_, err := runProseCLI(t, server.URL, "", "write", "export", "job", "--wait", "--timeout", "5s", "--out", out)
	require.ErrorContains(t, err, "do not exactly match")
	require.NotContains(t, err.Error(), secret)
	_, statErr := os.Stat(out)
	require.ErrorIs(t, statErr, os.ErrNotExist)
}

func TestInspectPlainTextFiles(t *testing.T) {
	for _, tc := range []struct {
		name, ext string
		upload    bool
	}{
		{"txt", ".txt", false},
		{"md", ".md", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testInspectTextFile(t, tc.ext, tc.upload)
		})
	}
}

func testInspectTextFile(t *testing.T, ext string, upload bool) {
	t.Helper()
	content := "  **Literal** [link](https://example.org)\n"
	stripped := strings.TrimSpace(content)
	var imports, analyses int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serveDocumentHealth(w, r) {
			return
		}
		switch r.URL.Path {
		case "/api/v1/formats/import":
			imports++
			if !upload {
				t.Error("plain .txt inspection must not upload")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			f, _, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
				return
			}
			raw, _ := io.ReadAll(f)
			_ = f.Close()
			if string(raw) != content || r.URL.Query().Get("view") != "reader" {
				t.Error("did not inspect file bytes")
			}
			writeTestJSON(w, map[string]any{"text": stripped})
		case "/api/v1/inspection/analyze":
			analyses++
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			want := content
			if upload {
				want = stripped
			}
			if body["text"] != want || body["consentExternal"] != nil {
				t.Errorf("wrong inspection text %#v", body)
			}
			writeTestJSON(w, map[string]any{"readerText": stripped, "wordCount": 4})
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "note"+ext)
	require.NoError(t, os.WriteFile(path, []byte(content), 0600))
	stdout, err := runProseCLI(t, server.URL, "", "write", "inspect", path, "--json")
	require.NoError(t, err)
	var report map[string]any
	require.NoError(t, json.Unmarshal([]byte(stdout), &report))
	analysis, ok := report["analysis"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, stripped, analysis["readerText"])
	require.Equal(t, 1, analyses)
	if upload {
		require.Equal(t, 1, imports)
	} else {
		require.Zero(t, imports)
	}
}

func TestInspectTextResumeJobConstraints(t *testing.T) {
	content := "Jane Doe\nGo and SQL"
	job := "Go and SQL role"
	var parses, matches, imports int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serveDocumentHealth(w, r) {
			return
		}
		switch r.URL.Path {
		case "/api/v1/formats/import":
			imports++
			w.WriteHeader(http.StatusBadRequest)
		case "/api/v1/inspection/analyze":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["text"] != content || body["situation"] != "resume" {
				t.Errorf("wrong resume analysis %#v", body)
			}
			writeTestJSON(w, map[string]any{"readerText": content, "wordCount": 5})
		case "/api/v1/inspection/resume/parse":
			parses++
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["text"] != content || body["situation"] != "resume" {
				t.Errorf("wrong resume parse %#v", body)
			}
			writeTestJSON(w, map[string]any{"name": "Jane Doe"})
		case "/api/v1/inspection/resume/match":
			matches++
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["resume"] != content || body["job"] != job {
				t.Errorf("wrong resume match %#v", body)
			}
			writeTestJSON(w, map[string]any{"score": 50})
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	path := filepath.Join(dir, "resume.txt")
	jobPath := filepath.Join(dir, "job.txt")
	require.NoError(t, os.WriteFile(path, []byte(content), 0600))
	require.NoError(t, os.WriteFile(jobPath, []byte(job), 0600))
	stdout, err := runProseCLI(t, server.URL, "", "write", "inspect", path, "--resume", "--job-file", jobPath, "--json")
	require.NoError(t, err)
	var report map[string]any
	require.NoError(t, json.Unmarshal([]byte(stdout), &report))
	require.Equal(t, "file", report["jobSource"])
	require.NotNil(t, report["resume"])
	require.NotNil(t, report["match"])
	require.Equal(t, 1, parses)
	require.Equal(t, 1, matches)
	require.Zero(t, imports)
}
