package studio

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestStudio(t *testing.T) (*Studio, context.Context) {
	t.Helper()
	ctx := context.Background()
	st, err := NewAt(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("NewAt: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st, ctx
}

func writeFixture(t *testing.T, dir, name, content string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestWorkVersionReviewLifecycle(t *testing.T) {
	t.Log("[REQ:WS-P0-001] [REQ:WS-P0-002] [REQ:WS-P0-003] [REQ:WS-P0-005]")
	st, ctx := newTestStudio(t)
	dir := t.TempDir()
	writeFixture(t, dir, "index.html", `<!doctype html><html><head><title>Test Landing</title><style>body{font-family:sans-serif}</style></head><body><h1>Ship the thing</h1><p>Illustrative pricing placeholder.</p><script>console.log("ok")</script></body></html>`)

	res := st.Handler()
	srv := httptest.NewServer(res)
	defer srv.Close()

	// create project + work
	reqBody := `{"name":"Test Project","description":"fixture"}`
	r := httptest.NewRequest("POST", "/api/v1/projects", strings.NewReader(reqBody))
	w := httptest.NewRecorder()
	res.ServeHTTP(w, r)
	if w.Code != 201 {
		t.Fatalf("create project: %d %s", w.Code, w.Body.String())
	}
	var proj Project
	if err := json.Unmarshal(w.Body.Bytes(), &proj); err != nil {
		t.Fatal(err)
	}

	openBody, _ := json.Marshal(map[string]any{
		"path": dir, "title": "Test Landing", "target": "fixture", "projectId": proj.ID,
		"artifact": "html", "scope": "page", "label": "v1", "notes": "first snapshot",
	})
	r = httptest.NewRequest("POST", "/api/v1/works/open", strings.NewReader(string(openBody)))
	w = httptest.NewRecorder()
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
	if opened.Work.ID == "" || opened.Version.Label != "v1" || opened.Version.SourceHash == "" {
		t.Fatalf("unexpected open result: %+v", opened)
	}
	if opened.Version.Trace == nil || opened.Version.Metrics != nil {
		t.Fatalf("expected import trace and no fabricated capture metrics")
	}
	// preview serves exact snapshot with CORS
	r = httptest.NewRequest("GET", "/preview/"+opened.Version.ID+"/index.html", nil)
	w = httptest.NewRecorder()
	res.ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Ship the thing") {
		t.Fatalf("preview failed: %d", w.Code)
	}
	if w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("preview missing CORS header")
	}
	// traversal refused
	r = httptest.NewRequest("GET", "/preview/"+opened.Version.ID+"/../../etc/passwd", nil)
	w = httptest.NewRecorder()
	res.ServeHTTP(w, r)
	if w.Code == 200 || strings.Contains(w.Body.String(), "root:") {
		t.Fatalf("preview allowed traversal: %d", w.Code)
	}

	// finding add + resolve
	fbody := `{"title":"Pricing placeholder","severity":"high","facet":"Truth","skill":"web-experience-design","detail":"Visible illustrative pricing.","evidence":"source scan"}`
	r = httptest.NewRequest("POST", "/api/v1/versions/"+opened.Version.ID+"/findings", strings.NewReader(fbody))
	w = httptest.NewRecorder()
	res.ServeHTTP(w, r)
	if w.Code != 201 {
		t.Fatalf("add finding: %d %s", w.Code, w.Body.String())
	}
	var f Finding
	_ = json.Unmarshal(w.Body.Bytes(), &f)
	if f.ID != "F-01" {
		t.Fatalf("finding id = %q", f.ID)
	}
	r = httptest.NewRequest("PATCH", "/api/v1/versions/"+opened.Version.ID+"/findings/F-01", strings.NewReader(`{"state":"resolved"}`))
	w = httptest.NewRecorder()
	res.ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"state":"resolved"`) {
		t.Fatalf("resolve finding: %d %s", w.Code, w.Body.String())
	}

	// feedback record persists and updates status
	fb := `{"verdict":"Promising","scores":{"clarity":8},"notes":"Holds up","recorded":true,"markups":[{"type":"circle","x":1,"y":2,"w":3,"h":4}],"attachments":[]}`
	r = httptest.NewRequest("PUT", "/api/v1/versions/"+opened.Version.ID+"/feedback", strings.NewReader(fb))
	w = httptest.NewRecorder()
	res.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("save feedback: %d %s", w.Code, w.Body.String())
	}
	v, _, err := st.GetVersionByID(ctx, opened.Version.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v.Feedback.Verdict != "Promising" || !v.Feedback.Recorded || len(v.Feedback.Markups) != 1 || v.Status != "reviewed" {
		t.Fatalf("feedback not persisted: %+v status=%s", v.Feedback, v.Status)
	}

	// overview shape includes work, version, quality
	over, err := st.Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	works, _ := over["works"].(map[string]Work)
	if len(works) != 1 {
		t.Fatalf("overview works = %d", len(works))
	}
}

func TestDecisionAnswerWritesBack(t *testing.T) {
	t.Log("[REQ:WS-P0-007]")
	st, ctx := newTestStudio(t)
	dir := t.TempDir()
	writeFixture(t, dir, "index.html", `<!doctype html><html><body><h1>Hello</h1></body></html>`)
	w, err := st.CreateWork(ctx, CreateWorkInput{Title: "Decision Fixture", Target: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	v, err := st.AddVersion(ctx, AddVersionInput{WorkID: w.ID, Path: dir, Label: "v2", Notes: "second"})
	if err != nil {
		t.Fatal(err)
	}
	d, err := st.CreateDecision(ctx, DecisionInput{WorkID: w.ID, VersionLabel: v.Label, Template: "ux-redesign", Question: "Ship it?", Recommendation: "Approve v2"})
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != "waiting" || d.HubAsk != "" {
		t.Fatalf("unexpected decision state %+v", d)
	}
	answered, err := st.AnswerDecision(ctx, d.ID, "promising")
	if err != nil {
		t.Fatal(err)
	}
	if answered.Status != "answered" || answered.Answer != "promising" {
		t.Fatalf("unexpected answered decision %+v", answered)
	}
	v2, _, err := st.GetVersionByID(ctx, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !v2.Feedback.Recorded || v2.Feedback.Verdict != "Promising" || v2.Status != "reviewed" {
		t.Fatalf("answer did not write back: %+v status=%s", v2.Feedback, v2.Status)
	}
	if _, err := st.AnswerDecision(ctx, d.ID, "approve"); err == nil {
		t.Fatal("expected second answer to be rejected")
	}
}

func TestImageVersionEvidence(t *testing.T) {
	t.Log("[REQ:WS-P0-002] [REQ:WS-P0-003]")
	st, ctx := newTestStudio(t)
	p := writeFixture(t, t.TempDir(), "shot.png", "")
	// 1x1 transparent PNG
	png := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13, 'I', 'H', 'D', 'R', 0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0, 0x1f, 0x15, 0xc4, 0x89, 0, 0, 0, 10, 'I', 'D', 'A', 'T', 0x78, 0x9c, 0x63, 0, 1, 0, 0, 5, 0, 1, 0x0d, 0x0a, 0x2d, 0xb4, 0, 0, 0, 0, 'I', 'E', 'N', 'D', 0xae, 0x42, 0x60, 0x82}
	if err := os.WriteFile(p, png, 0o644); err != nil {
		t.Fatal(err)
	}
	w, err := st.CreateWork(ctx, CreateWorkInput{Title: "Shot", FormatKey: "image", FormatLabel: "Images", ScopeKey: "page"})
	if err != nil {
		t.Fatal(err)
	}
	v, err := st.AddVersion(ctx, AddVersionInput{WorkID: w.ID, Path: p})
	if err != nil {
		t.Fatal(err)
	}
	if v.Media != "image" || v.ImageDims != "1 × 1" || v.Metrics != nil {
		t.Fatalf("image version metadata wrong: media=%s dims=%q metrics=%v", v.Media, v.ImageDims, v.Metrics)
	}
	if v.Thumb == "" || !strings.Contains(v.Preview, "/preview/") {
		t.Fatalf("image preview/thumb missing: %+v", v)
	}
}
