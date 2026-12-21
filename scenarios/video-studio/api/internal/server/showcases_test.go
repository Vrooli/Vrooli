package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"video-studio/internal/quality"
	"video-studio/internal/store"
)

func TestShowcaseReviewAndPrompt(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(e.store.UpsertFormat(ctx, store.FormatRecord{Key: "paper", Name: "Paper", Status: "active"}))
	for _, purpose := range []string{"showcase", "concept"} {
		check(e.store.UpsertWork(ctx, store.Work{ID: purpose, Title: purpose, Purpose: purpose, FormatKey: "paper"}))
		for _, suffix := range []string{"1", "2"} {
			check(e.store.UpsertVersion(ctx, store.Version{ID: purpose + suffix, WorkID: purpose}))
		}
	}
	get := func() quality.ShowcaseRoute {
		resp, raw := e.req(t, "GET", "/api/v1/quality/showcases?count=1", nil, nil)
		var result struct{ Batch []quality.ShowcaseRoute }
		if resp.StatusCode != 200 || len(raw) == 0 {
			t.Fatal(string(raw))
		}
		check(json.Unmarshal(raw, &result))
		if len(result.Batch) != 1 {
			t.Fatal(string(raw))
		}
		return result.Batch[0]
	}
	rate := func(id, reviewer string, n float64, note string) {
		_, err := e.store.AddReview(ctx, store.Review{VersionID: id, Reviewer: reviewer, Rating: &n, Decision: "publish_as_is", Feedback: note})
		check(err)
	}
	rate("concept1", "operator", 10, "production only")
	rate("showcase2", "automated", 10, "machine only")
	if r := get(); r.State != "unrated" || r.Rated != 0 || len(r.Examples) != 2 {
		t.Fatalf("%+v", r)
	}
	resp, raw := e.req(t, "PATCH", "/api/v1/versions/showcase1/metadata", map[string]any{"models": map[string]string{"edit": "model-A"}, "audio_codec": "aac"}, nil)
	if resp.StatusCode != 200 {
		t.Fatal(string(raw))
	}
	rate("showcase1", "operator", 9.5, "hold final frame")
	r := get()
	if r.State != "verified" || r.Rated != 1 || r.Approved != 1 || r.Examples[0].Models["edit"] != "model-A" || r.Examples[1].Review != nil || len(r.Examples[1].Models) != 0 {
		t.Fatalf("%+v", r)
	}
	resp, raw = e.req(t, "GET", "/api/v1/quality/prompt?format=paper&posture=adaptive", nil, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "hold final frame") || strings.Contains(string(raw), "production only") || strings.Contains(string(raw), "machine only") {
		t.Fatal(string(raw))
	}
	rate("showcase2", "operator", 0, "cut failed")
	if r := get(); r.Rated != 2 || r.Approved != 1 {
		t.Fatalf("%+v", r)
	}
}
