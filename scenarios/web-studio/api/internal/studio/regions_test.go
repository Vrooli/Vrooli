package studio

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDetectRegionsReadsMarkersInOrder(t *testing.T) {
	t.Log("[REQ:WS-P1-008]")
	dir := t.TempDir()
	p := writeFixture(t, dir, "index.html", `<html><body>
    <header data-ws-region="topbar">bar</header>
    <aside data-ws-region='sidebar'>changes</aside>
    <main data-ws-region="stage">…</main>
    <div data-ws-region="sidebar">duplicate is ignored</div>
    <span data-ws-region="Topbar">case normalised</span>
</body></html>`)
	got := detectRegions(p)
	want := []string{"topbar", "sidebar", "stage"}
	if len(got) != len(want) {
		t.Fatalf("detectRegions = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("detectRegions = %v, want %v", got, want)
		}
	}
}

func TestDetectRegionsUnquotedReviewShell(t *testing.T) {
	p := writeFixture(t, t.TempDir(), "index.html", `<header data-ws-region=topbar></header>
		<aside DATA-WS-REGION = sidebar hidden></aside>
		<main data-ws-region=stage></main>`)
	if got := strings.Join(detectRegions(p), ","); got != "topbar,sidebar,stage" {
		t.Fatalf("unquoted review regions = %q", got)
	}
}

func TestDetectRegionsEmptyWhenNoMarkers(t *testing.T) {
	dir := t.TempDir()
	p := writeFixture(t, dir, "index.html", `<html><body><h1>plain</h1></body></html>`)
	if got := detectRegions(p); len(got) != 0 {
		t.Fatalf("detectRegions = %v, want none", got)
	}
}

func TestSplitRegionsRoundTrip(t *testing.T) {
	if got := splitRegions(""); got != nil {
		t.Fatalf("splitRegions(\"\") = %v, want nil", got)
	}
	if got := splitRegions(" , ,"); got != nil {
		t.Fatalf("splitRegions(blank) = %v, want nil", got)
	}
	got := splitRegions("topbar,sidebar,stage")
	if strings.Join(got, "|") != "topbar|sidebar|stage" {
		t.Fatalf("splitRegions = %v", got)
	}
}

func TestAddVersionStoresRegions(t *testing.T) {
	t.Log("[REQ:WS-P1-008]")
	st, ctx := newTestStudio(t)
	dir := t.TempDir()
	writeFixture(t, dir, "index.html", `<html><body>
    <header data-ws-region="topbar">bar</header>
    <aside data-ws-region="sidebar">changes</aside>
    <main data-ws-region="stage">stage</main>
</body></html>`)

	openBody, _ := json.Marshal(map[string]any{"path": dir, "title": "Shell work", "label": "v1"})
	r := httptest.NewRequest("POST", "/api/v1/works/open", strings.NewReader(string(openBody)))
	w := httptest.NewRecorder()
	st.Handler().ServeHTTP(w, r)
	if w.Code != 201 {
		t.Fatalf("open: %d %s", w.Code, w.Body.String())
	}
	var opened struct {
		Work    Work    `json:"work"`
		Version Version `json:"version"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &opened); err != nil {
		t.Fatal(err)
	}
	if strings.Join(opened.Version.Regions, ",") != "topbar,sidebar,stage" {
		t.Fatalf("opened regions = %v", opened.Version.Regions)
	}

	// The work read path (which the UI relies on for the tab) must surface the same regions.
	work, err := st.GetWork(ctx, opened.Work.ID)
	if err != nil {
		t.Fatalf("GetWork: %v", err)
	}
	if len(work.Versions) != 1 || strings.Join(work.Versions[0].Regions, ",") != "topbar,sidebar,stage" {
		t.Fatalf("work regions = %+v", work.Versions)
	}
}
