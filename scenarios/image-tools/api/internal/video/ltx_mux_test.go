package video

import (
	"context"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestLTXMuxKeepsAudioThroughFinalFrame(t *testing.T) {
	tools, err := Discover()
	if err != nil {
		t.Skip(err)
	}
	encoders, err := exec.Command(tools.ffmpeg, "-hide_banner", "-encoders").Output()
	if err != nil || !strings.Contains(string(encoders), "libvpx-vp9") {
		t.Skip("fixture needs the libvpx-vp9 encoder")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, frames := range []int{9, 17, 25, 33, 41, 49} {
		t.Run(strconv.Itoa(frames), func(t *testing.T) {
			dir := t.TempDir()
			input, output := filepath.Join(dir, "native.mkv"), filepath.Join(dir, "result.mp4")
			want := float64(frames) / 24
			cmd := exec.CommandContext(ctx, tools.ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=160x160:r=24",
				"-f", "lavfi", "-i", "sine=frequency=500:sample_rate=48000", "-t", strconv.FormatFloat(want, 'f', 9, 64),
				"-c:v", "libvpx-vp9", "-deadline", "realtime", "-cpu-used", "8", "-threads:v", "2", "-c:a", "pcm_s16le", input)
			if log, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("create native-style fixture: %v: %s", err, log)
			}
			req := GenerationRequest{Width: 160, Height: 160, Frames: frames, FPS: 24}
			result, err := tools.muxLTX(ctx, input, output, req)
			if err != nil || result.Frames != frames || !result.HasAudio {
				t.Fatalf("mux = %+v, %v", result, err)
			}
			probe := exec.CommandContext(ctx, tools.ffprobe, "-v", "error", "-select_streams", "a:0", "-show_entries", "stream=duration", "-of", "default=noprint_wrappers=1:nokey=1", output)
			raw, err := probe.Output()
			if err != nil {
				t.Fatal(err)
			}
			duration, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64)
			if err != nil || duration < want-0.005 || duration > want+0.005 {
				t.Fatalf("audio duration = %q (%v), want approximately %.6f seconds", raw, err, want)
			}
		})
	}
}
