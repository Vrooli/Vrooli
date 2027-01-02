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

func TestCompareFramesRejectsDifferentFrameTimesAtSameAverageRate(t *testing.T) {
	tools, err := Discover()
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	for _, tc := range []struct{ name, filter string }{
		{"constant.mp4", "settb=1/16,setpts=N*4"},
		{"variable.mp4", `settb=1/16,setpts=if(eq(N\,1)\,3\,if(eq(N\,2)\,9\,N*4))`},
	} {
		cmd := exec.Command(tools.ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=64x64:r=4:d=1",
			"-vf", tc.filter, "-fps_mode", "vfr", "-enc_time_base", "1:16", "-c:v", "libx264", "-threads:v", "1", filepath.Join(dir, tc.name))
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("create video: %v: %s", err, output)
		}
	}
	constant, variable := filepath.Join(dir, "constant.mp4"), filepath.Join(dir, "variable.mp4")
	info, err := tools.Probe(context.Background(), constant)
	if err != nil {
		t.Fatal(err)
	}
	other, err := tools.Probe(context.Background(), variable)
	if err != nil || info.AverageRate != other.AverageRate || info.Frames != other.Frames {
		t.Fatalf("fixture needs equal average rates and counts: %+v %+v %v", info, other, err)
	}
	if _, err := tools.CompareFrames(context.Background(), constant, constant, info); err != nil {
		t.Fatalf("identical timestamps rejected: %v", err)
	}
	if _, err := tools.CompareFrames(context.Background(), constant, variable, info); err == nil || !strings.Contains(err.Error(), "aligned frame timestamps") {
		t.Fatalf("different frame timestamps accepted: %v", err)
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

func TestFrameComparisonExposesShortFlicker(t *testing.T) {
	gray := func(value uint8) *image.NRGBA {
		frame := image.NewNRGBA(image.Rect(0, 0, 2, 2))
		for y := 0; y < 2; y++ {
			for x := 0; x < 2; x++ {
				frame.SetNRGBA(x, y, color.NRGBA{R: value, G: value, B: value, A: 255})
			}
		}
		return frame
	}
	var summary comparisonSummary
	for _, value := range []uint8{0, 0, 100, 0, 0, 0} {
		if err := summary.observe(gray(value), gray(0)); err != nil {
			t.Fatal(err)
		}
	}
	got := summary.aggregate()
	if got.MeanAdjacentLumaError != 40 || got.MaxAdjacentLumaError != 100 || got.MaxAdjacentLumaFrame == nil || *got.MaxAdjacentLumaFrame != 2 {
		t.Fatalf("flicker comparison = %+v", got)
	}
	if err := summary.observe(image.NewNRGBA(image.Rect(0, 0, 3, 2)), image.NewNRGBA(image.Rect(0, 0, 3, 2))); err == nil {
		t.Fatal("geometry change must be rejected rather than corrupting temporal comparison")
	}
}

func TestFrameComparisonExposesLocalizedFlicker(t *testing.T) {
	black := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	changed := image.NewNRGBA(black.Rect)
	for y := 8; y < 12; y++ {
		for x := 12; x < 16; x++ {
			changed.SetNRGBA(x, y, color.NRGBA{R: 200, G: 200, B: 200, A: 255})
		}
	}
	var summary comparisonSummary
	if err := summary.observe(black, black); err != nil {
		t.Fatal(err)
	}
	if err := summary.observe(changed, black); err != nil {
		t.Fatal(err)
	}
	got := summary.aggregate()
	local := got.MaxLocalAdjacentLuma
	if got.MaxAdjacentLumaError != 3.125 || local == nil || local.Error != 200 || local.Frame != 1 || local.X != 12 || local.Y != 8 || local.Width != 4 || local.Height != 4 {
		t.Fatalf("localized flicker comparison = %+v local=%+v", got, local)
	}
}
