package video

import (
	"bufio"
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"image-tools/internal/ops"
)

func TestFrameOperationsKeepAudioThroughLastFrame(t *testing.T) {
	tools, err := Discover()
	if err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dir := t.TempDir()
	input := filepath.Join(dir, "input.mp4")
	cmd := exec.CommandContext(ctx, tools.ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=160x90:r=24",
		"-f", "lavfi", "-i", "sine=frequency=500:sample_rate=48000", "-t", "2.041666667", "-c:v", "libx264", "-threads:v", "2", "-c:a", "aac", input)
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create fixture: %v: %s", err, log)
	}
	source, err := tools.Probe(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		edit Edit
	}{
		{"plain", Edit{FPS: 24}},
		{"image_operation", Edit{FPS: 24, FrameOperations: []FrameOperation{{Operation: "flip", Params: ops.Settings{Axis: "horizontal"}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output := filepath.Join(dir, tc.name+".mp4")
			result, err := tools.Render(ctx, input, output, tc.edit, source)
			if err != nil || result.Frames != 49 || !result.HasAudio {
				t.Fatalf("render = %+v, %v", result, err)
			}
			probe := exec.CommandContext(ctx, tools.ffprobe, "-v", "error", "-select_streams", "a:0", "-show_entries", "stream=duration", "-of", "default=noprint_wrappers=1:nokey=1", output)
			raw, err := probe.Output()
			if err != nil {
				t.Fatal(err)
			}
			duration, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64)
			if err != nil || duration < 2.037 || duration > 2.046 {
				t.Fatalf("audio duration = %q (%v), want approximately 49/24 seconds", raw, err)
			}
		})
	}
}

func TestRenderFrameOperationsInOrder(t *testing.T) {
	tools, err := Discover()
	if err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dir := t.TempDir()
	input, output := filepath.Join(dir, "source.mp4"), filepath.Join(dir, "graded.mp4")
	cmd := exec.CommandContext(ctx, tools.ffmpeg, "-v", "error", "-f", "lavfi", "-i", "color=c=red:s=160x90:r=24",
		"-f", "lavfi", "-i", "sine=frequency=500", "-t", "3", "-c:v", "libx264", "-threads:v", "2", "-c:a", "aac", input)
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v: %s", err, log)
	}
	source, err := tools.Probe(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	edit := Edit{
		StartMS: 500, EndMS: 2000, ExtendMS: 500, FPS: 24,
		FrameOperations: []FrameOperation{
			{Operation: "crop", Params: ops.Settings{Width: 110, Height: 62}},
			{Operation: "rotate", Params: ops.Settings{Angle: 90}},
			{Operation: "filter", Params: ops.Settings{Filter: "invert"}},
			{Operation: "overlay", Params: ops.Settings{Text: "Clip", FontSize: 12}},
		},
	}
	got, err := tools.Render(ctx, input, output, edit, source)
	if err != nil {
		t.Fatal(err)
	}
	if got.Width != 62 || got.Height != 110 || got.Frames != 48 || !got.HasAudio || got.DurationMS != 2000 {
		t.Fatalf("unexpected edited clip: %+v", got)
	}
	cmd = exec.CommandContext(ctx, tools.ffmpeg, "-v", "error", "-i", output, "-frames:v", "1",
		"-c:v", "png", "-threads:v", "1", "-f", "image2pipe", "pipe:1")
	raw, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := img.At(2, 2).RGBA()
	if r > 4096 || g < 61440 || b < 61440 {
		t.Fatalf("red did not invert to cyan: %d %d %d", r, g, b)
	}
	for _, edit := range []Edit{
		{FrameOperations: edit.FrameOperations},
		{FPS: 24, FrameOperations: []FrameOperation{{Operation: "deskew"}}},
		{FPS: 24, FrameOperations: []FrameOperation{{Operation: "filter", Params: ops.Settings{Amount: 250}}}},
	} {
		if err := edit.Validate(); err == nil {
			t.Fatalf("accepted invalid frame operations: %+v", edit)
		}
	}
}

