package studio

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func zipFixture(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func uploadRequest(t *testing.T, workID, filename string, data []byte, fields map[string]string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	part, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/works/"+workID+"/versions/upload", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func TestUploadZipCreatesExactSnapshot(t *testing.T) {
	t.Log("[REQ:WS-P2-003]")
	st, ctx := newTestStudio(t)
	work, err := st.CreateWork(ctx, CreateWorkInput{Title: "Uploaded Landing", ProjectID: "general"})
	if err != nil {
		t.Fatal(err)
	}
	archive := zipFixture(t, map[string]string{
		"site/index.html":      `<!doctype html><html lang="en"><head><title>Uploaded</title><link rel="stylesheet" href="assets/site.css"></head><body><h1>From zip</h1></body></html>`,
		"site/assets/site.css": "h1 { color: teal; }",
	})
	srv := httptest.NewServer(st.Handler())
	defer srv.Close()
	req := uploadRequest(t, work.ID, "site.zip", archive, map[string]string{"label": "v1", "notes": "zip upload"})
	rec := httptest.NewRecorder()
	st.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload failed: %d %s", rec.Code, rec.Body.String())
	}
	var version Version
	if err := json.Unmarshal(rec.Body.Bytes(), &version); err != nil {
		t.Fatal(err)
	}
	if version.Label != "v1" || version.SourceHash == "" || version.Entry != "index.html" || version.Media != "html" {
		t.Fatalf("unexpected uploaded version: %+v", version)
	}
	// Snapshot preview serves the extracted entry and sibling CSS from the immutable copy.
	for _, path := range []string{"/preview/" + version.ID + "/index.html", "/preview/" + version.ID + "/assets/site.css"} {
		preview := httptest.NewRecorder()
		st.Handler().ServeHTTP(preview, httptest.NewRequest(http.MethodGet, path, nil))
		if preview.Code != http.StatusOK {
			t.Fatalf("%s -> %d", path, preview.Code)
		}
	}
	if !strings.Contains(httptest.NewRecorder().Body.String(), "") {
		t.Fatal("unreachable")
	}
	// Zip-slip archive is rejected.
	bad := zipFixture(t, map[string]string{"../escape.txt": "nope"})
	badReq := uploadRequest(t, work.ID, "bad.zip", bad, map[string]string{"label": "v2"})
	badRec := httptest.NewRecorder()
	st.Handler().ServeHTTP(badRec, badReq)
	if badRec.Code == http.StatusCreated || !strings.Contains(badRec.Body.String(), "escapes") {
		t.Fatalf("zip slip was not rejected: %d %s", badRec.Code, badRec.Body.String())
	}
}

func TestUploadSingleHTMLAndImage(t *testing.T) {
	t.Log("[REQ:WS-P2-003]")
	st, ctx := newTestStudio(t)
	work, err := st.CreateWork(ctx, CreateWorkInput{Title: "Single file", ProjectID: "general"})
	if err != nil {
		t.Fatal(err)
	}
	req := uploadRequest(t, work.ID, "My Page.html", []byte(`<!doctype html><html><body><h1>Single</h1></body></html>`), map[string]string{"label": "v1"})
	rec := httptest.NewRecorder()
	st.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("single html upload: %d %s", rec.Code, rec.Body.String())
	}
	var v Version
	_ = json.Unmarshal(rec.Body.Bytes(), &v)
	if v.Entry != "my-page.html" || v.Media != "html" {
		t.Fatalf("unexpected single-file version: %+v", v)
	}

	imageWork, err := st.CreateWork(ctx, CreateWorkInput{Title: "Image upload", ProjectID: "general", FormatKey: "image", FormatLabel: "Images", ScopeKey: "page"})
	if err != nil {
		t.Fatal(err)
	}
	png := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13, 'I', 'H', 'D', 'R', 0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0, 0x1f, 0x15, 0xc4, 0x89, 0, 0, 0, 10, 'I', 'D', 'A', 'T', 0x78, 0x9c, 0x63, 0, 1, 0, 0, 5, 0, 1, 0x0d, 0x0a, 0x2d, 0xb4, 0, 0, 0, 0, 'I', 'E', 'N', 'D', 0xae, 0x42, 0x60, 0x82}
	ireq := uploadRequest(t, imageWork.ID, "shot.png", png, map[string]string{"label": "v1"})
	irec := httptest.NewRecorder()
	st.Handler().ServeHTTP(irec, ireq)
	if irec.Code != http.StatusCreated {
		t.Fatalf("image upload: %d %s", irec.Code, irec.Body.String())
	}
	var iv Version
	_ = json.Unmarshal(irec.Body.Bytes(), &iv)
	if iv.Media != "image" || iv.ImageDims != "1 × 1" {
		t.Fatalf("unexpected image upload: %+v", iv)
	}
}

