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

// detectorArgs builds the fixed score command. An operator calibration override
// is accepted only when it names an existing regular file.
func detectorArgs() ([]string, error) {
	args := []string{"score"}
	calibration := strings.TrimSpace(os.Getenv("PROSEDETECT_CALIBRATION"))
	if calibration == "" {
		return args, nil
	}
	if strings.ContainsRune(calibration, '\x00') {
		return nil, fmt.Errorf("calibration path is invalid")
	}
	info, err := os.Stat(calibration)
	if err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("calibration file is unavailable")
	}
	return append(args, "--calibration", calibration), nil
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
