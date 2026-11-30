package video

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestContinueClipAppendsFramesAndRetainsAudio(t *testing.T) {
	tools, err := Discover()
	if err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dir := t.TempDir()
	input, output := filepath.Join(dir, "input.mp4"), filepath.Join(dir, "output.mp4")
	cmd := exec.CommandContext(ctx, tools.ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=192x128:r=8",
		"-f", "lavfi", "-i", "sine=frequency=500", "-t", "2", "-c:v", "libx264", "-threads:v", "2", "-c:a", "aac", input)
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v: %s", err, log)
	}
	request := Continuation{Prompt: "Motion continues.", FPS: 8}
	result, err := tools.ContinueClip(ctx, input, output, request, func(ctx context.Context) *exec.Cmd {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestContinuationWorker$")
		cmd.Env = append(os.Environ(), "VROOLI_TEST_CONTINUATION_WORKER=1")
		return cmd
	})
	if err != nil || result.Frames != 32 || result.DurationMS != 4000 || !result.HasAudio || result.Width != 192 || result.Height != 128 {
		t.Fatalf("unexpected result: %+v, %v", result, err)
	}
}

func TestContinuationWorker(t *testing.T) {
	if os.Getenv("VROOLI_TEST_CONTINUATION_WORKER") == "" {
		return
	}
	var tail []byte
	for range continuationTail {
		var err error
		tail, err = readPacket(os.Stdin)
		if err != nil {
			os.Exit(2)
		}
	}
	if _, err := readPacket(os.Stdin); !errors.Is(err, io.EOF) {
		os.Exit(3)
	}
	for range continuationFrames {
		if err := writePacket(os.Stdout, tail); err != nil {
			os.Exit(4)
		}
	}
	os.Exit(0)
}
