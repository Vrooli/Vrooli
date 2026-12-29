package steps

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math"

	"github.com/disintegration/imaging"
	"image-tools/internal/capability"
	"image-tools/internal/opid"
	"image-tools/internal/ops"
)

// Preserve the crop aspect ratio even if fitting the image to a tiny tile
// rounded one dimension. An edge on the original boundary stays there.
func previewSettings(op string, p *ops.Settings, original, fit image.Point, edge int) error {
	ratio := float64(max(fit.X, fit.Y)) / float64(max(original.X, original.Y))
	switch op {
	case opid.Crop:
		if p.X < 0 || p.Y < 0 || p.Width < 1 || p.Height < 1 || p.Width > original.X-p.X || p.Height > original.Y-p.Y {
			return fmt.Errorf("choose a crop inside the picture")
		}
		base := min(float64(fit.X)/float64(original.X), float64(fit.Y)/float64(original.Y))
		crop := func(start, length, src, dst int) (int, int) {
			n := max(1, int(math.Round(float64(length)*base)))
			if start+length == src {
				return dst - n, n
			}
			return min(dst-n, int(math.Round(float64(start)*base))), n
		}
		p.X, p.Width = crop(p.X, p.Width, original.X, fit.X)
		p.Y, p.Height = crop(p.Y, p.Height, original.Y, fit.Y)
	case opid.Thumbnail:
		// Thumbnail dimensions are the desired output, independent of the
		// input scale. Bound the allocation before the fill crop.
		if longest := max(p.Width, p.Height); longest > edge && min(p.Width, p.Height) > 0 {
			p.Width = max(1, int(int64(p.Width)*int64(edge)/int64(longest)))
			p.Height = max(1, int(int64(p.Height)*int64(edge)/int64(longest)))
		}
	case opid.Canvas, opid.Resize, opid.Composite:
		ratio = min(ratio, float64(edge)/float64(max(1, p.Width, p.Height)))
		length := func(v int) int {
			if v <= 0 {
				return v
			}
			return max(1, int(math.Round(float64(v)*ratio)))
		}
		for _, pict := range p.Plates {
			if pict.Width > p.Width-pict.X || pict.Height > p.Height-pict.Y {
				return fmt.Errorf("each photo must fit the collage")
			}
		}
		p.Width, p.Height = length(p.Width), length(p.Height)
		for i := range p.Plates {
			r := &p.Plates[i]
			r.X, r.Y = min(p.Width-1, length(r.X)), min(p.Height-1, length(r.Y))
			r.Width, r.Height = min(p.Width-r.X, length(r.Width)), min(p.Height-r.Y, length(r.Height))
		}
	}
	if ratio == 1 {
		return nil
	}
	m, _ := capability.Get(op)
	values := map[string]any{}
	var adjusted map[string]any
	for _, s := range m.Settings {
		if !s.Scale {
			continue
		}
		if adjusted == nil {
			raw, err := json.Marshal(p)
			if err != nil {
				return err
			}
			if err = json.Unmarshal(raw, &values); err != nil {
				return err
			}
			adjusted = map[string]any{}
		}
		if v, ok := values[s.ID].(float64); ok {
			n := v * ratio
			if s.Min != nil {
				n = max(n, *s.Min)
			}
			if s.Wire == "Int32" || s.Wire == "Int64" {
				n = math.Round(n)
			}
			adjusted[s.ID] = n
		}
	}
	if len(adjusted) == 0 {
		return nil
	}
	raw, err := json.Marshal(adjusted)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, p)
}

// Verify the released PNG itself. Most results need only a header read.
func fitPreview(ctx context.Context, data []byte, edge int) ([]byte, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if max(cfg.Width, cfg.Height) <= edge {
		return data, nil
	}
	img, _, err := previewSource(ctx, data, edge)
	if err != nil {
		return nil, err
	}
	return encodePNG(img)
}

// Fit the original and its mask independently before applying the operation.
// Byte-oriented tools still receive a correctly encoded input. Pixel tools
// keep both the source and the edit decoded until after mask compositing.
func (in Instant) previewPixels(ctx context.Context) (ops.RunResult, error) {
	edge := in.previewEdge
	src, original, err := in.previews.source(ctx, in.Input, edge)
	if err != nil {
		return ops.RunResult{}, err
	}
	fit := src.Bounds().Size()
	if err := previewSettings(in.Operation, in.Params, original, fit, edge); err != nil {
		return ops.RunResult{}, err
	}
	var mask image.Image
	var maskSize image.Point
	if len(in.Mask) > 0 {
		mask, maskSize, err = previewSource(ctx, in.Mask, edge)
		if err != nil {
			return ops.RunResult{}, err
		}
	}
	transform, ok := ops.ImageTransform(in.Operation)
	if !ok {
		if original != fit {
			in.Input, err = encodePNG(src)
			if err != nil {
				return ops.RunResult{}, err
			}
		}
		if mask != nil && maskSize != mask.Bounds().Size() {
			in.Mask, err = encodePNG(mask)
			if err != nil {
				return ops.RunResult{}, err
			}
		}
		return in.render(ctx)
	}
	ops.ResolveSpatialParams(in.Params, fit.X, fit.Y)
	out, err := transform(src, in.Params)
	if err != nil {
		return ops.RunResult{}, err
	}
	if mask != nil {
		out, err = blendMask(ctx, src, out, mask)
		if err != nil {
			return ops.RunResult{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return ops.RunResult{}, err
	}
	buf := previewBuffer{ctx: ctx}
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, out); err != nil {
		return ops.RunResult{}, err
	}
	b := out.Bounds()
	return ops.RunResult{Bytes: buf.Bytes(), Format: ops.FormatPNG, Mime: "image/png", Width: b.Dx(), Height: b.Dy()}, nil
}

type previewBuffer struct {
	ctx context.Context
	bytes.Buffer
}

func (b *previewBuffer) Write(data []byte) (int, error) {
	if err := b.ctx.Err(); err != nil {
		return 0, err
	}
	return b.Buffer.Write(data)
}

func previewSource(ctx context.Context, data []byte, edge int) (image.Image, image.Point, error) {
	if err := ctx.Err(); err != nil {
		return nil, image.Point{}, err
	}
	img, _, err := ops.Decode(data)
	if err != nil {
		return nil, image.Point{}, err
	}
	if err := ctx.Err(); err != nil {
		return nil, image.Point{}, err
	}
	original := img.Bounds().Size()
	if max(original.X, original.Y) > edge {
		img = imaging.Fit(img, edge, edge, imaging.Linear)
	}
	return img, original, ctx.Err()
}