func TestRenderTimedTextOnOutputTimeline(t *testing.T) {
	tools, err := Discover()
	if err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dir := t.TempDir()
	input, output := filepath.Join(dir, "source.mp4"), filepath.Join(dir, "titles.mp4")
	cmd := exec.CommandContext(ctx, tools.ffmpeg, "-v", "error", "-f", "lavfi", "-i", "color=black:s=160x96:r=16",
		"-f", "lavfi", "-i", "sine=frequency=440", "-t", "2", "-c:v", "libx264", "-threads:v", "2", "-c:a", "aac", input)
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v: %s", err, log)
	}
	source, err := tools.Probe(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	mark := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			mark.SetNRGBA(x, y, color.NRGBA{R: 255, A: 128})
		}
	}
	edit := Edit{StartMS: 500, EndMS: 1500, FPS: 8, Speed: 0.5, Reverse: true, ExtendMS: 500, OverlayImage: mark,
		FrameOperations: []FrameOperation{
			{Operation: "overlay", StartMS: 125, EndMS: 375, Params: ops.Settings{Text: "First", Position: "top-left", FontSize: 22}},
			{Operation: "overlay", StartMS: 2001, Params: ops.Settings{Text: "Hold", Position: "bottom-left", FontSize: 22}},
			{Operation: "overlay", StartMS: 1125, EndMS: 1376, UseOverlayImage: true, Params: ops.Settings{Opacity: 0.5}},
		},
	}
	got, err := tools.Render(ctx, input, output, edit, source)
	if err != nil || got.Frames != 20 || got.DurationMS != 2500 || !got.HasAudio {
		t.Fatalf("render: %+v, %v", got, err)
	}
	var topFrames, bottomFrames, watermarkFrames []int
	frame := 0
	_, err = tools.decodePixelFrames(ctx, append(editArgs(), editInput(output, 0)...), func(img image.Image) error {
		for _, region := range []struct {
			box   image.Rectangle
			found *[]int
		}{
			{image.Rect(0, 0, 100, 42), &topFrames},
			{image.Rect(0, 54, 100, 96), &bottomFrames},
		} {
			bright := 0
			for y := region.box.Min.Y; y < region.box.Max.Y; y++ {
				for x := region.box.Min.X; x < region.box.Max.X; x++ {
					r, _, _, _ := img.At(x, y).RGBA()
					if r > 45000 {
						bright++
					}
				}
			}
			if bright > 50 {
				*region.found = append(*region.found, frame)
			}
		}
		r, g, b, _ := img.At(140, 76).RGBA()
		if r > 0 {
			if r < 45*257 || r > 85*257 || g > 10*257 || b > 10*257 {
				t.Errorf("wrong composited watermark color on frame %d: %d %d %d", frame, r, g, b)
			}
			watermarkFrames = append(watermarkFrames, frame)
		}
		frame++
		return nil
	})
	if !slices.Equal(watermarkFrames, []int{9, 10, 11}) {
		t.Fatalf("watermark timing: got %v, wanted [9 10 11]", watermarkFrames)
	}
	if err != nil || !slices.Equal(topFrames, []int{1, 2}) || !slices.Equal(bottomFrames, []int{17, 18, 19}) {
		t.Fatalf("overlay timing: top %v, bottom %v, error %v", topFrames, bottomFrames, err)
	}

	for _, bad := range []FrameOperation{
		{Operation: "overlay", StartMS: -1},
		{Operation: "overlay", StartMS: 20, EndMS: 100},
		{Operation: "overlay", StartMS: 500, EndMS: 100},
		{Operation: "crop", StartMS: 125, Params: ops.Settings{Width: 100, Height: 80}},
		{Operation: "overlay", UseOverlayImage: true, Params: ops.Settings{Text: "Ambiguous"}},
		{Operation: "overlay", UseOverlayImage: true, Params: ops.Settings{Opacity: 1.25}},
		{Operation: "crop", UseOverlayImage: true, Params: ops.Settings{Width: 100, Height: 80}},
	} {
		if err := (Edit{FPS: 8, FrameOperations: []FrameOperation{bad}}).Validate(); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	unused := filepath.Join(dir, "unreachable.mp4")
	edit.FrameOperations[1].StartMS = 2490
	if _, err := tools.Render(ctx, input, unused, edit, source); err == nil || !strings.Contains(err.Error(), "final frame") {
		t.Fatalf("expected rejection for an interval after the last frame, got %v", err)
	}
	if _, err := os.Stat(unused); !os.IsNotExist(err) {
		t.Fatalf("failed edit left an output: %v", err)
	}
}

func TestRenderRetimingAndMotionInterpolation(t *testing.T) {
	tools, err := Discover()
	if err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dir := t.TempDir()
	input, output := filepath.Join(dir, "source.mp4"), filepath.Join(dir, "slow.mp4")
	cmd := exec.CommandContext(ctx, tools.ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=160x90:r=12",
		"-f", "lavfi", "-i", "sine=frequency=440", "-t", "2", "-c:v", "libx264", "-threads:v", "2", "-c:a", "aac", input)
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v: %s", err, log)
	}
	source, err := tools.Probe(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	edit := Edit{StartMS: 250, EndMS: 1250, FPS: 24, Speed: 0.5, Interpolate: true, CRF: 28}
	result, err := tools.Render(ctx, input, output, edit, source)
	if err != nil {
		t.Fatal(err)
	}
	if result.DurationMS != 2000 || result.Frames != 48 || !result.HasAudio {
		t.Fatalf("unexpected retimed clip: %+v", result)
	}
}

func TestReadPixelFrameRejectsInvalidGeometryAndPartialPixels(t *testing.T) {
	for _, frame := range []string{"P6\n9999 100\n255\n", "P6\n2 2\n255\ntruncated", "P6\n2 2\n65535\n", "P6"} {
		if _, _, err := readPixelFrame(bufio.NewReader(strings.NewReader(frame)), nil, nil); err == nil {
			t.Fatalf("accepted malformed raw frame %q", frame)
		}
	}
	reader := bufio.NewReader(strings.NewReader("P6\n2 2\n255\n" + strings.Repeat("\x12\x23\x34", 4)))
	_, pixels, err := readPixelFrame(reader, nil, nil)
	if err != nil || pixels.NRGBAAt(1, 1) != (color.NRGBA{R: 0x12, G: 0x23, B: 0x34, A: 255}) {
		t.Fatalf("read pixels: %v, %v", pixels, err)
	}
}
