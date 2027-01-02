package video

import (
	"context"
	"errors"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"image-tools/internal/opid"
)

const SegmentOperation = opid.VideoSegment

type SegmentPoint struct {
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Negative bool    `json:"negative,omitempty"`
}

type SegmentRequest struct {
	Points             []SegmentPoint `json:"points"`
	FPS                int            `json:"fps"`
	Mode               string         `json:"mode,omitempty"`
	Background         string         `json:"background,omitempty"`
	UseBackgroundImage bool           `json:"use_background_image,omitempty"`
	Color              string         `json:"color,omitempty"`
	Tone               string         `json:"tone,omitempty"`
}

func (s SegmentRequest) Validate() error {
	if s.FPS < 1 || s.FPS > 24 || len(s.Points) < 1 || len(s.Points) > 8 {
		return errors.New("segmentation requires 1 to 8 points and a frame rate between 1 and 24")
	}
	hasPositive := false
	for _, point := range s.Points {
		if !(min(point.X, point.Y) >= 0 && max(point.X, point.Y) <= 1) {
			return errors.New("point coordinates must be normalized to 0..1")
		}
		hasPositive = hasPositive || !point.Negative
	}
	if !hasPositive {
		return errors.New("segmentation needs at least one foreground point")
	}
	return s.validateMode()
}

func (s SegmentRequest) validateMode() error {
	if s.Mode != "cutout" && (s.Background != "" || s.UseBackgroundImage) {
		return errors.New("background requires cutout mode")
	}
	if s.Mode != "recolor" && (s.Color != "" || s.Tone != "") {
		return errors.New("color and tone require recolor mode")
	}
	switch s.Mode {
	case "", "mask":
		return nil
	case "cutout":
		if s.Background != "" {
			if s.UseBackgroundImage {
				return errors.New("choose an image or a solid background color")
			}
			if !validRGBHex(s.Background) {
				return errors.New("background must be an RGB hex color")
			}
		}
	case "recolor":
		if !validRGBHex(s.Color) {
			return errors.New("recolor requires an RGB hex color")
		}
		if !slices.Contains([]string{"", "preserve_shadows", "match_midtone"}, s.Tone) {
			return errors.New("tone must be preserve_shadows or match_midtone")
		}
	default:
		return errors.New("segmentation mode must be mask, cutout or recolor")
	}
	return nil
}

func validRGBHex(color string) bool {
	hex := strings.TrimPrefix(color, "#")
	_, err := strconv.ParseUint(hex, 16, 24)
	return len(hex) == 6 && err == nil
}

func (s SegmentRequest) ValidateSource(source Info) error {
	if (source.DurationMS*int64(s.FPS)+999)/1000 > 96 ||
		max(source.Width, source.Height) > 1280 || source.Width*source.Height > 1280*720 {
		return errors.New("segmentation requires up to 96 frames at the selected rate and a canvas up to 720p by area")
	}
	return nil
}

func (t Tools) SegmentClip(ctx context.Context, input, output string, request SegmentRequest, source Info, worker func(context.Context) *exec.Cmd) (Info, error) {
	if err := request.Validate(); err != nil {
		return Info{}, err
	}
	if err := request.ValidateSource(source); err != nil {
		return Info{}, err
	}
	return t.transformFrames(ctx, input, output, request.FPS, clipBatch{maxFrames: 96, mute: request.Mode == "" || request.Mode == "mask"}, worker)
}
