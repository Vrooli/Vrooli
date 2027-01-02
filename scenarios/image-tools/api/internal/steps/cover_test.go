package steps

import (
	"context"
	"image-tools/internal/opid"
	"image-tools/internal/safety"
	"testing"
)

func TestCoverFollowsAllIngredientsAfterReopening(t *testing.T) {
	e, _, stop := fixture(t, t.TempDir())
	defer stop()
	key := upload(t, e, true)
	hash, err := e.check(t.Context(), key)
	if err != nil {
		t.Fatal(err)
	}
	covered := false
	d := &safety.Decisions{PhotoFactsByHash: func(ctx context.Context, owner, digest string) (map[string]string, error) {
		if digest != hash || !covered {
			return nil, nil
		}
		return map[string]string{"picture.sexual": "yes", "picture.private": "no"}, nil
	}}
	ctx := safety.WithDecisions(t.Context(), d)
	for _, ingredient := range []Step{
		{Tool: opid.Adjust, InputRef: key},
		{Tool: opid.Adjust, MaskRef: key},
		{Tool: opid.Adjust, ReferenceRef: key},
		{Tool: opid.Composite, Plates: []Plate{{Ref: key, Width: 5, Height: 5}}},
		{Tool: opid.TextToImage, Params: map[string]any{"adapters": []any{map[string]any{"adapter_id": "pose", "conditioning_image_key": key}}}},
	} {
		ingredient.ID = "first"
		covered = false
		p, err := e.Edit(ctx, "", Input{Kind: "draft", Steps: []Step{ingredient}})
		if err != nil || p.InputCover {
			t.Fatal(ingredient, err, p)
		}
		covered = true
		reopened, err := e.Get(ctx, p.ID, "")
		if err != nil || !reopened.InputCover || !reopened.Cover || !reopened.Steps[0].Cover {
			t.Fatal("uncovered input in draft", ingredient, err)
		}
		saved, err := e.Edit(ctx, p.ID, Input{Steps: []Step{ingredient}})
		if err != nil || !saved.InputCover {
			t.Fatal(saved, err)
		}
		next, err := e.Edit(ctx, p.ID, Input{})
		if err != nil || next.InputCover || !next.Versions[1].Cover {
			t.Fatal("cover must stay attached to the old version", err, next)
		}
	}
}
