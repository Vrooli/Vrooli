package video

import (
	"bytes"
	"context"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"image-tools/internal/ops"
)

func TestRenderTrimScaleRestoreAndExtend(t *testing.T) {
	tools, err := Discover()
	if err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dir := t.TempDir()
	input, output := filepath.Join(dir, "input.mp4"), filepath.Join(dir, "output.mp4")
	makeFixture := exec.CommandContext(ctx, tools.ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=160x90:r=24",
		"-f", "lavfi", "-i", "sine=frequency=500", "-t", "3", "-c:v", "libx264", "-threads:v", "2", "-c:a", "aac", input)
	if log, err := makeFixture.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v: %s", err, log)
	}
	source, err := tools.Probe(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	edit := Edit{StartMS: 500, EndMS: 2000, ExtendMS: 500, Width: 192, Height: 108, FPS: 24, Denoise: true, Deblur: true, Sharpen: true}
	for _, mute := range []bool{false, true} {
		edit.Mute = mute
		output = filepath.Join(dir, map[bool]string{true: "muted.mp4", false: "sound.mp4"}[mute])
		got, err := tools.Render(ctx, input, output, edit, source)
		if err != nil {
			t.Fatal(err)
		}
		if got.Width != 192 || got.Height != 108 || got.HasAudio == mute || got.DurationMS != 2000 {
			t.Fatalf("unexpected output: %+v (mute=%v)", got, mute)
		}
	}
}

func TestDeblurRecoversDetailThroughoutClip(t *testing.T) {
	tools, err := Discover()
	if err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dir := t.TempDir()
	reference := filepath.Join(dir, "reference.mp4")
	input := filepath.Join(dir, "defocus.mp4")
	baseline := filepath.Join(dir, "baseline.mp4")
	restored := filepath.Join(dir, "restored.mp4")
	ffmpeg := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, tools.ffmpeg, append([]string{"-v", "error"}, args...)...)
		if log, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("fixture: %v: %s", err, log)
		}
	}
	ffmpeg("-f", "lavfi", "-i", "testsrc2=s=320x180:r=24", "-t", "2", "-c:v", "libx264", "-threads:v", "2", "-crf", "0", reference)
	ffmpeg("-i", reference, "-vf", "gblur=sigma=1.2:planes=1", "-c:v", "libx264", "-threads:v", "2", "-crf", "20", input)
	info, err := tools.Probe(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tools.Render(ctx, input, baseline, Edit{}, info); err != nil {
		t.Fatal(err)
	}
	if _, err := tools.Render(ctx, input, restored, Edit{Deblur: true}, info); err != nil {
		t.Fatal(err)
	}
	framePSNR := func(clip string) []float64 {
		t.Helper()
		cmd := exec.CommandContext(ctx, tools.ffmpeg, "-v", "error", "-i", clip, "-i", reference,
			"-filter_complex", "psnr=stats_file=-", "-an", "-f", "null", "-")
		log, err := cmd.Output()
		if err != nil {
			t.Fatalf("PSNR: %v", err)
		}
		var frames []float64
		for _, line := range strings.Split(string(log), "\n") {
			for _, field := range strings.Fields(line) {
				if value, ok := strings.CutPrefix(field, "psnr_avg:"); ok {
					db, err := strconv.ParseFloat(value, 64)
					if err != nil {
						t.Fatal(err)
					}
					frames = append(frames, db)
				}
			}
		}
		return frames
	}
	before, after := framePSNR(baseline), framePSNR(restored)
	if len(before) != 48 || len(after) != len(before) {
		t.Fatalf("unequal timeline length: %d vs %d", len(before), len(after))
	}
	minGain := math.Inf(1)
	for i, db := range after {
		minGain = min(minGain, db-before[i])
	}
	t.Logf("minimum per-frame PSNR gain: %.2f dB", minGain)
	if minGain < 1 {
		t.Fatal("deblur did not recover detail consistently")
	}
}

