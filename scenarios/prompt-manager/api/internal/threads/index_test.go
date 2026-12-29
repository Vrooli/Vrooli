package threads

import (
	"context"
	"errors"
	"testing"

	"prompt-manager/internal/testsqlite"
)

func TestPendingReceiptCannotChangeOwnerOrRun(t *testing.T) {
	ctx := context.Background()
	db := testsqlite.Open(t)
	if _, err := db.Primary().Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	index := New(db)
	thread := Thread{FirstRequestID: "first", AgentID: "agent", TeamID: "team"}
	if reserved, err := index.Reserve(ctx, "a", thread, false); err != nil || reserved {
		t.Fatal("claimed a legacy task")
	}
	if reserved, err := index.Reserve(ctx, "", thread, true); err != nil || reserved {
		t.Fatal("indexed an unverified request")
	}
	if reserved, err := index.Reserve(ctx, "a", thread, true); err != nil || !reserved {
		t.Fatal("missing reservation", err)
	}
	restored := New(db)
	rows, err := restored.List(ctx, "a", "agent", "team")
	if err != nil || len(rows) != 1 || rows[0].RunID != "" || rows[0].FirstRequestID != "first" {
		t.Fatal("pending history", rows, err)
	}
	if _, err := restored.Reserve(ctx, "b", thread, true); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if err := restored.Accept(ctx, "b", "first", "other"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	for range 2 {
		if err := restored.Accept(ctx, "a", "first", "accepted"); err != nil {
			t.Fatal(err)
		}
	}
	if err := restored.Accept(ctx, "a", "first", "different"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	owner, got, err := restored.Lookup(ctx, "accepted")
	if owner != "a" || got.FirstRequestID != "first" || err != nil {
		t.Fatal("lost accepted run", err)
	}
}
