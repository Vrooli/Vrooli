package studio

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTraceBelongsToSnapshot(t *testing.T) {
	t.Log("[REQ:WS-P0-006]")
	s, ctx := newTestStudio(t)
	w, err := s.CreateWork(ctx, CreateWorkInput{Title: "Input binding", ProjectID: "general"})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writeFixture(t, dir, "index.html", "<h1>Study</h1>")
	v, err := s.AddVersion(ctx, AddVersionInput{WorkID: w.ID, Path: dir, Label: "study"})
	if err != nil {
		t.Fatal(err)
	}
	put := func(trace map[string]any, status int) {
		t.Helper()
		data, _ := json.Marshal(trace)
		r := httptest.NewRequest("PUT", "/api/v1/versions/"+v.ID+"/inputs", strings.NewReader(string(data)))
		out := httptest.NewRecorder()
		s.Handler().ServeHTTP(out, r)
		if out.Code != status {
			t.Fatalf("%d: %s", out.Code, out.Body.String())
		}
	}
	put(nil, 400)
	put(map[string]any{"sourceHash": "stale"}, 409)
	put(map[string]any{"prompt": "Draw a study"}, 200)
	if _, err = s.SaveFeedback(ctx, v.ID, FeedbackInput{Verdict: "Promising", Recorded: true}); err != nil {
		t.Fatal(err)
	}
	put(map[string]any{"prompt": "altered"}, 409)
	got, _, err := s.GetVersionByID(ctx, v.ID)
	if err != nil || got.Trace["prompt"] != "Draw a study" || got.Trace["sourceHash"] != v.SourceHash {
		t.Fatal(got.Trace, err)
	}
}

func TestCompareEntryAndItsParent(t *testing.T) {
	t.Log("[REQ:WS-P0-005]")
	s, ctx := newTestStudio(t)
	w, err := s.CreateWork(ctx, CreateWorkInput{Title: "Compare", ProjectID: "general"})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, step := range []struct{ label, parent string }{{"v1", ""}, {"v4", ""}, {"v4.1", ""}, {"study", "v1"}} {
		writeFixture(t, dir, "index.html", step.label)
		if _, err = s.AddVersion(ctx, AddVersionInput{WorkID: w.ID, Path: dir, Label: step.label, Revises: step.parent}); err != nil {
			t.Fatal(err)
		}
	}
	entry := "study"
	if _, err = s.patchWork(ctx, w.ID, workPatch{PrimaryLabel: &entry}); err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct{ query, base, next string }{{"", "v1", "study"}, {"?compare=v4.1", "v4", "v4.1"}, {"?base=v4", "v4", "study"}} {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/works/"+w.ID+"/compare"+check.query, nil))
		var result struct{ Base, Compare Version }
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || result.Base.Label != check.base || result.Compare.Label != check.next {
			t.Fatalf("%s got %s -> %s: %v", check.query, result.Base.Label, result.Compare.Label, err)
		}
	}
	if round2(-1.238) != -1.24 {
		t.Fatal("negative performance delta rounded toward zero")
	}
}