func TestRenderKeepsDelayedAudioAlignedAfterTrim(t *testing.T) {
	tools, err := Discover()
	if err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dir := t.TempDir()
	source := filepath.Join(dir, "delayed.mp4")
	cmd := exec.CommandContext(ctx, tools.ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=160x90:r=24",
		"-itsoffset", "1", "-f", "lavfi", "-i", "sine=frequency=440", "-t", "3", "-c:v", "libx264", "-threads:v", "2", "-c:a", "aac", source)
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v: %s", err, log)
	}
	info, err := tools.Probe(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		edit Edit
	}{
		{"plain", Edit{StartMS: 500, EndMS: 2500}},
		{"frame-operation", Edit{StartMS: 500, EndMS: 2500, FPS: 24, FrameOperations: []FrameOperation{{Operation: "flip", Params: ops.Settings{Axis: "horizontal"}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output := filepath.Join(dir, tc.name+".mp4")
			if _, err := tools.Render(ctx, source, output, tc.edit, info); err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(ctx, tools.ffmpeg, "-v", "info", "-i", output, "-af", "silencedetect=n=-45dB:d=0.2", "-vn", "-f", "null", "-")
			log, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("detect silence: %v: %s", err, log)
			}
			if !strings.Contains(string(log), "silence_start: 0") {
				t.Fatalf("trim moved delayed audio to the beginning: %s", log)
			}
			_, after, found := strings.Cut(string(log), "silence_end: ")
			if !found {
				t.Fatalf("output lacks the delayed tone: %s", log)
			}
			end, _, _ := strings.Cut(after, " ")
			value, err := strconv.ParseFloat(end, 64)
			if err != nil || value < 0.47 || value > 0.53 {
				t.Fatalf("delayed audio should begin after 500 ms, silence_end=%q", end)
			}
		})
	}
	t.Run("model-worker", func(t *testing.T) {
		output := filepath.Join(dir, "model-worker.mp4")
		worker := func(ctx context.Context) *exec.Cmd {
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestFrameWorker$")
			cmd.Env = append(os.Environ(), "VROOLI_TEST_FRAME_WORKER=echo")
			return cmd
		}
		if _, err := tools.TransformFrames(ctx, source, output, 24, worker); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, tools.ffmpeg, "-v", "info", "-i", output, "-af", "silencedetect=n=-45dB:d=0.2", "-vn", "-f", "null", "-")
		log, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("detect silence: %v: %s", err, log)
		}
		if !strings.Contains(string(log), "silence_start: 0") {
			t.Fatalf("worker moved delayed audio to the beginning: %s", log)
		}
		_, after, found := strings.Cut(string(log), "silence_end: ")
		if !found {
			t.Fatalf("output lacks the delayed tone: %s", log)
		}
		end, _, _ := strings.Cut(after, " ")
		value, err := strconv.ParseFloat(end, 64)
		if err != nil || value < 0.97 || value > 1.03 {
			t.Fatalf("delayed audio should begin after 1 s, silence_end=%q", end)
		}
	})
	t.Run("join", func(t *testing.T) {
		output := filepath.Join(dir, "joined.mp4")
		if _, err := tools.JoinClips(ctx, source, source, output, Join{Width: 160, Height: 90, FPS: 24}, info, info); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, tools.ffmpeg, "-v", "info", "-i", output, "-af", "silencedetect=n=-45dB:d=0.2", "-vn", "-f", "null", "-")
		log, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("detect silence: %v: %s", err, log)
		}
		matches := regexp.MustCompile(`silence_end: ([0-9.]+)`).FindAllStringSubmatch(string(log), -1)
		if len(matches) != 2 {
			t.Fatalf("expected a delayed tone in each joined segment: %s", log)
		}
		for i, want := range []float64{1, 4} {
			value, err := strconv.ParseFloat(matches[i][1], 64)
			if err != nil || math.Abs(value-want) > 0.06 {
				t.Fatalf("joined segment %d tone starts at %q, want %.1f s", i, matches[i][1], want)
			}
		}
	})
}

func TestReverseVideoAndAudio(t *testing.T) {
	tools, err := Discover()
	if err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dir := t.TempDir()
	input, output := filepath.Join(dir, "forward.mp4"), filepath.Join(dir, "reverse.mp4")
	cmd := exec.CommandContext(ctx, tools.ffmpeg, "-v", "error", "-f", "lavfi", "-i", "color=red:s=160x90:r=8:d=1",
		"-f", "lavfi", "-i", "color=blue:s=160x90:r=8:d=1", "-f", "lavfi", "-i", "sine=frequency=440:d=1",
		"-filter_complex", "[0:v][1:v]concat=n=2:v=1:a=0[v]", "-map", "[v]", "-map", "2:a",
		"-c:v", "libx264", "-threads:v", "2", "-c:a", "aac", input)
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v: %s", err, log)
	}
	source, err := tools.Probe(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	for _, edit := range []Edit{{Reverse: true}, {Reverse: true, FPS: 60}, {Reverse: true, FPS: 8, Width: 1920, Height: 1080}} {
		if _, err := tools.Render(ctx, input, output, edit, source); err == nil {
			t.Fatalf("accepted unbounded reversal: %+v", edit)
		}
	}
	result, err := tools.Render(ctx, input, output, Edit{Reverse: true, FPS: 8}, source)
	if err != nil || result.Frames != 16 || !result.HasAudio {
		t.Fatalf("reverse clip: %+v, %v", result, err)
	}
	var blue []bool
	err = tools.VisitFrames(ctx, output, func(frame []byte) error {
		img, err := png.Decode(bytes.NewReader(frame))
		if err != nil {
			return err
		}
		r, _, b, _ := img.At(80, 45).RGBA()
		blue = append(blue, b > r)
		return nil
	})
	if err != nil || len(blue) != 16 {
		t.Fatalf("decode reverse clip: %v, %v", blue, err)
	}
	for i, got := range blue {
		if got != (i < 8) {
			t.Fatalf("wrong color at frame %d: %v", i, blue)
		}
	}
	cmd = exec.CommandContext(ctx, tools.ffmpeg, "-v", "info", "-i", output, "-af", "silencedetect=n=-45dB:d=0.2", "-vn", "-f", "null", "-")
	log, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(log), "silence_start: 0") {
		t.Fatalf("reversed audio should begin with silence: %v, %s", err, log)
	}
	_, after, found := strings.Cut(string(log), "silence_end: ")
	if !found {
		t.Fatalf("reversed audio lacks the original tone: %s", log)
	}
	end, _, _ := strings.Cut(after, " ")
	if value, err := strconv.ParseFloat(end, 64); err != nil || value < 0.93 || value > 1.07 {
		t.Fatalf("reversed tone begins at %q, expected 1s", end)
	}
}
