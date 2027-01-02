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
func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

func proseDetectBinary() string {
	if explicit := strings.TrimSpace(os.Getenv("PROSEDETECT_BIN")); explicit != "" {
		if !strings.ContainsRune(explicit, '\x00') && isExecutableFile(explicit) {
			return explicit
		}
	}
	if found, err := exec.LookPath("prosedetect"); err == nil && isExecutableFile(found) {
		return found
	}
	candidates := []string{
		filepath.Join("packages", "prosedetect", "prosedetect"),
		filepath.Join("..", "packages", "prosedetect", "prosedetect"),
		filepath.Join("..", "..", "packages", "prosedetect", "prosedetect"),
		filepath.Join("..", "..", "..", "packages", "prosedetect", "prosedetect"),
	}
	for _, candidate := range candidates {
		if isExecutableFile(candidate) {
			return candidate
		}
	}
	return ""
}

// detectorArgs builds the fixed score command. The calibration is resolved by
// calibrationPath: an explicit operator override wins, otherwise a fitted
// calibration shipped beside the detector binary is used, otherwise the binary's
// embedded prior. A named override that cannot be read is an error, never a
// silent fallback.
func detectorArgs() ([]string, error) {
	args := []string{"score"}
	calibration, err := calibrationPath()
	if err != nil {
		return nil, err
	}
	if calibration == "" {
		return args, nil
	}
	return append(args, "--calibration", calibration), nil
}

// ShippedCalibrationFile is the fitted calibration shipped in the detector's
// own calibrations directory. When it is present the scenario scores with a
// measured calibration instead of the embedded prior, so the AI-text criterion
// is a decision rather than an advisory reading.
const ShippedCalibrationFile = "fitted-repocorpus.json"

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// calibrationPath resolves the calibration the on-host detector should use.
// Priority: an explicit PROSEDETECT_CALIBRATION (validated, error if unreadable),
// then the fitted calibration shipped beside the resolved binary, then none (the
// binary uses its embedded prior).
func calibrationPath() (string, error) {
	if explicit := strings.TrimSpace(os.Getenv("PROSEDETECT_CALIBRATION")); explicit != "" {
		if strings.ContainsRune(explicit, '\x00') {
			return "", fmt.Errorf("calibration path is invalid")
		}
		if !isRegularFile(explicit) {
			return "", fmt.Errorf("calibration file is unavailable")
		}
		return explicit, nil
	}
	binary := proseDetectBinary()
	if binary == "" {
		return "", nil
	}
	shipped := filepath.Join(filepath.Dir(binary), "calibrations", ShippedCalibrationFile)
	if isRegularFile(shipped) {
		return shipped, nil
	}
	return "", nil
}

// LocalReading is the raw reading the on-host detector returns, before any
// reader-facing framing. It is retained so a caller can use the number without
// re-parsing the display string, and so a short-text abstention (Confident
// false) is visible rather than a silent pass.
type LocalReading struct {
	AILikelihood  float64 `json:"ai_likelihood"`
	Band          string  `json:"band"`
	Confident     bool    `json:"confident"`
	Reliability   string  `json:"reliability"`
	CalibrationID string  `json:"calibration_id,omitempty"`
}

// runLocalDetector locates and runs the on-host detector. status is one of
// "unavailable", "error" or "complete"; detail carries the failure reason for a
// non-complete status.
func runLocalDetector(ctx context.Context, text string) (LocalReading, string, string) {
	var reading LocalReading
	binary := proseDetectBinary()
	if binary == "" {
		return reading, "unavailable", "Local detector binary is not installed; no text left this host."
	}
	args, err := detectorArgs()
	if err != nil {
		return reading, "error", "Local detector calibration setting is invalid."
	}
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	command := exec.CommandContext(runCtx, binary, args...)
	command.Stdin = strings.NewReader(text)
	var stdout bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &bytes.Buffer{}
	if err := command.Run(); err != nil {
		return reading, "error", "Local detector could not score this text."
	}
	if json.Unmarshal(stdout.Bytes(), &reading) != nil {
		return reading, "error", "Local detector returned an unreadable result."
	}
	return reading, "complete", ""
}

// LocalScore runs the on-host detector and returns the raw reading. ok is false
// when the binary is unavailable or the text cannot be scored, so a caller can
// abstain rather than invent a number. It is the numeric form of LocalDetect
// used by callers (such as job-material acceptance) that need the score itself.
func LocalScore(ctx context.Context, text string) (LocalReading, bool) {
	reading, status, _ := runLocalDetector(ctx, text)
	return reading, status == "complete"
}

// LocalDetect scores a draft with the local detector and turns the reading into
// a reader-facing result. It abstains honestly on text too short to score and
// never presents a number as an authorship verdict.
func LocalDetect(ctx context.Context, text string) DetectorResult {
	reading, status, detail := runLocalDetector(ctx, text)
	result := DetectorResult{Name: LocalDetectorName, Status: status, Detail: detail}
	if status != "complete" {
		return result
	}
	if !reading.Confident {
		result.Summary = "Too short to score"
		result.Detail = "The local detector abstained: this sample is below its minimum length, so no authorship signal is reported."
		return result
	}
	humanlikeness := int((1 - reading.AILikelihood) * 100)
	result.Summary = fmt.Sprintf("Reads %d%% humanlike", humanlikeness)
	calibration := reading.CalibrationID
	if calibration == "" {
		calibration = reading.Reliability
	}
	result.Detail = fmt.Sprintf(
		"Local AI-likelihood %.2f (band %s, calibration %s, reliability %s). A signal, not a verdict; AI-assisted writing is legitimate.",
		reading.AILikelihood, reading.Band, calibration, reading.Reliability)
	return result
}
