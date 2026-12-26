package evidence

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestAnalyzePresentationTimestampsCountsEncodedTimelineGaps(t *testing.T) {
	got := AnalyzePresentationTimestamps([]time.Duration{0, 40 * time.Millisecond, 80 * time.Millisecond, 200 * time.Millisecond, 240 * time.Millisecond})
	if got.Accounting != "measured" || got.FrameCount != 5 || got.MeasuredIntervals != 4 {
		t.Fatalf("unexpected timeline accounting: %+v", got)
	}
	if got.MedianIntervalMS != 40 || got.MaximumIntervalMS != 120 || got.EncodedGapIntervals != 1 {
		t.Fatalf("unexpected timeline values: %+v", got)
	}
}

func TestMeasureVideoTimelineReadsEncodedArtifact(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe unavailable")
	}
	path := filepath.Join(t.TempDir(), "timeline.mp4")
	output, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=blue:s=64x64:r=10:d=1", "-c:v", "libx264", "-y", path).CombinedOutput()
	if err != nil {
		t.Fatalf("generate timeline fixture: %v (%s)", err, output)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := MeasureVideoTimeline(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.Accounting != "measured" || got.FrameCount < 3 || got.MeasuredIntervals != got.FrameCount-1 {
		t.Fatalf("unexpected artifact timeline: %+v", got)
	}
	if got.AudioVideoOffsetAccounting != "not_applicable" || got.AudioVideoOffsetMS != nil {
		t.Fatalf("video-only artifact must mark A/V offset not applicable: %+v", got)
	}
}

func TestMeasureVideoTimelineReportsEncodedAudioVideoOffset(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe unavailable")
	}
	path := filepath.Join(t.TempDir(), "audio-video-offset.mp4")
	args := []string{"-v", "error", "-f", "lavfi", "-i", "color=c=blue:s=64x64:r=10:d=1", "-itsoffset", "0.250", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=1", "-map", "0:v", "-map", "1:a", "-c:v", "libx264", "-c:a", "aac", "-shortest", "-y", path}
	output, err := exec.Command("ffmpeg", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("generate offset fixture: %v (%s)", err, output)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := MeasureVideoTimeline(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.AudioVideoOffsetAccounting != "measured" || got.AudioVideoOffsetMS == nil {
		t.Fatalf("expected measured encoded A/V offset: %+v", got)
	}
	if *got.AudioVideoOffsetMS < 180 || *got.AudioVideoOffsetMS > 270 {
		t.Fatalf("expected delayed audio near 250ms after AAC framing, got %.3fms", *got.AudioVideoOffsetMS)
	}
}

func TestAnalyzePresentationTimestampsKeepsInsufficientOrInvalidDataUnknown(t *testing.T) {
	for name, timestamps := range map[string][]time.Duration{
		"too few":      {0, time.Second},
		"duplicate":    {0, time.Second, time.Second},
		"out of order": {0, 2 * time.Second, time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			got := AnalyzePresentationTimestamps(timestamps)
			if got.Accounting != "unknown" || got.Reason == "" {
				t.Fatalf("expected explicit unknown timeline, got %+v", got)
			}
		})
	}
}
