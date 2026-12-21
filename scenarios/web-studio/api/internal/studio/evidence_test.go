package studio

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEvidenceIsolation(t *testing.T) {
	s, ctx := newTestStudio(t)
	dir := t.TempDir()
	writeFixture(t, dir, "index.html", "<h1>Evidence</h1>")
	w, err := s.CreateWork(ctx, CreateWorkInput{Title: "Fixture", ProjectID: "general"})
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.AddVersion(ctx, AddVersionInput{WorkID: w.ID, Path: dir, Label: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	target := map[string]any{"kind": "skill", "resourceId": "polish", "revision": "abc", "confirmed": true}
	save := func() {
		if err := s.SaveInputs(ctx, v.ID, map[string]any{"blocks": []any{}, "runId": "evidence", "resourceUses": []any{target, target}}); err != nil {
			t.Fatal(err)
		}
	}
	save()
	handler := s.routes()
	call := func(body string, status int) string {
		t.Helper()
		method := "POST"
		if body == "" {
			method = "GET"
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/v1/evidence", strings.NewReader(body))
		if status != 403 {
			req.Header.Set("Sec-Fetch-Site", "same-origin")
		}
		handler.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%d: %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	body := fmt.Sprintf(`{"context":"work","versionId":%q,"kind":"skill","resourceId":"polish","revision":"abc","note":"Observed spacing","source":"ai","execution":4}`, v.ID)
	call(strings.Replace(body, "abc", "def", 1), 422)
	call(strings.Replace(body, "work", "showcase", 1), 422)
	call(strings.Replace(body, ":4}", ":0}", 1), 400)
	call(body, 200)
	call(strings.Replace(body, ":4}", ":3}", 1), 200)
	call(strings.Replace(body, "ai", "operator", 1), 403)
	call(strings.Replace(body, "ai", "operator", 1), 200)
	var got struct {
		Uses    []ResourceUse
		Entries []Assessment
	}
	raw := call("", 200)
	if json.Unmarshal([]byte(raw), &got) != nil || len(got.Uses) != 1 || len(got.Entries) != 2 || got.Entries[0].Execution == nil || *got.Entries[0].Execution != 3 || strings.Contains(raw, "fidelity") {
		t.Fatal(raw)
	}
	target["confirmed"] = false
	save()
	if raw := call("", 200); strings.Contains(raw, "polish") {
		t.Fatal(raw)
	}
	target["confirmed"] = true
	save()
	if _, err = s.db.ExecContext(ctx, "UPDATE versions SET source_hash='new' WHERE id=?", v.ID); err != nil {
		t.Fatal(err)
	}
	if raw := call("", 200); strings.Contains(raw, "execution") {
		t.Fatal(raw)
	}
}

func TestEvidenceUpgrade(t *testing.T) {
	s, ctx := newTestStudio(t)
	dir := t.TempDir()
	writeFixture(t, dir, "index.html", "<h1>Upgrade</h1>")
	w, err := s.CreateWork(ctx, CreateWorkInput{Title: "Upgrade", ProjectID: "general"})
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.AddVersion(ctx, AddVersionInput{WorkID: w.ID, Path: dir, Label: "v1"})
	if err != nil || len(v.Feedback.Scores) != 0 {
		t.Fatal(err, v.Feedback.Scores)
	}
	if _, err = s.AddFeedbackEntry(ctx, v.ID, FeedbackEntryInput{Ratings: map[string]int{"clarity": 6}}); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{"DROP TABLE resource_evidence", "DROP TABLE legacy_score_backup", `UPDATE feedback SET scores_json='{"clarity":6,"art":8,"motion":6,"craft":8,"conversion":5}'`} {
		if _, err = s.db.ExecContext(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.initSchema(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.ExecContext(ctx, "SELECT 1 FROM resource_evidence"); err != nil {
		t.Fatal(err)
	}
	read := func(key string, want int) {
		got, _, err := s.GetVersionByID(ctx, v.ID)
		if err != nil || len(got.Feedback.Scores) != 1 || got.Feedback.Scores[key] != want {
			t.Fatal(err, got.Feedback.Scores)
		}
	}
	read("clarity", 6)
	if _, err = s.SaveFeedback(ctx, v.ID, FeedbackInput{Scores: map[string]int{"art": 8}}); err != nil {
		t.Fatal(err)
	}
	if err = s.initSchema(ctx); err != nil {
		t.Fatal(err)
	}
	read("art", 8)
}

func TestEvidenceRequiresCompletedShowcase(t *testing.T) {
	s, ctx := newTestStudio(t)
	if _, err := s.db.ExecContext(ctx, `INSERT INTO lab_jobs(id,kind,resource_id,revision,specimen_id,status,payload) VALUES('job','style','folio','r1','example','claimed','{}')`); err != nil {
		t.Fatal(err)
	}
	assess := func(status int) {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/evidence", strings.NewReader(`{"versionId":"job","kind":"style","resourceId":"folio","revision":"r1","context":"showcase","note":"Strong hierarchy","source":"ai","fidelity":4}`)))
		if rec.Code != status {
			t.Fatal(rec.Code, rec.Body.String())
		}
	}
	assess(422)
	if _, err := s.db.ExecContext(ctx, "UPDATE lab_jobs SET status='complete' WHERE id='job'"); err != nil {
		t.Fatal(err)
	}
	assess(200)
	for _, context := range []string{"work", "showcase"} {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/evidence?context="+context, nil))
		if rec.Code != 200 || strings.Contains(rec.Body.String(), "Strong hierarchy") != (context == "showcase") {
			t.Fatal(rec.Body.String())
		}
	}
}
