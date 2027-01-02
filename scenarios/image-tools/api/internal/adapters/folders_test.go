package adapters

import (
	"context"
	"testing"

	"image-tools/internal/access"
)

func TestOrganizingStylesAffectsOnlyThisOwner(t *testing.T) {
	db := newStateDB(t)
	ctx := context.Background()
	other := access.WithOwner(ctx, "other")
	f := Folders{DB: db}
	move := func(ctx context.Context, dest string) {
		if err := f.Move(ctx, "ink", dest); err != nil {
			t.Fatal(err)
		}
		list, err := f.List(ctx)
		if err != nil || list["ink"] != dest {
			t.Fatalf("got %v %v", list, err)
		}
	}
	move(ctx, "Landscape")
	move(ctx, "Print")
	move(other, "Sketch")
	move(other, "")
	if list, err := (Folders{DB: db}).List(ctx); err != nil || list["ink"] != "Print" {
		t.Fatalf("owner's folder changed %v %v", list, err)
	}
}
