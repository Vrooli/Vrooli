package studio

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestLearningAcrossRevisions(t *testing.T) {
	t.Log("[REQ:WS-P2-005]")
	s, ctx := newTestStudio(t)
	w, err := s.CreateWork(ctx, CreateWorkInput{Title: "Revision learning", ProjectID: "general"})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	add := func(label, base string) Version {
		writeFixture(t, dir, "index.html", "<h1>"+label+"</h1>")
		v, err := s.AddVersion(ctx, AddVersionInput{WorkID: w.ID, Path: dir, Label: label, Revises: base})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	read := func(id string) Version {
		v, _, err := s.GetVersionByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	capture := func(v Version, engine, status string) {
		err := s.recordCapture(ctx, v.ID, v.SourceHash, map[string]any{"engine": engine, "captured_at": nowISO(), "checks": []Check{{"Horizontal overflow", status, "320px"}, {"Structure", "info", "ok"}}})
		if err != nil {
			t.Fatal(err)
		}
	}
	first := add("v1", "")
	capture(first, "browser", "warn")
	capture(first, "browser", "bad")
	first = read(first.ID)
	if len(first.Findings) != 1 || first.Findings[0].Severity != "high" {
		t.Fatal(first.Findings)
	}
	if _, err := s.AddFinding(ctx, first.ID, Finding{Title: "Improve focus order"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReplaceVersion(ctx, ReplaceVersionInput{WorkID: w.ID, Label: "v1", Path: dir}); err == nil {
		t.Fatal("overwrote review")
	}
	if v := add("v1-hero", ""); len(v.Findings) != 0 {
		t.Fatal(v.Findings)
	}
	second := add("v2", "")
	if second.Revises != "v1" || len(second.Findings) != 2 || second.Findings[0].CarriedFrom != "v1" {
		t.Fatal(second.Findings)
	}
	capture(second, "static", "pass")
	if read(second.ID).Findings[0].State != "open" {
		t.Fatal("static pass closed browser finding")
	}
	capture(second, "browser", "pass")
	if read(second.ID).Findings[0].State != "resolved" || read(first.ID).Findings[0].State != "open" {
		t.Fatal("wrong revision resolved")
	}
	checkQueue := func(count int) {
		t.Helper()
		ledger, err := s.qualityLedger(ctx)
		if err != nil || len(ledger.FixQueue) != count {
			t.Fatalf("queue = %+v, want %d, error %v", ledger.FixQueue, count, err)
		}
		for _, item := range ledger.FixQueue {
			if item.VersionLabel == "v1" {
				t.Fatal("superseded finding in queue")
			}
		}
	}
	checkQueue(1)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/works/"+w.ID+"/brief?label=v2", nil))
	var got struct {
		OpenFindings []Finding
		Feedback     *Feedback
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.Feedback != nil || len(got.OpenFindings) != 1 || got.OpenFindings[0].Title != "Improve focus order" {
		t.Fatal(rec.Body.String())
	}
	if v := add("next-hero", "v2"); len(v.Findings) != 1 || v.Revises != "v2" {
		t.Fatal(v.Findings)
	}
	if _, err := s.AddFeedbackEntry(ctx, second.ID, FeedbackEntryInput{Body: "Retain focus order", Ratings: map[string]int{"clarity": 6}}); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/works/"+w.ID+"/brief?label=v2", nil))
	if json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.Feedback == nil || got.Feedback.Verdict != "" || len(got.Feedback.Scores) != 1 || got.Feedback.Scores["clarity"] != 6 {
		t.Fatal(rec.Body.String())
	}
	capture(second, "browser", "warn")
	if read(second.ID).Findings[0].State != "open" {
		t.Fatal("regression ignored")
	}
	checkQueue(2)
	if _, err := s.UpdateFindingState(ctx, second.ID, first.Findings[0].ID, "dismissed"); err != nil {
		t.Fatal(err)
	}
	capture(second, "browser", "warn")
	if read(second.ID).Findings[0].State != "dismissed" {
		t.Fatal("dismissal lost")
	}
	checkQueue(1)
	add("alternative", "v1")
	checkQueue(3)
	if err := s.recordCapture(ctx, second.ID, "stale", map[string]any{"captured_at": nowISO()}); err == nil {
		t.Fatal("accepted stale capture")
	}
}
