package video

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"math"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompareRates(t *testing.T) {
	for _, tc := range []struct {
		first, second string
		wantError     bool
	}{
		{"24/1", "48/2", false},
		{"30000/1001", "30/1", true},
		{"0/0", "24/1", true},
		{"", "24/1", true},
	} {
		if err := compareRates(tc.first, tc.second); (err != nil) != tc.wantError {
			t.Errorf("compareRates(%q, %q) = %v", tc.first, tc.second, err)
		}
	}
}

func TestCompareFramesRejectsDifferentPlaybackRates(t *testing.T) {
	tools, err := Discover()
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	for _, tc := range []struct{ name, rate string }{{"slow.mp4", "6"}, {"fast.mp4", "12"}} {
		cmd := exec.Command(tools.ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=64x64:r="+tc.rate,
			"-frames:v", "12", "-c:v", "libx264", "-threads:v", "2", filepath.Join(dir, tc.name))
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("create video: %v: %s", err, output)
		}
	}
	source := filepath.Join(dir, "slow.mp4")
	info, err := tools.Probe(context.Background(), source)
	if err != nil {
		t.Fatal(err)
	}
	_, err = tools.CompareFrames(context.Background(), source, filepath.Join(dir, "fast.mp4"), info)
	if err == nil || !strings.Contains(err.Error(), "same average frame rate") {
		t.Fatalf("mismatched rates were not rejected: %v", err)
	}
}

func TestFrameComparisonReportsRGBPSNR(t *testing.T) {
	frame := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	reference := image.NewNRGBA(frame.Rect)
	for x := 0; x < 2; x++ {
		frame.SetNRGBA(x, 0, color.NRGBA{R: 10, G: 10, B: 10, A: 255})
		reference.SetNRGBA(x, 0, color.NRGBA{A: 255})
	}
	var summary comparisonSummary
	if err := summary.observe(frame, reference); err != nil {
		t.Fatal(err)
	}
	got := summary.aggregate()
	want := 20 * math.Log10(255.0/10)
	if got.MeanRGBSquaredError != 100 || got.RGBPSNRDB == nil || math.Abs(*got.RGBPSNRDB-want) > 1e-9 {
		t.Fatalf("comparison = %+v, want MSE 100 and PSNR %f", got, want)
	}

	var identical comparisonSummary
	if err := identical.observe(reference, reference); err != nil {
		t.Fatal(err)
	}
	result := identical.aggregate()
	encoded, err := json.Marshal(result)
	if err != nil || result.MeanRGBSquaredError != 0 || result.RGBPSNRDB != nil || strings.Contains(string(encoded), "rgb_psnr_db") {
		t.Fatalf("identical frames must have zero MSE and omit infinite PSNR: %s (%v)", encoded, err)
	}
}
