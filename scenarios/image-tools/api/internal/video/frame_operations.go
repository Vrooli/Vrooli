package video

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"math"
	"os/exec"
	"strconv"

	"github.com/disintegration/imaging"

	"image-tools/internal/opid"
	"image-tools/internal/ops"
)

const maxFrameOperations = 4

// FrameOperation uses the same parameters as the equivalent still image edit.
type FrameOperation struct {
	Operation       string       `json:"operation"`
	Params          ops.Settings `json:"params"`
	StartMS         int64        `json:"start_ms,omitempty"`
	EndMS           int64        `json:"end_ms,omitempty"`
	UseOverlayImage bool         `json:"use_overlay_image,omitempty"`
}

// UsesOverlayImage reports whether any stage reads the shared attachment.
func (e Edit) UsesOverlayImage() bool {
	for _, op := range e.FrameOperations {
		if op.UseOverlayImage {
			return true
		}
	}
	return false
}

// ValidateStillAttachmentSize checks the raster header before decoding a clip attachment.
func ValidateStillAttachmentSize(width, height int) error {
	if min(width, height) < 1 || max(width, height) > maxDimension || width*height > maxPixels {
		return errors.New("image attachment exceeds the video raster limits")
	}
	return nil
}

// frameAtOrAfter returns the first output frame whose presentation time is
// at or after a millisecond boundary on the constant-rate output timeline.
func frameAtOrAfter(ms int64, fps int) int {
	return int((ms*int64(fps) + 999) / 1000)
}

func validateFrameOperations(fps int, operations []FrameOperation) error {
	if len(operations) == 0 {
		return nil
	}
	if fps == 0 {
		return errors.New("frame operations require an explicit output frame rate")
	}
	if len(operations) > maxFrameOperations {
		return fmt.Errorf("use at most %d frame operations", maxFrameOperations)
	}
	for _, op := range operations {
		if err := op.validate(fps); err != nil {
			return fmt.Errorf("frame operation %q: %w", op.Operation, err)
		}
	}
	return nil
}

func (op FrameOperation) validate(fps int) error {
	if _, ok := ops.FrameTransform(op.Operation); !ok {
		return errors.New("unknown or unsupported operation")
	}
	if err := op.validateSettings(); err != nil {
		return err
	}
	if op.Operation == opid.Overlay {
		return op.validateOverlay(fps)
	}
	if op.StartMS != 0 || op.EndMS != 0 {
		return errors.New("only overlays accept start_ms and end_ms")
	}
	if op.UseOverlayImage {
		return errors.New("use_overlay_image applies only to an overlay")
	}
	p := op.Params
	switch op.Operation {
	case opid.Canvas, opid.Crop, opid.Resize, opid.Thumbnail:
		if !validFrameGeometry(p.Width, p.Height) {
			return errors.New("supply bounded width and height")
		}
		if min(p.X, p.Y) < 0 || max(p.X, p.Y) > maxDimension {
			return errors.New("invalid crop origin")
		}
	case opid.Filter, opid.Canny:
		if p.Amount > 10 {
			return errors.New("blur sigma must be at most 10")
		}
	}
	return nil
}

func (op FrameOperation) validateOverlay(fps int) error {
	if !validInterval(op.StartMS, op.EndMS, maxDurationMS+maxExtendMS) ||
		op.EndMS != 0 && frameAtOrAfter(op.StartMS, fps) == frameAtOrAfter(op.EndMS, fps) {
		return errors.New("overlay interval must contain at least one output frame")
	}
	p := op.Params
	if op.UseOverlayImage == (p.Text != "") {
		return errors.New("overlay requires either text or use_overlay_image")
	}
	if op.UseOverlayImage && !(p.Opacity >= 0 && p.Opacity <= 1) {
		return errors.New("image opacity must be between 0 and 1")
	}
	return nil
}

func (op FrameOperation) validateSettings() error {
	p := op.Params
	if p.Normalize {
		return errors.New("per-frame normalization can flicker; use fixed tonal settings")
	}
	if len(p.OverlayImage) != 0 {
		return errors.New("send the overlay image as its own multipart field")
	}
	if len(p.Text) > 256 || p.FontSize > 192 {
		return errors.New("overlay supports text up to 256 bytes and 192 px")
	}
	if !(max(p.SpacingRel, p.BlockSizeRel, p.DistanceRel, p.AmplitudeRel) <= 1 &&
		max(p.Spacing, float64(p.BlockSize), math.Abs(float64(p.Distance)), math.Abs(p.Amplitude)) <= maxDimension) {
		return errors.New("spatial settings must fit within the video canvas")
	}
	return nil
}

func validFrameGeometry(width, height int) bool {
	return min(width, height) >= 2 && max(width, height) <= maxDimension && width*height <= maxPixels
}