func TestQualityLedgerDerivesFromExactEvidence(t *testing.T) {
	t.Log("[REQ:WS-P2-001]")
	st, ctx := newTestStudio(t)
	dir := t.TempDir()
	writeFixture(t, dir, "index.html", `<!doctype html><html><body><h1>Quality</h1></body></html>`)
	work, err := st.CreateWork(ctx, CreateWorkInput{Title: "Quality Fixture", ProjectID: "general"})
	if err != nil {
		t.Fatal(err)
	}
	v1, err := st.AddVersion(ctx, AddVersionInput{WorkID: work.ID, Path: dir, Label: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddFinding(ctx, v1.ID, Finding{Title: "Placeholder copy", Severity: "high", Facet: "Truth & placeholders", Skill: "web-experience-design"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveFeedback(ctx, v1.ID, FeedbackInput{Verdict: "Promising", Recorded: true}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveInputs(ctx, v1.ID, map[string]any{
		"kind": "generation", "model": "designer", "agent": "agent", "sourceHash": v1.SourceHash, "runId": "run-q", "blocks": []any{},
		"skills": []any{map[string]any{"name": "web-motion-design", "role": "Choreographed the hero motion"}},
	}); err != nil {
		t.Fatal(err)
	}
	work2, err := st.CreateWork(ctx, CreateWorkInput{Title: "Responsive Fixture", ProjectID: "general"})
	if err != nil {
		t.Fatal(err)
	}
	v2, err := st.AddVersion(ctx, AddVersionInput{WorkID: work2.ID, Path: dir, Label: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddFinding(ctx, v2.ID, Finding{Title: "Overflow at 320", Severity: "medium", Facet: "Responsive", Skill: "polish"}); err != nil {
		t.Fatal(err)
	}

	ledger, err := st.qualityLedger(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(ledger.Generators) != 1 || ledger.Generators[0].Model != "designer" || len(ledger.Generators[0].Outcomes) != 1 || ledger.Generators[0].Outcomes[0].Verdict != "Promising" {
		t.Fatal(ledger.Generators)
	}
	bySkill := map[string]SkillTrust{}
	for _, s := range ledger.Skills {
		bySkill[s.Name] = s
	}
	if _, ok := bySkill["practical-seo"]; ok {
		t.Fatal("quality ledger must not invent skills without exact-version evidence")
	}
	web := bySkill["web-experience-design"]
	if web.Trusted || web.Reviews != 0 || web.FindingsOpen != 1 || web.Score != 0 {
		t.Fatalf("web-experience-design trust wrong: %+v", web)
	}
	if !strings.Contains(web.Signal, "Truth & placeholders") {
		t.Fatalf("skill signal should name the real facet: %q", web.Signal)
	}
	motion := bySkill["web-motion-design"]
	if motion.Trusted || motion.Reviews != 1 || motion.Score != 0 || motion.Note != "Choreographed the hero motion" {
		t.Fatalf("trace association must not imply skill quality: %+v", motion)
	}
	polish := bySkill["polish"]
	if polish.Trusted || polish.Reviews != 0 || polish.FindingsOpen != 1 {
		t.Fatalf("untried skill must stay untrusted: %+v", polish)
	}
	if len(ledger.Facets) != 2 || ledger.Facets[0].Label != "Responsive" || ledger.Facets[0].Open != 1 || ledger.Facets[1].Label != "Truth & placeholders" {
		t.Fatalf("facets should use actual finding labels and open counts: %+v", ledger.Facets)
	}
	if len(ledger.FixQueue) != 2 || ledger.FixQueue[0].Severity != "high" || ledger.FixQueue[0].WorkID != work.ID || ledger.FixQueue[0].FindingID != "F-01" {
		t.Fatalf("fix queue wrong: %+v", ledger.FixQueue)
	}
	if err := st.SetWorkArchived(ctx, work.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveInputs(ctx, v2.ID, map[string]any{"kind": "generation", "model": "other", "sourceHash": "stale"}); err != nil {
		t.Fatal(err)
	}
	if q, err := st.qualityLedger(ctx); err != nil || len(q.Generators) != 0 {
		t.Fatal(err, q.Generators)
	}
	if err := st.SaveInputs(ctx, v2.ID, map[string]any{"kind": "generation", "sourceHash": v2.SourceHash}); err != nil {
		t.Fatal(err)
	}
	if q, err := st.qualityLedger(ctx); err != nil || len(q.Generators) != 1 || q.Generators[0].Model != "" || q.Generators[0].Outcomes[0].Verdict != "" {
		t.Fatal(err, q.Generators)
	}
}

func TestDecisionSyncFromHubWritesBack(t *testing.T) {
	t.Log("[REQ:WS-P2-004]")
	st, ctx := newTestStudio(t)
	dir := t.TempDir()
	writeFixture(t, dir, "index.html", `<!doctype html><html><body><h1>Hub</h1></body></html>`)
	work, _ := st.CreateWork(ctx, CreateWorkInput{Title: "Hub Fixture", ProjectID: "general"})
	v, _ := st.AddVersion(ctx, AddVersionInput{WorkID: work.ID, Path: dir, Label: "v1"})
	d, err := st.CreateDecision(ctx, DecisionInput{WorkID: work.ID, VersionLabel: v.Label, Question: "Ship v1?", Recommendation: "Approve it"})
	if err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	script := `#!/bin/sh
set -eu
if [ "$1 $2" = "conversations ask" ]; then
  printf '%s\n' '{"ask":{"id":"ask_123"}}'
  exit
fi
test "$1 $2" = "conversations get"
` + "cat <<'JSON'\n{\"ask\":{\"id\":\"ask_123\",\"state\":\"answered\",\"answer\":\"approve\",\"answer_label\":\"Approve direction\",\"note\":\"Ship it\",\"answer_summary\":\"Answer: Approve direction (approve)\\nNote: Ship it\",\"answered_at\":\"2026-12-17T05:00:00Z\"}}\nJSON\n"
	if err := os.WriteFile(filepath.Join(binDir, "notification-hub"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))
	if _, err := st.SendStoredDecision(ctx, d.ID, false); err != nil {
		t.Fatal(err)
	}
	delivered, err := st.GetDecision(ctx, d.ID)
	if err != nil || delivered.HubAsk != "ask_123" || delivered.HubState != "pending" || delivered.SentAt == "" {
		t.Fatal(delivered, err)
	}
	out, err := st.SyncDecisionFromHub(ctx, d.ID)
	if err != nil {
		t.Fatalf("SyncDecisionFromHub: %v", err)
	}
	if changed, _ := out["changed"].(bool); !changed {
		t.Fatalf("expected changed sync result: %+v", out)
	}
	synced, _ := st.GetDecision(ctx, d.ID)
	if synced.Status != "answered" || synced.Answer != "approve" || synced.AnswerNote != "Ship it" || !strings.Contains(synced.AnswerSummary, "Approve direction") || synced.HubState != "answered" {
		t.Fatalf("synced decision fields wrong: %+v", synced)
	}
	updated, _, _ := st.GetVersionByID(ctx, v.ID)
	if !updated.Feedback.Recorded || updated.Feedback.Verdict != "Approve" || !strings.Contains(updated.Feedback.Notes, "Ship it") {
		t.Fatalf("Hub answer did not write back: %+v", updated.Feedback)
	}
}

func TestDecisionSyncHandlesWaitingAndLabelAnswer(t *testing.T) {
	t.Log("[REQ:WS-P2-004]")
	st, ctx := newTestStudio(t)
	dir := t.TempDir()
	writeFixture(t, dir, "index.html", `<!doctype html><html><body><h1>Wait</h1></body></html>`)
	work, _ := st.CreateWork(ctx, CreateWorkInput{Title: "Wait Fixture", ProjectID: "general"})
	v, _ := st.AddVersion(ctx, AddVersionInput{WorkID: work.ID, Path: dir, Label: "v1"})
	d, _ := st.CreateDecision(ctx, DecisionInput{WorkID: work.ID, VersionLabel: v.Label, Question: "Wait?", Recommendation: "Wait"})
	_, _ = st.db.ExecContext(ctx, `UPDATE decisions SET hub_ask='ask_wait' WHERE id=?`, d.ID)
	binDir := t.TempDir()
	writeHub := func(body string) {
		script := "#!/bin/sh\ncat <<'JSON'\n" + body + "\nJSON\n"
		if err := os.WriteFile(filepath.Join(binDir, "notification-hub"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))
	writeHub(`{"ask":{"id":"ask_wait","state":"pending"}}`)
	out, err := st.SyncDecisionFromHub(ctx, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if changed, _ := out["changed"].(bool); changed {
		t.Fatalf("pending ask must not change decision: %+v", out)
	}
	if out["hubState"] != "pending" {
		t.Fatalf("hub state not reflected: %+v", out)
	}
	writeHub(`{"ask":{"id":"ask_wait","state":"answered","answer":"","answer_label":"Promising — fix first","answered_at":"2026-12-17T05:00:00Z"}}`)
	out, err = st.SyncDecisionFromHub(ctx, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if changed, _ := out["changed"].(bool); !changed {
		t.Fatalf("label-only answer should sync: %+v", out)
	}
	synced, _ := st.GetDecision(ctx, d.ID)
	if synced.Answer != "promising" {
		t.Fatalf("label answer should map to option key: %+v", synced)
	}
}

func TestAttachmentDownload(t *testing.T) {
	t.Log("[REQ:WS-P0-005] [REQ:WS-P2-004]")
	st, ctx := newTestStudio(t)
	dir := t.TempDir()
	writeFixture(t, dir, "index.html", `<!doctype html><html><body><h1>Attach</h1></body></html>`)
	work, _ := st.CreateWork(ctx, CreateWorkInput{Title: "Attach Fixture", ProjectID: "general"})
	v, _ := st.AddVersion(ctx, AddVersionInput{WorkID: work.ID, Path: dir, Label: "v1"})
	att, err := st.AttachFile(ctx, v.ID, "notes.txt", []byte("attachment body"))
	if err != nil {
		t.Fatal(err)
	}
	id, _ := att["id"].(string)
	rec := httptest.NewRecorder()
	st.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/versions/"+v.ID+"/attachments/"+id, nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "attachment body" {
		t.Fatalf("attachment download failed: %d %q", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "notes.txt") {
		t.Fatalf("missing attachment filename header: %q", rec.Header().Get("Content-Disposition"))
	}
}

func TestParseLighthouseReport(t *testing.T) {
	t.Log("[REQ:WS-P0-004]")
	raw := []byte(`{"categories":{"performance":{"score":0.87},"accessibility":{"score":0.96},"best-practices":{"score":1},"seo":{"score":0.9}}}`)
	scores, err := parseLighthouseReport(raw)
	if err != nil {
		t.Fatal(err)
	}
	if scores.Perf != 87 || scores.A11y != 96 || scores.BP != 100 || scores.SEO != 90 {
		t.Fatalf("unexpected lighthouse scores: %+v", scores)
	}
	if _, err := parseLighthouseReport([]byte(`{"categories":{}}`)); err == nil {
		t.Fatal("missing performance category should error rather than invent a score")
	}
}

func TestEnrichLighthouseRunsOnlyRealCLI(t *testing.T) {
	t.Log("[REQ:WS-P2-002]")
	binDir := t.TempDir()
	script := `#!/bin/sh
out=""
for arg in "$@"; do
  case "$arg" in
    --output-path=*) out="${arg#--output-path=}" ;;
  esac
done
cat > "$out" <<'JSON'
{"categories":{"performance":{"score":0.91},"accessibility":{"score":0.95},"best-practices":{"score":1},"seo":{"score":0.89}}}
JSON
`
	if err := os.WriteFile(filepath.Join(binDir, "lighthouse"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))
	c := &CaptureService{}
	payload := map[string]any{
		"metrics": map[string]any{
			"desktop":    map[string]any{"lcp": 0.4},
			"mobile":     map[string]any{"lcp": 0.5},
			"lighthouse": map[string]any{"available": false},
			"measuredBy": "playwright-chromium",
		},
	}
	c.enrichLighthouse(context.Background(), "http://127.0.0.1/preview/x", t.TempDir(), payload)
	metrics := payload["metrics"].(map[string]any)
	lh := metrics["lighthouse"].(map[string]any)
	if lh["available"] != true {
		t.Fatalf("lighthouse should be available after real run: %+v", lh)
	}
	desktop := metrics["desktop"].(map[string]any)
	mobile := metrics["mobile"].(map[string]any)
	if desktop["perf"] != 91 || desktop["a11y"] != 95 || mobile["seo"] != 89 {
		t.Fatalf("lighthouse scores not merged: desktop=%+v mobile=%+v", desktop, mobile)
	}
	if metrics["measuredBy"] != "playwright-chromium + lighthouse" {
		t.Fatalf("measuredBy not updated: %v", metrics["measuredBy"])
	}
}

func TestFeedbackEntryThreadAndOptionalVerdict(t *testing.T) {
	t.Log("[REQ:WS-P0-005] [REQ:WS-P1-005]")
	st, ctx := newTestStudio(t)
	dir := t.TempDir()
	writeFixture(t, dir, "index.html", `<!doctype html><html><body><h1>Thread</h1></body></html>`)
	work, _ := st.CreateWork(ctx, CreateWorkInput{Title: "Thread Fixture", ProjectID: "general"})
	v, _ := st.AddVersion(ctx, AddVersionInput{WorkID: work.ID, Path: dir, Label: "v1"})
	if _, err := st.AddFeedbackEntry(ctx, v.ID, FeedbackEntryInput{}); err == nil {
		t.Fatal("empty feedback entry should be rejected")
	}
	// Text-only note: no verdict means the version stays in review.
	note, err := st.AddFeedbackEntry(ctx, v.ID, FeedbackEntryInput{Body: "Hero works. Proof note still reads like a disclaimer."})
	if err != nil {
		t.Fatal(err)
	}
	if note.Verdict != "" || note.Author != "You" || note.Initials == "" {
		t.Fatalf("unexpected note entry: %+v", note)
	}
	cur, _, _ := st.GetVersionByID(ctx, v.ID)
	if cur.Feedback.Recorded || len(cur.Feedback.Entries) != 1 || cur.Status != "in_review" {
		t.Fatalf("note-only entry should not record a verdict: recorded=%v entries=%d status=%s", cur.Feedback.Recorded, len(cur.Feedback.Entries), cur.Status)
	}
	att, err := st.UploadAttachment(ctx, v.ID, "note.txt", []byte("evidence"))
	if err != nil {
		t.Fatal(err)
	}
	attID, _ := att["id"].(string)
	verdictEntry, err := st.AddFeedbackEntry(ctx, v.ID, FeedbackEntryInput{
		Body: "Ship this direction after the pricing fix.", Verdict: "Promising",
		Ratings: map[string]int{"clarity": 8}, Markups: []map[string]any{{"id": "m1", "type": "pin", "coord": "viewport", "x": 0.5, "y": 0.2, "color": "#ff5757"}},
		Attachments: []map[string]any{att},
	})
	if err != nil {
		t.Fatal(err)
	}
	if verdictEntry.Verdict != "Promising" || verdictEntry.Ratings["clarity"] != 8 {
		t.Fatalf("unexpected verdict entry: %+v", verdictEntry)
	}
	cur, _, _ = st.GetVersionByID(ctx, v.ID)
	if !cur.Feedback.Recorded || cur.Feedback.Verdict != "Promising" || cur.Status != "reviewed" || len(cur.Feedback.Entries) != 2 {
		t.Fatalf("verdict entry did not update summary: %+v status=%s", cur.Feedback, cur.Status)
	}
	if len(cur.Feedback.Markups) != 1 || len(cur.Feedback.Attachments) != 1 || cur.Feedback.Scores["clarity"] != 8 {
		t.Fatalf("summary merge wrong: markups=%d atts=%d scores=%v", len(cur.Feedback.Markups), len(cur.Feedback.Attachments), cur.Feedback.Scores)
	}
	path, name, err := st.AttachmentFile(ctx, v.ID, attID)
	if err != nil || name != "note.txt" || path == "" {
		t.Fatalf("attachment file lookup failed: %v %q %q", err, path, name)
	}
	// Rating-only entry is valid and does not clear the recorded verdict.
	if _, err := st.AddFeedbackEntry(ctx, v.ID, FeedbackEntryInput{Ratings: map[string]int{"art": 9}}); err != nil {
		t.Fatal(err)
	}
	cur, _, _ = st.GetVersionByID(ctx, v.ID)
	if !cur.Feedback.Recorded || cur.Feedback.Verdict != "Promising" || len(cur.Feedback.Entries) != 3 || cur.Feedback.Scores["art"] != 9 {
		t.Fatalf("rating-only entry changed verdict or missed rating: %+v", cur.Feedback)
	}
	if _, err := st.AddFeedbackEntry(ctx, v.ID, FeedbackEntryInput{Ratings: map[string]int{"clarity": 11}}); err == nil {
		t.Fatal("out-of-range rating should be rejected")
	}
}

func TestLegacyFeedbackBackfill(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	st, err := NewAt(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writeFixture(t, dir, "index.html", `<!doctype html><html><body><h1>Legacy</h1></body></html>`)
	work, _ := st.CreateWork(ctx, CreateWorkInput{Title: "Legacy Fixture", ProjectID: "general"})
	v, _ := st.AddVersion(ctx, AddVersionInput{WorkID: work.ID, Path: dir, Label: "v1"})
	if _, err := st.SaveFeedback(ctx, v.ID, FeedbackInput{Verdict: "Approve", Notes: "Legacy recorded review", Recorded: true, Scores: map[string]int{"clarity": 9, "art": 8}, Markups: []map[string]any{{"id": "m-old", "type": "box", "x": 10, "y": 20, "w": 30, "h": 40}}}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	// Reopen: initSchema backfills the legacy feedback into the thread once.
	st2, err := NewAt(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	v2, _, err := st2.GetVersionByID(ctx, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(v2.Feedback.Entries) != 1 {
		t.Fatalf("expected one legacy entry, got %d", len(v2.Feedback.Entries))
	}
	entry := v2.Feedback.Entries[0]
	if entry.Verdict != "Approve" || entry.Body != "Legacy recorded review" || len(entry.Markups) != 1 || entry.Ratings["clarity"] != 9 || entry.Ratings["art"] != 8 || len(entry.Ratings) != 2 {
		t.Fatalf("legacy backfill wrong: %+v", entry)
	}
	// Reopening again must not duplicate the legacy entry.
	st2.Close()
	st3, err := NewAt(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	defer st3.Close()
	v3, _, _ := st3.GetVersionByID(ctx, v.ID)
	if len(v3.Feedback.Entries) != 1 {
		t.Fatalf("backfill duplicated entries: %d", len(v3.Feedback.Entries))
	}
}

func TestDryRunLeavesDraftAmendable(t *testing.T) {
	st, ctx := newTestStudio(t)
	work, err := st.CreateWork(ctx, CreateWorkInput{Title: "Draft options", ProjectID: "general"})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writeFixture(t, dir, "index.html", "<h1>Option A</h1>")
	v, err := st.AddVersion(ctx, AddVersionInput{WorkID: work.ID, Path: dir, Label: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("WS_VERIFY_HUB_DRY_RUN") != "1" {
		bin := t.TempDir()
		script := `#!/bin/sh
set -eu
test "$1 $2" = "conversations ask"
shift 2
dry=0
while [ "$#" -gt 0 ]; do
 case "$1" in
 --dry-run) dry=1;;
 --packet) packet=$2;;
 --explainer) page=$2;;
 --recommend) key=$2;;
 esac
 shift
done
test "$dry" = 1 && test -s "$packet" && test -s "$page" && test "$key" = approve
`
		if err = os.WriteFile(filepath.Join(bin, "notification-hub"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin)
	}
	d, err := st.CreateDecision(ctx, DecisionInput{WorkID: work.ID, VersionLabel: v.Label, Question: "Should the planner open on Today?", Recommendation: "Open on Today to show the next event immediately.", Send: true, DryRun: true})
	if err != nil || d.Status != "dry-run" || d.HubAsk != "" || d.ID != "" || len(d.Options) == 0 {
		t.Fatal(d, err)
	}
	if _, order, err := st.listDecisions(ctx); err != nil || len(order) != 0 {
		t.Fatal(order, err)
	}
	if dirs, err := filepath.Glob(filepath.Join(st.dataDir, ".decision-preview-*")); err != nil || len(dirs) > 0 {
		t.Fatal(dirs, err)
	}
	writeFixture(t, dir, "index.html", "<h1>Option B</h1>")
	if _, err = st.ReplaceVersion(ctx, ReplaceVersionInput{WorkID: work.ID, Label: "v1", Path: dir}); err != nil {
		t.Fatal(err)
	}
}
