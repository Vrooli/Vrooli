package looks

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image-tools/internal/steps"
	"image/color"
	"image/png"
	"math"

	"image-tools/internal/ops"

	looksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/looks"
)

// previewSize is the edge length of the square reference swatch a preview is
// rendered against. Small + fixed so previews are cheap and uniform.
const previewSize = 256

// RenderPreview uses the same settings parser and before/after checks as a
// Studio swatch. Model-backed steps are deferred without admitting a job.
func RenderPreview(ctx context.Context, look *looksv1.Look) ([]byte, []string, error) {
	cur, err := referencePNG()
	if err != nil {
		return nil, nil, err
	}
	input, err := declaration(look)
	if err != nil {
		return nil, nil, err
	}
	var deferred []string
	for _, step := range input.Steps {
		if !ops.Has(step.Tool) {
			deferred = append(deferred, step.Tool)
			continue
		}
		raw, err := json.Marshal(step.Params)
		if err != nil {
			return nil, nil, err
		}
		params, err := ops.ParseSettings(step.Tool, raw)
		if err != nil {
			return nil, nil, err
		}
		cur, err = (steps.Instant{Operation: step.Tool, Input: cur, Params: params}).Preview(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("preview %s: %w", step.Tool, err)
		}
	}
	return cur, deferred, nil
}

func referencePNG() ([]byte, error) {
	img := image.NewNRGBA(image.Rect(0, 0, previewSize, previewSize))
	cx, cy := float64(previewSize)/2, float64(previewSize)/2
	discR := float64(previewSize) * 0.28
	for y := 0; y < previewSize; y++ {
		for x := 0; x < previewSize; x++ {
			// Diagonal gradient: r rises with x, b rises with y, g is the cross.
			r := uint8(40 + (x*180)/previewSize)
			b := uint8(40 + (y*180)/previewSize)
			g := uint8(40 + ((x + y) * 120 / (2 * previewSize)))
			dx, dy := float64(x)-cx, float64(y)-cy
			if math.Sqrt(dx*dx+dy*dy) <= discR {
				r, g, b = 150, 150, 150 // neutral mid-grey disc
			}
			img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("looks: encode reference: %w", err)
	}
	return buf.Bytes(), nil
}
