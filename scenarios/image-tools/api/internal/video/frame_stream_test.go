package video

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"image-tools/internal/opid"
	"image-tools/internal/ops"
)

func TestFrameRenderDoesNotReplaceCompletedMedia(t *testing.T) {
	root := t.TempDir()
	existing := filepath.Join(root, "completed.mp4")
	if err := os.WriteFile(existing, []byte("previous render"), 0600); err != nil {
		t.Fatal(err)
	}
	tools := Tools{}
	_, err := tools.renderFrames(t.Context(), "", existing, 24, 0, "", func(*frameStream) (int, error) {
		t.Fatal("started encoder for an existing output")
		return 0, nil
	})
	if err == nil {
		t.Fatal("accepted an existing output")
	}
	data, err := os.ReadFile(existing)
	if err != nil || string(data) != "previous render" {
		t.Fatal("changed existing output")
	}
	for _, tc := range []struct {
		name string
		feed func(*frameStream) (int, error)
	}{
		{"missing encoder", func(s *frameStream) (int, error) {
			return 0, s.start(exec.CommandContext(s.ctx, filepath.Join(root, "unavailable")))
		}},
		{"empty stream", func(*frameStream) (int, error) { return 0, nil }},
		{"cancelled", func(s *frameStream) (int, error) {
			if err := os.WriteFile(s.path, []byte("partial"), 0600); err != nil {
				t.Fatal(err)
			}
			return 0, context.Canceled
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output := filepath.Join(root, "new.mp4")
			_, err := tools.renderFrames(t.Context(), "input", output, 24, 0, "apad", tc.feed)
			if err == nil || tc.name == "cancelled" && !errors.Is(err, context.Canceled) {
				t.Fatalf("render error: %v", err)
			}
			files, err := os.ReadDir(root)
			if err != nil || len(files) != 1 || files[0].Name() != "completed.mp4" {
				t.Fatalf("leaked attempt: %v %v", files, err)
			}
		})
	}
}

func TestFrameSettingsBeforeDecoding(t *testing.T) {
	for _, op := range []FrameOperation{
		{Operation: opid.Overlay, UseOverlayImage: true, Params: ops.Settings{Text: "duplicate"}},
		{Operation: opid.Overlay, UseOverlayImage: true, StartMS: 1, EndMS: 2},
		{Operation: opid.Overlay, UseOverlayImage: true, Params: ops.Settings{Opacity: 1.1}},
		{Operation: opid.Adjust, UseOverlayImage: true},
		{Operation: opid.Adjust, EndMS: 125},
		{Operation: opid.Adjust, Params: ops.Settings{Normalize: true}},
		{Operation: opid.Crop, Params: ops.Settings{X: -1, Width: 256, Height: 256}},
		{Operation: opid.Resize, Params: ops.Settings{Width: 1920, Height: 1920}},
		{Operation: opid.Filter, Params: ops.Settings{Amount: 11}},
		{Operation: opid.Filter, Params: ops.Settings{SpacingRel: 1.1}},
		{Operation: opid.Filter, Params: ops.Settings{Amplitude: -1921}},
	} {
		if err := (Edit{FPS: 24, FrameOperations: []FrameOperation{op}}).Validate(); err == nil {
			t.Errorf("accepted invalid %s frame settings", op.Operation)
		}
	}
	for _, tc := range []struct {
		start, end int64
		ok         bool
	}{{0, 0, true}, {50, 50, false}, {80, 81, true}, {0, 101, false}, {-1, 3, false}, {100, 0, false}} {
		if ok := validInterval(tc.start, tc.end, 100); ok != tc.ok {
			t.Errorf("bad interval %d..%d", tc.start, tc.end)
		}
	}
}
