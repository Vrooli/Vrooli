package server

import (
	"context"
	"strings"
	"testing"
	"video-studio/internal/store"
)

func TestLinkedBaseline(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(e.store.UpsertWork(ctx, store.Work{ID: "pair", Title: "pair", Purpose: "supporting"}))
	sha := strings.Repeat("a", 64)
	check(e.store.UpsertVersion(ctx, store.Version{ID: "cut", WorkID: "pair", Sha256: sha, Role: "master", Status: "deliverable"}))
	rating := 3.5
	_, err := e.store.AddReview(ctx, store.Review{VersionID: "cut", Rating: &rating, Source: "catalog"})
	check(err)
	link := func(id, digest string, status int) {
		resp, raw := e.req(t, "POST", "/api/v1/works/"+id+"/baselines", map[string]string{"title": "Film", "version_id": "cut", "at": "2026-11-28", "manifest_path": "fixture", "sha256": digest}, nil)
		if resp.StatusCode != status {
			t.Fatalf("%d %s", resp.StatusCode, raw)
		}
	}
	link("film", strings.Repeat("b", 64), 400)
	link("film", sha, 200)
	link("film", sha, 200)
	link("other", sha, 400)
	if _, err := e.store.GetWork(ctx, "other"); err != store.ErrNotFound {
		t.Fatal("created spurious concept")
	}
	film, err := e.store.GetWork(ctx, "film")
	check(err)
	if len(film.Versions) != 1 || film.Versions[0].ID != "cut" || film.Versions[0].Baseline == nil || len(film.Versions[0].Reviews) != 0 {
		t.Fatalf("%+v", film)
	}
	check(e.store.UpsertVersion(ctx, store.Version{ID: "draft", WorkID: "film", Role: "master", Status: "draft"}))
	film, err = e.store.GetWork(ctx, "film")
	check(err)
	if queuePrimaryVersion(film).ID != "draft" || film.Versions[1].ID != "cut" {
		t.Fatal("old baseline took precedence")
	}
	pair, err := e.store.GetWork(ctx, "pair")
	check(err)
	if len(pair.Versions) != 1 || len(pair.Versions[0].Reviews) != 1 || pair.Versions[0].Role != "master" {
		t.Fatal("original review changed")
	}
}
