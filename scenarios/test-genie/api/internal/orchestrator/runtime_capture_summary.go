package orchestrator

import (
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"

	"github.com/google/uuid"
	architecturev1 "github.com/vrooli/vrooli/packages/proto/gen/go/architecture/v1"
	runspb "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs"
)

const (
	maxRuntimeCaptures     = 16
	maxCaptureFindingCodes = 8
)

var runtimeFindingCode = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,95}$`)

type runtimeCaptureIdentity struct {
	ExecutionID      string `json:"executionId"`
	Profile          string `json:"profile"`
	RequestedWidth   int32  `json:"requestedWidth"`
	RequestedHeight  int32  `json:"requestedHeight"`
	ObservedWidth    int32  `json:"observedWidth"`
	ObservedHeight   int32  `json:"observedHeight"`
	ScreenshotSHA256 string `json:"screenshotSha256"`
}

// runtimeCaptureSummary retains only known, bounded provenance in the index.
// Provider text, locators, and the full evidence payload stay in findings.json.
func runtimeCaptureSummary(findings []*architecturev1.ArchitectureFinding) ([]*runspb.RuntimeCaptureObservation, bool) {
	seen := make(map[runtimeCaptureIdentity]*runspb.RuntimeCaptureObservation, maxRuntimeCaptures)
	var summary []*runspb.RuntimeCaptureObservation
	truncated := false
	for _, finding := range findings {
		for _, evidence := range finding.GetEvidence() {
			if evidence.GetKind() != "ui_health_runtime_capture.v1" || len(evidence.GetPayload()) > 1024 {
				continue
			}
			var capture runtimeCaptureIdentity
			if json.Unmarshal(evidence.GetPayload(), &capture) != nil || !capture.valid() {
				continue
			}
			observation := seen[capture]
			if observation == nil {
				if len(summary) == maxRuntimeCaptures {
					truncated = true
					continue
				}
				observation = &runspb.RuntimeCaptureObservation{
					ExecutionId: capture.ExecutionID, ViewportProfile: capture.Profile,
					RequestedWidth: capture.RequestedWidth, RequestedHeight: capture.RequestedHeight,
					ObservedWidth: capture.ObservedWidth, ObservedHeight: capture.ObservedHeight,
					ScreenshotSha256: capture.ScreenshotSHA256,
				}
				seen[capture] = observation
				summary = append(summary, observation)
			}
			if capture.ExecutionID == "" && capture.ScreenshotSHA256 == "" {
				continue
			}
			code := finding.GetCode()
			if !runtimeFindingCode.MatchString(code) || slices.Contains(observation.FindingCodes, code) {
				continue
			}
			if len(observation.FindingCodes) == maxCaptureFindingCodes {
				observation.FindingCodesTruncated = true
				continue
			}
			observation.FindingCodes = append(observation.FindingCodes, code)
		}
	}
	return summary, truncated
}

func (capture runtimeCaptureIdentity) valid() bool {
	if capture.Profile != "desktop" && capture.Profile != "mobile" {
		return false
	}
	if capture.RequestedWidth <= 0 || capture.RequestedHeight <= 0 || capture.ObservedWidth < 0 || capture.ObservedHeight < 0 {
		return false
	}
	if capture.ExecutionID != "" {
		id, err := uuid.Parse(capture.ExecutionID)
		if err != nil || id == uuid.Nil || id.String() != capture.ExecutionID {
			return false
		}
	}
	if capture.ScreenshotSHA256 != "" {
		digest, err := hex.DecodeString(capture.ScreenshotSHA256)
		if err != nil || len(digest) != 32 {
			return false
		}
	}
	return true
}
