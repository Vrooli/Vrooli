package inspection

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// LocalDetectorName is the reader-facing name of the on-host authorship-signal
// check. Unlike the external detectors (pangram, gptzero), it runs a local
// binary, so it needs no API key, costs nothing, and never sends document text
// off the host. That is why it runs on every analyze without a consent gate:
// consent exists to bound what leaves the machine, and nothing does.
const LocalDetectorName = "prosedetect"

// proseDetectBinary locates the local detector: an explicit PROSEDETECT_BIN, a
// binary on PATH, or the repository build beside this scenario.
func proseDetectBinary() string {
	if explicit := strings.TrimSpace(os.Getenv("PROSEDETECT_BIN")); explicit != "" {
		if info, err := os.Stat(explicit); err == nil && !info.IsDir() {
			return explicit
		}
	}
	if found, err := exec.LookPath("prosedetect"); err == nil {
		return found
	}
	candidates := []string{
		filepath.Join("packages", "prosedetect", "prosedetect"),
		filepath.Join("..", "packages", "prosedetect", "prosedetect"),
		filepath.Join("..", "..", "packages", "prosedetect", "prosedetect"),
		filepath.Join("..", "..", "..", "packages", "prosedetect", "prosedetect"),
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

// LocalDetect scores a draft with the local detector and turns the reading into
// a reader-facing result. It abstains honestly on text too short to score and
// never presents a number as an authorship verdict.
func LocalDetect(ctx context.Context, text string) DetectorResult {
	result := DetectorResult{Name: LocalDetectorName, Status: "unavailable"}
	binary := proseDetectBinary()
	if binary == "" {
		result.Detail = "Local detector binary is not installed; no text left this host."
		return result
	}
	args := []string{"score"}
	if calibration := strings.TrimSpace(os.Getenv("PROSEDETECT_CALIBRATION")); calibration != "" {
		args = append(args, "--calibration", calibration)
	}
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	command := exec.CommandContext(runCtx, binary, args...)
	command.Stdin = strings.NewReader(text)
	var stdout bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &bytes.Buffer{}
	if err := command.Run(); err != nil {
		result.Status = "error"
		result.Detail = "Local detector could not score this text."
		return result
	}
	var reading struct {
		AILikelihood float64 `json:"ai_likelihood"`
		Band         string  `json:"band"`
		Confident    bool    `json:"confident"`
		Reliability  string  `json:"reliability"`
	}
	if json.Unmarshal(stdout.Bytes(), &reading) != nil {
		result.Status = "error"
		result.Detail = "Local detector returned an unreadable result."
		return result
	}
	result.Status = "complete"
	if !reading.Confident {
		result.Summary = "Too short to score"
		result.Detail = "The local detector abstained: this sample is below its minimum length, so no authorship signal is reported."
		return result
	}
	humanlikeness := int((1 - reading.AILikelihood) * 100)
	result.Summary = fmt.Sprintf("Reads %d%% humanlike", humanlikeness)
	result.Detail = fmt.Sprintf(
		"Local AI-likelihood %.2f (band %s, calibration %s). A signal, not a verdict; AI-assisted writing is legitimate.",
		reading.AILikelihood, reading.Band, reading.Reliability)
	return result
}
