package studio

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// Two versions that share a folder but declare different entry points must hash differently, so a
// folder holding direction A and direction B is two distinct exact-version snapshots.
func TestHashDirIsEntrySensitive(t *testing.T) {
	t.Log("[REQ:WS-P0-001]")
	dir := t.TempDir()
	writeFixture(t, dir, "a.html", `<h1>A</h1>`)
	writeFixture(t, dir, "b.html", `<h1>B</h1>`)

	ha, _, _, _, err := hashDir(dir, "a.html")
	if err != nil {
		t.Fatal(err)
	}
	hb, _, _, _, err := hashDir(dir, "b.html")
	if err != nil {
		t.Fatal(err)
	}
	if ha == hb {
		t.Fatalf("hashDir ignored the entry: both %s", ha)
	}
	ha2, _, _, _, err := hashDir(dir, "a.html")
	if err != nil {
		t.Fatal(err)
	}
	if ha != ha2 {
		t.Fatalf("hashDir not deterministic: %s vs %s", ha, ha2)
	}
}

// A stale work id (work deleted) must recover to the existing work with the same title instead of
// failing or spawning a duplicate.
func TestOpenWorkRecoversByTitle(t *testing.T) {
	t.Log("[REQ:WS-P0-001]")
	st, _ := newTestStudio(t)
	dir := t.TempDir()
	writeFixture(t, dir, "index.html", `<h1>One</h1>`)

	open := func(body map[string]any) map[string]any {
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", "/api/v1/works/open", strings.NewReader(string(raw)))
		w := httptest.NewRecorder()
		st.Handler().ServeHTTP(w, r)
		if w.Code != 201 {
			t.Fatalf("open: %d %s", w.Code, w.Body.String())
		}
		var out struct {
			Work    Work    `json:"work"`
			Version Version `json:"version"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return map[string]any{"workId": out.Work.ID, "label": out.Version.Label}
	}

	first := open(map[string]any{"path": dir, "title": "Recover Me", "label": "v1"})
	workID := first["workId"].(string)

	// Re-open with a bogus work id but the same title: must attach to the existing work.
	again := open(map[string]any{"path": dir, "title": "Recover Me", "work": "does-not-exist", "label": "v2"})
	if again["workId"].(string) != workID {
		t.Fatalf("recovery created a different work: %v vs %s", again["workId"], workID)
	}

	// Exactly one work must exist.
	var count int
	if err := st.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM works`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected 1 work, got %d", count)
	}
}
