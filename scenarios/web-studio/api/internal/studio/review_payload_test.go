package studio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// reviewPayloadHandler builds a real one-version ledger under the runtime home and checks the endpoint returns
// it, and that a folder outside the allowed roots is refused.
func TestReviewPayloadEndpoint(t *testing.T) {
	repo := repoRoot()
	if repo == "" {
		t.Skip("design-proposal tool not found")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	root := filepath.Join(home, ".vrooli", "web-studio-test")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(root, "work-"+filepath.Base(t.TempDir()))
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(work) })

	proposal := `{"work":"t","kind":"prototype","target":{"type":"file"},"grounding":{"required":false},` +
		`"style":{"source":"captured"},"compose":{"rcl":"off"},"validators":{"mechanical":{"checks":[]}}}`
	if err := os.WriteFile(filepath.Join(work, "proposal.json"), []byte(proposal), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "index.html"), []byte("<!doctype html><h1>t</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	register := exec.Command("python3", filepath.Join(repo, "tools/design-proposal/propose.py"),
		"run", "--folder", work, "--label", "v1")
	if out, err := register.CombinedOutput(); err != nil {
		t.Fatalf("propose failed: %v\n%s", err, out)
	}

	s, err := NewAt(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	get := func(folder string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/review-payload?folder="+folder, nil)
		s.handleReviewPayload(rec, req)
		return rec
	}

	ok := get(work)
	if ok.Code != http.StatusOK {
		t.Fatalf("allowed folder: got %d: %s", ok.Code, ok.Body.String())
	}
	var payload struct {
		Versions []struct {
			Version string `json:"version"`
		} `json:"versions"`
	}
	if err := json.Unmarshal(ok.Body.Bytes(), &payload); err != nil {
		t.Fatalf("bad JSON: %v", err)
	}
	if len(payload.Versions) != 1 || payload.Versions[0].Version != "v1" {
		t.Fatalf("unexpected payload: %s", ok.Body.String())
	}

	if got := get("/tmp"); got.Code != http.StatusForbidden {
		t.Fatalf("outside folder: got %d, want 403", got.Code)
	}
	rec := httptest.NewRecorder()
	s.handleReviewPayload(rec, httptest.NewRequest(http.MethodGet, "/api/v1/review-payload", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing folder: got %d, want 400", rec.Code)
	}
}
