package steps

import (
	"testing"

	"image-tools/internal/opid"
)

func TestBookArtOpensAsEditableGenerationUpscaleAndPrint(t *testing.T) {
	e, _, stop := fixture(t, t.TempDir())
	defer stop()
	ctx := t.Context()
	step := Step{ID: "scene", Tool: "book_art_line_art", Params: map[string]any{"prompt": "the fair", "width_in": 4.5}}
	p, err := e.Edit(ctx, "", Input{Kind: "draft", Steps: []Step{step}})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Steps) != 3 || p.Steps[1].Tool != opid.Upscale || p.Steps[2].Tool != opid.PrintPrep {
		t.Fatal(p.Steps)
	}
	first, print := p.Steps[0], p.Steps[2]
	if !first.GenerationOnly || first.ID != step.ID || first.Params["prompt"] != "the fair" || first.Params["width_in"] != nil || print.Params["width_in"] != 4.5 || print.Params["height_in"] != float64(9) {
		t.Fatal(p.Steps)
	}
	first.Params["prompt"] = "the flower stall"
	print.Params["height_in"] = 5
	next, err := e.Edit(ctx, p.ID, Input{Steps: []Step{first.Step, print.Step}})
	if err != nil || len(next.Steps) != 2 || next.Steps[1].Params["height_in"] != float64(5) || next.Steps[0].Params["prompt"] != "the flower stall" {
		t.Fatal(next.Steps, err)
	}
	step.Params["width_in"] = -1
	if _, err := e.Edit(ctx, "", Input{Steps: []Step{step}}); err == nil {
		t.Fatal("invalid print size accepted")
	}
}
