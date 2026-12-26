package store

import (
	"context"
	"database/sql"
	_ "modernc.org/sqlite"
	"testing"
)

func TestWorkPurposeSurvivesReimport(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	s := New(db)
	for i := 0; i < 2; i++ {
		if err := s.Init(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for _, w := range []Work{{ID: "film", Purpose: "concept"}, {ID: "test", Purpose: "showcase"}, {ID: "unknown"}, {ID: "film", Title: "new"}} {
		if err := s.UpsertWork(ctx, w); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"partial", "film"} {
		if err := s.UpsertWorkWithDefault(ctx, Work{ID: id}, "supporting"); err != nil {
			t.Fatal(err)
		}
	}
	for purpose, id := range map[string]string{"supporting": "partial", "concept": "film", "showcase": "test", "unclassified": "unknown"} {
		works, total, err := s.ListWorks(ctx, ListFilter{Purpose: purpose})
		if err != nil || total != 1 || len(works) != 1 || works[0].ID != id || works[0].Purpose != purpose {
			t.Fatalf("%s: %#v total %d err %v", purpose, works, total, err)
		}
	}
	if _, err := s.UpdateWork(ctx, "test", map[string]string{"purpose": "fake"}); err == nil {
		t.Fatal("accepted unknown purpose")
	}
}
