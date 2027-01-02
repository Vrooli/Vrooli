package studio

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReplaceVersionAmendsUnreviewedAndRefusesReviewed(t *testing.T) {
	t.Log("[REQ:WS-P1-007]")
	st, ctx := newTestStudio(t)
	dir := t.TempDir()
	writeFixture(t, dir, "index.html", `<!doctype html><html><body><h1>Alpha</h1></body></html>`)
	res := st.Handler()

	openBody, _ := json.Marshal(map[string]any{"path": dir, "title": "Amend me", "label": "v1", "notes": "first"})
	r := httptest.NewRequest("POST", "/api/v1/works/open", strings.NewReader(string(openBody)))
	w := httptest.NewRecorder()
	res.ServeHTTP(w, r)
	if w.Code != 201 {
		t.Fatalf("open work: %d %s", w.Code, w.Body.String())
	}
	var opened struct {
		Work    Work    `json:"work"`
		Version Version `json:"version"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &opened); err != nil {
		t.Fatal(err)
	}
	firstHash := opened.Version.SourceHash

	// amend the same version in place
	writeFixture(t, dir, "index.html", `<!doctype html><html><body><h1>Beta</h1></body></html>`)
	body, _ := json.Marshal(map[string]any{"path": dir})
	r = httptest.NewRequest("PUT", "/api/v1/works/"+opened.Work.ID+"/versions/v1", strings.NewReader(string(body)))
	w = httptest.NewRecorder()
	res.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("replace: %d %s", w.Code, w.Body.String())
	}
	var replaced Version
	if err := json.Unmarshal(w.Body.Bytes(), &replaced); err != nil {
		t.Fatal(err)
	}
	if replaced.ID != opened.Version.ID || replaced.Label != "v1" {
		t.Fatalf("replace changed identity: %+v", replaced)
	}
	if replaced.SourceHash == firstHash {
		t.Fatalf("replace did not change the snapshot hash")
	}
	r = httptest.NewRequest("GET", "/preview/"+opened.Version.ID+"/index.html", nil)
	w = httptest.NewRecorder()
	res.ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Beta") {
		t.Fatalf("preview did not serve the amended snapshot: %d", w.Code)
	}

	// a recorded verdict makes the version immutable evidence
	if _, err := st.db.ExecContext(ctx, `UPDATE feedback SET recorded=1 WHERE version_id=?`, opened.Version.ID); err != nil {
		t.Fatal(err)
	}
	r = httptest.NewRequest("PUT", "/api/v1/works/"+opened.Work.ID+"/versions/v1", strings.NewReader(string(body)))
	w = httptest.NewRecorder()
	res.ServeHTTP(w, r)
	if w.Code < 400 {
		t.Fatalf("replace of a reviewed version should be refused, got %d", w.Code)
	}
}

func TestSnapshotOmitsManagedInputs(t *testing.T) {
	t.Log("[REQ:WS-P0-001]")
	dir := t.TempDir()
	writeFixture(t, dir, "index.html", "prototype")
	before, _, _, _, err := hashDir(dir, "index.html")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Join(dir, ".studio", "inputs"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, dir, ".studio/inputs/v1.json", "private")
	after, _, _, _, err := hashDir(dir, "index.html")
	if err != nil || after != before {
		t.Fatalf("private inputs changed snapshot hash: %v", err)
	}
	dest := t.TempDir()
	if err = copyDir(dir, dest); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(dest, ".studio")); !os.IsNotExist(err) {
		t.Fatalf("private inputs in preview: %v", err)
	}
}
