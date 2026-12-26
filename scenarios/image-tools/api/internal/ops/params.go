package ops

import (
	"fmt"
	"image/color"
	"strings"

	"image-tools/internal/colorutil"
	"image-tools/internal/opparams"

	"github.com/disintegration/imaging"
)

// Settings is the generated pixel contract, shared by a single operation,
// a frame transform and a treatment.
type Settings = opparams.Settings

// resampleFilter returns the high-quality default resampling kernel.
func resampleFilter() imaging.ResampleFilter { return imaging.Lanczos }

// anchorFor maps a gravity/position name to an imaging.Anchor (default Center).
func anchorFor(name string) imaging.Anchor {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "top":
		return imaging.Top
	case "bottom":
		return imaging.Bottom
	case "left":
		return imaging.Left
	case "right":
		return imaging.Right
	case "top-left", "topleft":
		return imaging.TopLeft
	case "top-right", "topright":
		return imaging.TopRight
	case "bottom-left", "bottomleft":
		return imaging.BottomLeft
	case "bottom-right", "bottomright":
		return imaging.BottomRight
	default:
		return imaging.Center
	}
}

// parseHexColor parses "#rgb", "#rrggbb", or "#rrggbbaa" (leading # optional).
// Returns opaque black on empty input.
func parseHexColor(s string) (color.NRGBA, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return color.NRGBA{A: 255}, nil
	}
	c, err := colorutil.ParseHex(s)
	if err != nil {
		return color.NRGBA{}, fmt.Errorf("ops: invalid hex color %q", strings.TrimPrefix(s, "#"))
	}
	return c, nil
}
