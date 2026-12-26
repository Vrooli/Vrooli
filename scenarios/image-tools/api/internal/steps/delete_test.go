package steps

import (
	"context"
	"errors"
	"image-tools/internal/access"
	"image-tools/internal/opid"
	"testing"
)

type sharedSource string

func (s sharedSource) PhotoFacts(context.Context, string, string) (string, map[string]string, error) {
	return string(s), nil, nil
}

func TestEmptyTrashReleasesOnlyTheLastClaimAndPreservesKeep(t *testing.T) {
	e, _, stop := fixture(t, t.TempDir())
	defer stop()
	ctx := t.Context()
	owner := access.Owner(ctx)
	e.Photos = sharedSource(upload(t, e, false))
	edit := func(photo string) Picture {
		t.Helper()
		p, err := e.Edit(ctx, "", Input{PhotoID: photo, Steps: []Step{
			{ID: "first", Tool: opid.Adjust, Params: map[string]any{"brightness": 14}},
			{ID: "next", Tool: opid.Adjust, Params: map[string]any{"brightness": 8}},
		}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	erase := func(photo string) error {
		t.Helper()
		tx, err := e.DB.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if err = DeletePhoto(ctx, tx, owner, photo); err != nil {
			return err
		}
		return tx.Commit()
	}
	p := edit("source")
	if _, err := e.Render(ctx, p.ID, p.Revision, false); err != nil {
		t.Fatal(err)
	}
	done := wait(t, e, p.ID, "completed")
	if err := e.Keep(ctx, done.ResultRef); err != nil {
		t.Fatal(err)
	}
	draft := edit("copy")
	if draft.Steps[0].ResultRef != done.Steps[0].ResultRef {
		t.Fatal(draft.Steps)
	}
	if _, err := e.DB.ExecContext(ctx, "UPDATE step_run SET status='running' WHERE revision_id=?", p.Revision); err != nil {
		t.Fatal(err)
	}
	if err := erase("source"); !errors.Is(err, ErrConflict) {
		t.Fatalf("running render erased: %v", err)
	}

	if _, err := e.DB.ExecContext(ctx, "UPDATE step_run SET status='completed' WHERE revision_id=?", p.Revision); err != nil {
		t.Fatal(err)
	}
	kept := func(ref string) bool {
		t.Helper()
		var kept bool
		if err := e.DB.QueryRowContext(ctx, "SELECT kept FROM protected_output WHERE owner_key=? AND ref=?", owner, ref).Scan(&kept); err != nil {
			t.Fatal(err)
		}
		return kept
	}
	if err := erase("source"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Get(ctx, p.ID, ""); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	copy, err := e.Get(ctx, draft.ID, "")
	if err != nil || !kept(done.Steps[0].ResultRef) || copy.Steps[0].ResultRef != done.Steps[0].ResultRef {
		t.Fatal("lost the surviving draft", err)
	}
	if err := erase("copy"); err != nil {
		t.Fatal(err)
	}
	if kept(done.Steps[0].ResultRef) || !kept(done.ResultRef) {
		t.Fatal("claim survived without a revision or explicit keep was dropped")
	}
}
