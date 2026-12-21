package studio

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAutomaticNotifications(t *testing.T) {
	st, ctx := newTestStudio(t)
	bin := t.TempDir()
	out := filepath.Join(bin, "calls")
	t.Setenv("CALLS", out)
	t.Setenv("PATH", bin)
	if err := os.WriteFile(filepath.Join(bin, "notification-hub"), []byte(`#!/bin/sh
echo "$*" >> "$CALLS"
echo '{"ask_id":"ask_test"}'
`), 0755); err != nil {
		t.Fatal(err)
	}
	st.liveNotifications = true
	dir := t.TempDir()
	writeFixture(t, dir, "index.html", "<html></html>")
	work, err := st.CreateWork(ctx, CreateWorkInput{Title: "Sample", ProjectID: "general"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.AddVersion(ctx, AddVersionInput{WorkID: work.ID, Path: dir, Label: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	in := DecisionInput{WorkID: work.ID, VersionLabel: "v1", Question: "Ship?", Recommendation: "Approve"}
	d, err := st.CreateDecision(ctx, in)
	if err != nil || d.HubAsk != "ask_test" {
		t.Fatalf("%+v %v", d, err)
	}
	put := func(body string, want int) {
		w := httptest.NewRecorder()
		st.Handler().ServeHTTP(w, httptest.NewRequest("PUT", "/api/v1/settings/notifications", strings.NewReader(body)))
		if w.Code != want {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	put(`{"created":false}`, 400)
	put(`{"created":false,"updated":false,"decisions":false}`, 200)
	_, err = st.CreateWork(ctx, CreateWorkInput{Title: "Muted", ProjectID: "general"})
	if err != nil {
		t.Fatal(err)
	}
	d, err = st.CreateDecision(ctx, in)
	if err != nil || d.HubAsk != "" {
		t.Fatalf("%+v %v", d, err)
	}
	calls, err := os.ReadFile(out)
	if err != nil || strings.Count(string(calls), "notifications send") != 2 || strings.Count(string(calls), "conversations ask") != 1 {
		t.Fatalf("%s %v", calls, err)
	}
}
