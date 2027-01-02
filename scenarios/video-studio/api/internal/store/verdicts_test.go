package store

import (
	"context"
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

func TestLibraryAndSortUseCurrentOperatorScore(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	s := New(db)
	if err = s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"archived", "top", "small", "machine", "zero"} {
		if err = s.UpsertWork(ctx, Work{ID: id, Title: id, Scope: "project"}); err != nil {
			t.Fatal(err)
		}
		if err = s.UpsertVersion(ctx, Version{ID: id, WorkID: id, Role: "master"}); err != nil {
			t.Fatal(err)
		}
	}
	add := func(id, who string, n, scale float64, d string) {
		t.Helper()
		r := Review{VersionID: id, Reviewer: who, Scale: scale, Decision: d, ReviewedAt: "2026-01-01T12:45:03Z", CreatedAt: "2026-01-01T12:45:03Z", Feedback: "keep the note"}
		if n >= 0 {
			r.Rating = &n
		}
		if _, err := s.AddReview(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	add("archived", "operator", 10, 10, "publish_as_is")
	add("archived", "operator", -1, 10, "hold")
	add("machine", "auto", 100, 100, "publish_as_is")
	add("top", "operator", 4, 5, "")
	add("top", "operator", -1, 5, "")
	add("small", "operator", 10, 100, "")
	add("zero", "operator", 0, 10, "")
	st, err := s.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.RatedVersions != 3 || len(st.TopRated) != 3 || st.TopRated[0].WorkID != "top" || *st.TopRated[0].Rating != 8 || *st.TopRated[2].Rating != 0 {
		t.Errorf("stats included superseded or incomparable scores: %d %+v", st.RatedVersions, st.TopRated)
	}
	rows, n, err := s.ListWorks(ctx, ListFilter{Sort: "rating"})
	if err != nil || n != 5 {
		t.Fatalf("%v %d", err, n)
	}
	if rows[0].ID != "top" || rows[1].ID != "small" || rows[2].ID != "zero" {
		t.Errorf("order %s %s %s", rows[0].ID, rows[1].ID, rows[2].ID)
	}
	scores, err := s.WorkScores(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range scores {
		switch w.Title {
		case "top":
			if w.RatedVersions != 1 || w.BestRating != 8 {
				t.Errorf("wrong library evidence %+v", w)
			}
		case "machine", "archived":
			if w.RatedVersions != 0 {
				t.Errorf("bad evidence %+v", w)
			}
		}
	}
	w, err := s.GetWork(ctx, "top")
	if err != nil {
		t.Fatal(err)
	}
	rev := w.Versions[0].Reviews
	if len(rev) != 2 || rev[0].CurrentOperatorReview || !rev[1].CurrentOperatorReview || *rev[1].OperatorScore != 8 || *rev[1].Rating != 4 || rev[1].Scale != 5 {
		t.Errorf("current and historical events %+v", rev)
	}
}
