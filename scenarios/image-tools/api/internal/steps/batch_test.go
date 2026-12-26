package steps

import (
	"context"
	"errors"
	"image-tools/internal/opid"
	"testing"
)

func TestBatchRequiresAccessAndKeepsIndividualUndo(t *testing.T) {
	e, _, stop := fixture(t, t.TempDir())
	defer stop()
	ctx := t.Context()
	e.Photos = sharedSource(upload(t, e, false))
	e.BatchAllowed = func(context.Context) bool { return false }
	strip := []Step{{ID: "first", Tool: opid.Adjust, Params: map[string]any{"brightness": 8}}}
	if _, err := e.Batch(ctx, "a", strip); !errors.Is(err, ErrLicense) {
		t.Fatal(err)
	}
	list, err := e.List(ctx, "a", "picture")
	if err != nil || len(list) != 0 {
		t.Fatal("denied batch changed library", err)
	}
	e.BatchAllowed = nil
	if _, err := e.Batch(ctx, "", strip); err == nil {
		t.Fatal("missing photo")
	}
	a, err := e.Batch(ctx, "a", strip)
	if err != nil {
		t.Fatal(err)
	}
	first := wait(t, e, a.Picture.ID, "completed")
	if first.Revision == a.Before || len(first.Steps) != 1 {
		t.Fatal(first)
	}
	e.BatchAllowed = func(context.Context) bool { return true }
	strip[0].ID = "second"
	b, err := e.Batch(ctx, "a", strip)
	if err != nil {
		t.Fatal(err)
	}
	second := wait(t, e, b.Picture.ID, "completed")
	if b.Before != first.Revision || second.ID != first.ID || len(second.Steps) != 2 {
		t.Fatal("did not append", second)
	}
	e.BatchAllowed = func(context.Context) bool { return false }
	restored, err := e.Restore(ctx, second.ID, b.Before)
	if err != nil || restored.ResultRef != first.ResultRef {
		t.Fatal("undo should remain free", restored, err)
	}
}
