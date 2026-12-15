package video

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"github.com/disintegration/imaging"
	"image-tools/internal/ops"
	corestorage "github.com/vrooli/api-core/storage"
)

const maxFrameOperations = 4

// FrameOperation uses the same parameters as the equivalent still image edit.
type FrameOperation struct {
	Operation       string     `json:"operation"`
	Params          ops.Params `json:"params"`
	StartMS         int64      `json:"start_ms,omitempty"`
	EndMS           int64      `json:"end_ms,omitempty"`
	UseOverlayImage bool       `json:"use_overlay_image,omitempty"`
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
	if width < 1 || height < 1 || width > maxDimension || height > maxDimension || width*height > maxPixels {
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
	if op.StartMS != 0 || op.EndMS != 0 {
		if op.Operation != "overlay" {
			return errors.New("only overlays accept start_ms and end_ms")
		}
		const maxTimelineMS = maxDurationMS + maxExtendMS
		if op.StartMS < 0 || op.StartMS >= maxTimelineMS || op.EndMS < 0 || op.EndMS > maxTimelineMS ||
			(op.EndMS != 0 && (op.EndMS <= op.StartMS || frameAtOrAfter(op.StartMS, fps) == frameAtOrAfter(op.EndMS, fps))) {
			return errors.New("overlay interval must contain at least one output frame")
		}
	}
	p := op.Params
	if op.UseOverlayImage && op.Operation != "overlay" {
		return errors.New("use_overlay_image applies only to an overlay")
	}
	if op.Operation == "overlay" && op.UseOverlayImage == (p.Text != "") {
		return errors.New("overlay requires either text or use_overlay_image")
	}
	if op.UseOverlayImage && !(p.Opacity >= 0 && p.Opacity <= 1) {
		return errors.New("image opacity must be between 0 and 1")
	}
	switch op.Operation {
	case "canvas", "crop", "resize", "thumbnail":
		if !validFrameGeometry(p.Width, p.Height) {
			return errors.New("supply bounded width and height")
		}
		if p.X < 0 || p.Y < 0 || p.X > maxDimension || p.Y > maxDimension {
			return errors.New("invalid crop origin")
		}
	}
	if p.Normalize {
		return errors.New("per-frame normalization can flicker; use fixed tonal settings")
	}
	if len(p.OverlayImage) != 0 {
		return errors.New("send the overlay image as its own multipart field")
	}
	if len(p.Text) > 256 || p.FontSize > 192 {
		return errors.New("overlay supports text up to 256 bytes and 192 px")
	}
	if (op.Operation == "filter" || op.Operation == "canny") && p.Amount > 10 {
		return errors.New("blur sigma must be at most 10")
	}
	if p.Spacing > maxDimension || p.SpacingRel > 1 || p.BlockSize > maxDimension || p.BlockSizeRel > 1 ||
		p.Distance < -maxDimension || p.Distance > maxDimension || p.DistanceRel > 1 ||
		p.Amplitude < -maxDimension || p.Amplitude > maxDimension || p.AmplitudeRel > 1 {
		return errors.New("spatial settings must fit within the video canvas")
	}
	return nil
}

func validFrameGeometry(width, height int) bool {
	return width >= 2 && height >= 2 && width <= maxDimension && height <= maxDimension && width*height <= maxPixels
}

func (op FrameOperation) apply(img image.Image) (image.Image, error) {
	transform, _ := ops.FrameTransform(op.Operation)
	p := op.Params
	b := img.Bounds()
	// imaging.Fill scales small source images before cropping. Bound this
	// intermediate too, especially when an earlier crop is very narrow.
	if (op.Operation == "thumbnail" || op.Operation == "resize" && p.Fit == "fill") && min(b.Dx(), b.Dy()) < 100 {
		multiplier := max(float64(p.Width)/float64(b.Dx()), float64(p.Height)/float64(b.Dy()))
		if float64(b.Dx()*b.Dy())*multiplier*multiplier > float64(maxPixels) {
			return nil, errors.New("fill would exceed the intermediate pixel limit")
		}
	}
	ops.ResolveSpatialParams(&p, b.Dx(), b.Dy())
	return transform(img, &p)
}

func (t Tools) renderFrameOperations(ctx context.Context, decodeArgs []string, input, output string, edit Edit, audio bool, audioFilter string) (info Info, err error) {
	if _, err := os.Lstat(output); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return Info{}, err
		}
		return Info{}, errors.New("frame operations require an unused output path")
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	videoOutput := output
	var scratchDir string
	if audio {
		dir, mkdirErr := corestorage.CreateTempDir(filepath.Dir(output), ".video-audio-")
		if mkdirErr != nil {
			return Info{}, mkdirErr
		}
		scratchDir = dir
		videoOutput = filepath.Join(dir, "video.mp4")
	}
	var encoder *exec.Cmd
	var encodeInput io.WriteCloser
	var pixels *image.RGBA
	var frameSize image.Point
	var encoderLog bytes.Buffer
	frameIndex := 0
	defer func() {
		if encoder != nil && encoder.Process != nil {
			stopProcess(cancel, encoder)
		}
		if scratchDir != "" {
			if cleanupErr := corestorage.RemoveTree(scratchDir); cleanupErr != nil {
				err = errors.Join(err, cleanupErr)
			}
		}
		if err != nil {
			if cleanupErr := corestorage.RemoveFile(output); cleanupErr != nil && !errors.Is(cleanupErr, os.ErrNotExist) {
				err = errors.Join(err, cleanupErr)
			}
		}
	}()

	overlays := make([]interface{ Draw(*image.NRGBA) }, len(edit.FrameOperations))
	for i, op := range edit.FrameOperations {
		if op.Operation != "overlay" {
			continue
		}
		if op.UseOverlayImage {
			overlays[i] = ops.PrepareImageOverlay(edit.OverlayImage, &op.Params)
			continue
		}
		overlay, err := ops.PrepareTextOverlay(&op.Params)
		if err != nil {
			return Info{}, err
		}
		defer overlay.Close()
		overlays[i] = overlay
	}

	decodeArgs = append(decodeArgs, "-fps_mode", "passthrough")
	count, err := t.decodePixelFrames(ctx, decodeArgs, func(img image.Image) error {
		var err error
		for i, op := range edit.FrameOperations {
			if err := ctx.Err(); err != nil {
				return err
			}
			if frameIndex < frameAtOrAfter(op.StartMS, edit.FPS) ||
				op.EndMS != 0 && frameIndex >= frameAtOrAfter(op.EndMS, edit.FPS) {
				continue
			}
			if overlay := overlays[i]; overlay != nil {
				// Decoder and transform results are owned by this render.
				pixels, ok := img.(*image.NRGBA)
				if !ok || pixels.Rect.Min != (image.Point{}) {
					pixels = imaging.Clone(img)
				}
				overlay.Draw(pixels)
				img = pixels
				continue
			}
			img, err = op.apply(img)
			if err != nil {
				return fmt.Errorf("%s: %w", op.Operation, err)
			}
			b := img.Bounds()
			if !validFrameGeometry(b.Dx(), b.Dy()) {
				return fmt.Errorf("%s exceeds frame size limits", op.Operation)
			}
		}
		frameIndex++
		size := img.Bounds().Size()
		if encoder == nil {
			frameSize = size
			width, height := (size.X+1)&^1, (size.Y+1)&^1
			if !validFrameGeometry(width, height) {
				return errors.New("H.264 padding would exceed frame size limits")
			}
			pixels = image.NewRGBA(image.Rect(0, 0, width, height))
			args := append(editArgs(), "-f", "rawvideo", "-pixel_format", "rgba", "-video_size",
				fmt.Sprintf("%dx%d", width, height), "-framerate", strconv.Itoa(edit.FPS), "-threads", "1", "-i", "pipe:0")
			args = appendVideoEncodingCRF(append(args, "-map", "0:v:0"), edit.CRF)
			encoder = exec.CommandContext(ctx, t.ffmpeg, appendMP4Output(args, videoOutput)...)
			encoder.Stderr = &limitedBuffer{buffer: &encoderLog, remaining: 4096}
			encodeInput, err = encoder.StdinPipe()
			if err != nil {
				return err
			}
			if err := encoder.Start(); err != nil {
				_ = encodeInput.Close()
				return err
			}
		}
		if size != frameSize {
			return errors.New("frame operations changed output geometry within the clip")
		}
		// RGBA stores premultiplied color, which flattens transparency onto black
		// when FFmpeg drops alpha for H.264. The extra edge pixels stay black.
		draw.Draw(pixels, image.Rectangle{Max: size}, img, img.Bounds().Min, draw.Src)
		_, err = encodeInput.Write(pixels.Pix)
		return err
	})
	if err != nil {
		if encoder != nil && encoder.Process != nil {
			stopProcess(cancel, encoder)
		}
		return Info{}, fmt.Errorf("render frame operations: %w: %s", err, encoderLog.String())
	}
	for _, op := range edit.FrameOperations {
		if frameAtOrAfter(op.StartMS, edit.FPS) >= count {
			return Info{}, fmt.Errorf("overlay at %d ms starts after the final frame", op.StartMS)
		}
	}
	if err := encodeInput.Close(); err != nil {
		return Info{}, err
	}
	if err := encoder.Wait(); err != nil {
		return Info{}, fmt.Errorf("encode frame operations: %w: %s", err, encoderLog.String())
	}
	if audio {
		if err := t.muxFrameAudio(ctx, videoOutput, input, output, count, edit.FPS, edit.StartMS, audioFilter); err != nil {
			return Info{}, err
		}
	}
	return t.verifyFrameRender(ctx, output, count, edit.FPS, pixels.Rect.Dx(), pixels.Rect.Dy(), audio)
}
