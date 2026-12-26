package steps

import (
	"encoding/json"
	"fmt"
	"image"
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

func fitPreview(data []byte, edge int) ([]byte, error) {
	img, _, err := ops.Decode(data)
	if err != nil {
		return nil, err
	}
	if max(img.Bounds().Dx(), img.Bounds().Dy()) <= edge {
		return data, nil
	}
	return encodePNG(imaging.Fit(img, edge, edge, imaging.Linear))
}