func (op FrameOperation) apply(img image.Image) (image.Image, error) {
	transform, _ := ops.FrameTransform(op.Operation)
	p := op.Params
	b := img.Bounds()
	// imaging.Fill scales small source images before cropping. Bound this
	// intermediate too, especially when an earlier crop is very narrow.
	if (op.Operation == opid.Thumbnail || op.Operation == opid.Resize && p.Fit == "fill") && min(b.Dx(), b.Dy()) < 100 {
		multiplier := max(float64(p.Width)/float64(b.Dx()), float64(p.Height)/float64(b.Dy()))
		if float64(b.Dx()*b.Dy())*multiplier*multiplier > float64(maxPixels) {
			return nil, errors.New("fill would exceed the intermediate pixel limit")
		}
	}
	ops.ResolveSpatialParams(&p, b.Dx(), b.Dy())
	return transform(img, &p)
}

type frameEdit struct {
	FrameOperation
	start, end int
	overlay    interface{ Draw(*image.NRGBA) }
}

func (op frameEdit) render(img image.Image, index int) (image.Image, error) {
	if index < op.start || op.end != 0 && index >= op.end {
		return img, nil
	}
	if op.overlay != nil {
		// Decoder and transform results belong to this render.
		pixels, ok := img.(*image.NRGBA)
		if !ok || pixels.Rect.Min != (image.Point{}) {
			pixels = imaging.Clone(img)
		}
		op.overlay.Draw(pixels)
		return pixels, nil
	}
	out, err := op.apply(img)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op.Operation, err)
	}
	b := out.Bounds()
	if !validFrameGeometry(b.Dx(), b.Dy()) {
		return nil, fmt.Errorf("%s exceeds frame size limits", op.Operation)
	}
	return out, nil
}

func (t Tools) renderFrameOperations(ctx context.Context, args []string, input, output string, edit Edit, audioFilter string) (Info, error) {
	stages := make([]frameEdit, len(edit.FrameOperations))
	for i, op := range edit.FrameOperations {
		stages[i] = frameEdit{FrameOperation: op, start: frameAtOrAfter(op.StartMS, edit.FPS), end: frameAtOrAfter(op.EndMS, edit.FPS)}
		if op.Operation != opid.Overlay {
			continue
		}
		if op.UseOverlayImage {
			stages[i].overlay = ops.PrepareImageOverlay(edit.OverlayImage, &op.Params)
			continue
		}
		overlay, err := ops.PrepareTextOverlay(&op.Params)
		if err != nil {
			return Info{}, err
		}
		defer overlay.Close()
		stages[i].overlay = overlay
	}

	return t.renderFrames(ctx, input, output, edit.FPS, edit.StartMS, audioFilter, func(s *frameStream) (int, error) {
		var pixels *image.RGBA
		var size image.Point
		index := 0
		count, err := t.decodePixelFrames(s.ctx, append(args, "-fps_mode", "passthrough"), func(img image.Image) error {
			var err error
			for _, op := range stages {
				if err = s.ctx.Err(); err != nil {
					return err
				}
				img, err = op.render(img, index)
				if err != nil {
					return err
				}
			}
			if index == 0 {
				size = img.Bounds().Size()
				pixels, err = s.beginRGBA(t, size, edit)
				if err != nil {
					return err
				}
			}
			if img.Bounds().Size() != size {
				return errors.New("frame operations changed output geometry within the clip")
			}
			index++
			// Premultiplied RGBA flattens transparency to black. Padding stays black.
			draw.Draw(pixels, image.Rectangle{Max: size}, img, img.Bounds().Min, draw.Src)
			_, err = s.pipe.Write(pixels.Pix)
			return err
		})
		if err != nil {
			return 0, err
		}
		for _, op := range stages {
			if op.start >= count {
				return 0, fmt.Errorf("overlay at %d ms starts after the final frame", op.StartMS)
			}
		}
		return count, nil
	})
}

func (s *frameStream) beginRGBA(t Tools, size image.Point, edit Edit) (*image.RGBA, error) {
	width, height := (size.X+1)&^1, (size.Y+1)&^1
	if !validFrameGeometry(width, height) {
		return nil, errors.New("H.264 padding would exceed frame size limits")
	}
	s.size = image.Pt(width, height)
	args := append(editArgs(), "-f", "rawvideo", "-pixel_format", "rgba", "-video_size",
		fmt.Sprintf("%dx%d", width, height), "-framerate", strconv.Itoa(edit.FPS), "-threads", "1", "-i", "pipe:0")
	args = appendVideoEncodingCRF(append(args, "-map", "0:v:0"), edit.CRF)
	if err := s.start(exec.CommandContext(s.ctx, t.ffmpeg, appendMP4Output(args, s.path)...)); err != nil {
		return nil, err
	}
	return image.NewRGBA(image.Rectangle{Max: s.size}), nil
}
