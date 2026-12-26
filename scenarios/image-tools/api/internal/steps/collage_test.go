package steps

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"testing"

	"image-tools/internal/opid"
	"image-tools/internal/safety"
)

type plateReview struct{}

func (plateReview) Review(_ context.Context, inputs [][]byte) (safety.MinorVerdict, error) {
	for _, raw := range inputs {
		if _, _, err := image.Decode(bytes.NewReader(raw)); err != nil {
			return safety.MinorVerdict{}, err
		}
	}
	return safety.MinorVerdict{Action: safety.ActionAllow}, nil
}

func TestCollagePreservesPlateRefsAndPixels(t *testing.T) {
	e, m, stop := fixture(t, t.TempDir())
	defer stop()
	gate := safety.NewGate(safety.TierLocal)
	gate.SetMinorReviewer(plateReview{})
	ctx := safety.WithDecisions(t.Context(), &safety.Decisions{Gate: gate})
	a, b := upload(t, e, false), upload(t, e, true)
	step := Step{ID: "grid", Tool: opid.Composite, Params: map[string]any{"width": 22, "height": 10, "background": "#ff0000"},
		Plates: []Plate{{Ref: a, Width: 10, Height: 10}, {Ref: b, X: 12, Width: 10, Height: 10}}}
	p, err := e.Edit(ctx, "", Input{Kind: "draft", Steps: []Step{step}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.Render(ctx, p.ID, p.Revision, false); err != nil {
		t.Fatal(err)
	}
	done := wait(t, e, p.ID, "completed")
	out, err := e.readImage(ctx, done.ResultRef)
	if err != nil {
		t.Fatal(err)
	}
	img, _, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	at := func(x int) color.NRGBA { return color.NRGBAModel.Convert(img.At(x, 5)).(color.NRGBA) }
	if img.Bounds().Dx() != 22 || at(1).B != 83 || at(11) != (color.NRGBA{255, 0, 0, 255}) || at(13).G < 250 {
		t.Fatal(img.Bounds(), at(1), at(11), at(13))
	}
	j, err := m.Get(ctx, done.Steps[0].JobID)
	if err != nil {
		t.Fatal(err)
	}
	var receipt provenance
	if err = json.Unmarshal(j.Payload, &receipt); err != nil || len(receipt.PlateRefs) != 2 || receipt.PlateRefs[0] != a || receipt.PlateRefs[1] != b {
		t.Fatal(receipt, err)
	}
	step.Plates[1].X++
	if _, err = e.Preview(ctx, a, step, 128); err == nil {
		t.Fatal("accepted a plate outside the canvas")
	}
	step.Plates[1].Ref = "quarantine/hidden"
	if _, err = e.Edit(ctx, "", Input{Steps: []Step{step}}); err == nil {
		t.Fatal("accepted quarantined pixels")
	}
}
