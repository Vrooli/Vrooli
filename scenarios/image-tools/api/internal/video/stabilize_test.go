package video

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"image-tools/internal/ops"
)

func TestRenderStabilizationWithFrameOperations(t *testing.T) {
	tools, err := Discover()
	if err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dir := t.TempDir()
	input, output := filepath.Join(dir, "input.mp4"), filepath.Join(dir, "output.mp4")
	cmd := exec.CommandContext(ctx, tools.ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=192x128:r=24",
		"-t", "2", "-c:v", "libx264", "-threads:v", "2", input)
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v: %s", err, log)
	}
	source, err := tools.Probe(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	result, err := tools.Render(ctx, input, output, Edit{
		StartMS: 250, EndMS: 1250, Stabilize: true, FPS: 24,
		FrameOperations: []FrameOperation{{Operation: "flip", Params: ops.Settings{Axis: "horizontal"}}},
	}, source)
	if err != nil {
		t.Fatal(err)
	}
	if result.Frames != 24 || (result.Stabilization != "vidstab" && result.Stabilization != "deshake") {
		t.Fatalf("unexpected output: %+v", result)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
		t.Fatalf("stabilization left scratch files: %v, %v", entries, err)
	}
}
