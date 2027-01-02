package video

import (
	"image-tools/internal/opid"

	"bytes"
	"context"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"strconv"
)

const StillsOperation = opid.VideoStills

// Stills extracts display frames at the requested timestamps and lays them out
// in row-major order. One timestamp produces a single still.
type Stills struct {
	TimestampsMS []int64 `json:"timestamps_ms"`
	TileWidth    int     `json:"tile_width,omitempty"`
	TileHeight   int     `json:"tile_height,omitempty"`
	Columns      int     `json:"columns,omitempty"`
}

func (s Stills) layout() (width, height, columns int) {
	width, height, columns = s.TileWidth, s.TileHeight, s.Columns
	if width == 0 && height == 0 {
		width, height = 480, 270
	}
	if columns == 0 {
		columns = min(3, len(s.TimestampsMS))
	}
	return
}

func (s Stills) Validate() error {
	if err := validateSampleTimestamps(s.TimestampsMS); err != nil {
		return err
	}
	w, h, columns := s.layout()
	if w < 16 || h < 16 || w > maxDimension || h > maxDimension || columns < 1 || columns > min(4, len(s.TimestampsMS)) {
		return errors.New("supply bounded tile dimensions and at most four columns")
	}
	rows := (len(s.TimestampsMS) + columns - 1) / columns
	if !validFrameGeometry(w*columns, h*rows) {
		return errors.New("combined stills exceed the output canvas limit")
	}
	return nil
}

func (t Tools) ExtractStills(ctx context.Context, input string, s Stills, source Info) ([]byte, image.Point, error) {
	if err := s.Validate(); err != nil {
		return nil, image.Point{}, err
	}
	w, h, columns := s.layout()
	size := image.Pt(w*columns, h*((len(s.TimestampsMS)+columns-1)/columns))
	canvas := image.NewRGBA(image.Rectangle{Max: size})
	draw.Draw(canvas, canvas.Bounds(), image.Black, image.Point{}, draw.Src)

	width, height := strconv.Itoa(w), strconv.Itoa(h)
	filter := "format=rgb24,scale=" + width + ":" + height + ":force_original_aspect_ratio=decrease,pad=" + width + ":" + height + ":(ow-iw)/2:(oh-ih)/2"
	err := t.visitSamples(ctx, input, source, s.TimestampsMS, filter, func(i int, img image.Image) error {
		origin := image.Pt(i%columns*w, i/columns*h)
		draw.Draw(canvas, img.Bounds().Add(origin), img, img.Bounds().Min, draw.Src)
		return nil
	})
	if err != nil {
		return nil, image.Point{}, err
	}
	var out bytes.Buffer
	if err := png.Encode(&out, canvas); err != nil {
		return nil, image.Point{}, err
	}
	return out.Bytes(), size, nil
}
