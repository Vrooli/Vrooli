package studio

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReviewSchedule(t *testing.T) {
	s, ctx := newTestStudio(t)
	p, n, err := s.loadReviewSettings(ctx)
	if err != nil || n != 0 || p.Sessions != 1 || !p.Enabled || !p.Notifications {
		t.Fatalf("%+v %d %v", p, n, err)
	}
	dir := t.TempDir()
	writeFixture(t, dir, "index.html", "<html></html>")
	w, err := s.CreateWork(ctx, CreateWorkInput{Title: "Example", ProjectID: "general"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AddVersion(ctx, AddVersionInput{WorkID: w.ID, Path: dir, Label: "v1"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateDecision(ctx, DecisionInput{WorkID: w.ID, VersionLabel: "v1", Question: "Ship?", Recommendation: "Approve"}); err != nil {
		t.Fatal(err)
	}
	put := func(body string, want int) {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("PUT", "/api/v1/settings/reviews", strings.NewReader(body)))
		if rec.Code != want {
			t.Fatal(rec.Code, rec.Body.String())
		}
	}
	body := `{"enabled":true,"notifications":false,"sessions":2,"minutesPerItem":7,"maxMinutes":40}`
	put(body, 200)
	put(strings.Replace(body, "sessions\":2", "sessions\":4", 1), 400)
	put("{}", 400)
	p, n, err = s.loadReviewSettings(ctx)
	if err != nil || n != 1 || p.Sessions != 2 || p.Notifications || p.MinutesPerItem != 7 || p.MaxMinutes != 40 {
		t.Fatalf("%+v %d %v", p, n, err)
	}
}

func TestPendingReviews(t *testing.T) {
	w := Work{ID: "w", Versions: []Version{{ID: "w--2", Label: "2", Status: "approved"}, {ID: "w--1", Label: "1", Status: "in_review"}}}
	check := func(want int) {
		items, _ := buildReviews([]string{"w"}, map[string]Work{"w": w}, nil, nil)
		n := 0
		for _, item := range items {
			if item.Pending {
				n++
			}
		}
		if n != want {
			t.Fatalf("%+v: want %d pending", items, want)
		}
	}
	check(0)
	w.Versions[0].Status = "in_review"
	check(1)
	w.Lifecycle = "complete"
	check(0)
}
