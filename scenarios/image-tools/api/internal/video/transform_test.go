package video

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestTransformFramesKeepsAudioThroughLastFrame(t *testing.T) {
	tools, err := Discover()
	if err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dir := t.TempDir()
	input, output := filepath.Join(dir, "input.mp4"), filepath.Join(dir, "output.mp4")
	cmd := exec.CommandContext(ctx, tools.ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=160x90:r=24",
		"-f", "lavfi", "-i", "sine=frequency=500:sample_rate=48000", "-t", "2.041666667", "-c:v", "libx264", "-threads:v", "2", "-c:a", "aac", input)
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create fixture: %v: %s", err, log)
	}
	worker := func(ctx context.Context) *exec.Cmd {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestFrameWorker$")
		cmd.Env = append(os.Environ(), "VROOLI_TEST_FRAME_WORKER=echo")
		return cmd
	}
	result, err := tools.TransformFrames(ctx, input, output, 24, worker)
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
}

func TestTransformFramesPreservesAudioAndRejectsPartialWorker(t *testing.T) {
	tools, err := Discover()
	if err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dir := t.TempDir()
	input := filepath.Join(dir, "input.mp4")
	cmd := exec.CommandContext(ctx, tools.ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=160x90:r=24",
		"-f", "lavfi", "-i", "sine=frequency=500", "-t", "2", "-c:v", "libx264", "-threads:v", "2", "-c:a", "aac", input)
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v: %s", err, log)
	}
	for _, mode := range []string{"echo", "lookahead", "partial", "extra", "stall", "batch", "batch-limit", "stream-limit", "diagnostic"} {
		t.Run(mode, func(t *testing.T) {
			output := filepath.Join(dir, mode+".mp4")
			jobCtx := ctx
			if mode == "stall" {
				var stop context.CancelFunc
				jobCtx, stop = context.WithTimeout(ctx, time.Second)
				defer stop()
			}
			worker := func(ctx context.Context) *exec.Cmd {
				cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestFrameWorker$")
				workerMode := mode
				if mode == "stream-limit" {
					workerMode = "echo"
				}
				cmd.Env = append(os.Environ(), "VROOLI_TEST_FRAME_WORKER="+workerMode)
				return cmd
			}
			var result Info
			var err error
			switch mode {
			case "lookahead":
				result, err = tools.TransformFramesWithLookahead(jobCtx, input, output, 12, worker)
			case "batch":
				result, err = tools.TransformClipBatch(jobCtx, input, output, 12, 25, worker)
			case "batch-limit":
				result, err = tools.TransformClipBatch(jobCtx, input, output, 12, 23, worker)
			case "stream-limit":
				result, err = tools.TransformFramesBounded(jobCtx, input, output, 12, 23, worker)
			default:
				result, err = tools.TransformFrames(jobCtx, input, output, 12, worker)
			}
			if mode == "echo" || mode == "lookahead" || mode == "batch" {
				if err != nil || result.Width != 160 || result.Height != 90 || result.Frames != 24 ||
					!result.HasAudio || result.DurationMS < 1950 || result.DurationMS > 2050 {
					t.Fatalf("unexpected output: %+v, %v", result, err)
				}
				return
			}
			if err == nil {
				t.Fatal("worker protocol violation was accepted")
			}
			if mode == "diagnostic" && !strings.Contains(err.Error(), "terminal worker diagnostic") {
				t.Fatalf("terminal worker diagnostic was lost: %v", err)
			}
			if mode == "stall" && jobCtx.Err() != context.DeadlineExceeded {
				t.Fatalf("expected the stall to end at the deadline: %v", err)
			}
			if _, err := os.Stat(output); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("failed job left an output: %v", err)
			}
		})
	}
}

func TestFrameWorker(t *testing.T) {
	mode := os.Getenv("VROOLI_TEST_FRAME_WORKER")
	if mode == "" {
		return
	}
	if mode == "stall" {
		time.Sleep(time.Minute)
	}
	if mode == "diagnostic" {
		_, _ = os.Stderr.WriteString(strings.Repeat("warning ", 1024) + "terminal worker diagnostic\n")
		os.Exit(2)
	}
	var last []byte
	var batched [][]byte
	for i := 0; ; i++ {
		frame, err := readPacket(os.Stdin)
		if errors.Is(err, io.EOF) {
			for _, buffered := range batched {
				if writePacket(os.Stdout, buffered) != nil {
					os.Exit(3)
				}
			}
			if (mode == "extra" || mode == "lookahead") && writePacket(os.Stdout, last) != nil {
				os.Exit(3)
			}
			os.Exit(0)
		}
		if err != nil || (mode == "partial" && i == 10) {
			os.Exit(2)
		}
		if mode == "batch" || mode == "batch-limit" {
			batched = append(batched, frame)
			continue
		}
		if mode == "lookahead" {
			if last != nil && writePacket(os.Stdout, last) != nil {
				os.Exit(3)
			}
			last = frame
			continue
		}
		if err := writePacket(os.Stdout, frame); err != nil {
			os.Exit(3)
		}
		last = frame
	}
}
