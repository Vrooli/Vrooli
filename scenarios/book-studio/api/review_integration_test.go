package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/authn"
)

// [REQ:BOOK-P0-002] Isolated HTTP and repository replay on the actual proof pair.
func TestRetainedEditionsOverAuthenticatedHTTP(t *testing.T) {
	root := os.Getenv("BOOK_STUDIO_FIXTURES")
	if root == "" {
		t.Skip("set BOOK_STUDIO_FIXTURES to the private run with studio-intake-fixtures.json")
	}
	raw, err := os.ReadFile(filepath.Join(root, "studio-intake-fixtures.json"))
	if err != nil {
		t.Fatal(err)
	}
	var inventory struct {
		Fixtures []struct {
			Kind     string `json:"kind"`
			Manifest string `json:"manifest"`
			ID       string `json:"manifest_sha256"`
		}
	}
	if err := json.Unmarshal(raw, &inventory); err != nil || len(inventory.Fixtures) != 2 {
		t.Fatalf("expected two exact fixtures: %v", err)
	}
	store := t.TempDir()
	for _, fixture := range inventory.Fixtures {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		command := exec.CommandContext(ctx, "uv", "run", "--no-project", "python", "-m", "book_studio.editions",
			filepath.Join(root, fixture.Manifest), "--sha256", fixture.ID, "--store-dir", store)
		command.Env = append(os.Environ(), "PYTHONPATH=src")
		output, err := command.CombinedOutput()
		cancel()
		if err != nil {
			t.Fatalf("import %s: %v: %s", fixture.Kind, err, output)
		}
	}
	auth := authn.Config{Providers: []authn.Provider{
		authn.NewPersonalLocalProviderWithSessionToken("isolated-review-fixture", "book-studio:read", "book-studio:write"),
	}}
	start := func() *httptest.Server { return httptest.NewServer(reviewHandler(auth, pythonReviewWorker(store))) }
	first := start()
	t.Cleanup(first.Close)
	request := func(host *httptest.Server, method, path string, body []byte, status int) []byte {
		t.Helper()
		req, err := http.NewRequest(method, host.URL+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Vrooli-Local-Session", "isolated-review-fixture")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := host.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != status {
			t.Fatalf("%s %s: status %d, want %d, error %v", method, path, res.StatusCode, status, err)
		}
		return data
	}
	var listed []json.RawMessage
	if err := json.Unmarshal(request(first, "GET", "/api/editions", nil, 200), &listed); err != nil || len(listed) != 2 {
		t.Fatalf("expected two authorized catalog entries: %v", err)
	}
	saved := map[string]json.RawMessage{}
	for _, fixture := range inventory.Fixtures {
		prefix := "/api/editions/" + fixture.ID
		var anchors []struct {
			Page     int   `json:"page"`
			PDFPages []int `json:"pdf_pages"`
			Blocks   []struct {
				ID string `json:"id"`
			} `json:"blocks"`
		}
		if err := json.Unmarshal(request(first, "GET", prefix+"/anchors", nil, 200), &anchors); err != nil {
			t.Fatal(err)
		}
		body := []byte(`{"page":22,"text":"Picture-book proof note."}`)
		if fixture.Kind == "editable" {
			if len(anchors) == 0 || len(anchors[0].Blocks) == 0 ||
				anchors[0].Blocks[0].ID != "frontmatter/sheet-001/block-01" ||
				len(anchors[0].PDFPages) != 1 || anchors[0].PDFPages[0] != 1 {
				t.Fatal("planner opener must map its first block to PDF page one")
			}
			body = []byte(`{"page":1,"block_id":"frontmatter/sheet-001/block-01","text":"Planner proof note."}`)
		} else if len(anchors) != 32 || anchors[21].Page != 22 ||
			len(anchors[21].PDFPages) != 1 || anchors[21].PDFPages[0] != 22 {
			t.Fatal("picture-book anchors must include the exact 32 pages")
		}
		path := prefix + "/notes"
		request(first, "POST", path, []byte(`{"page":999,"text":"Invalid page"}`), 422)
		saved[fixture.ID] = bytes.TrimSpace(request(first, "POST", path, body, 201))
	}
	first.Close()
	second := start()
	defer second.Close()
	for _, fixture := range inventory.Fixtures {
		prefix := "/api/editions/" + fixture.ID
		var history []json.RawMessage
		if err := json.Unmarshal(request(second, "GET", prefix+"/notes", nil, 200), &history); err != nil ||
			len(history) != 1 || !bytes.Equal(history[0], saved[fixture.ID]) {
			t.Fatalf("%s: note changed or leaked across editions after restart: %v", fixture.Kind, err)
		}
		stem := "read-aloud-review"
		if fixture.Kind == "editable" {
			stem = "interior"
		}
		for _, format := range []string{"pdf", "epub"} {
			filename := stem + "." + format
			source, err := os.ReadFile(filepath.Join(root, filepath.Dir(fixture.Manifest), filename))
			if err != nil {
				t.Fatal(err)
			}
			path := prefix + "/proof/" + format
			got := sha256.Sum256(request(second, "GET", path, nil, 200))
			if expected := sha256.Sum256(source); got != expected {
				t.Fatalf("%s: got %x, want %x", filename, got, expected)
			}
			if err := os.WriteFile(filepath.Join(store, fixture.ID, filename), []byte("altered"), 0600); err != nil {
				t.Fatal(err)
			}
			if body := request(second, "GET", path, nil, 404); bytes.Contains(body, []byte("altered")) {
				t.Fatalf("altered bytes exposed at %s", path)
			}
		}
	}
}
