package uiruntime

import (
	"crypto/sha256"
	"fmt"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

type runtimeCaptureEvidence struct {
	ExecutionID      string `json:"executionId,omitempty"`
	Profile          string `json:"profile"`
	RequestedWidth   int    `json:"requestedWidth"`
	RequestedHeight  int    `json:"requestedHeight"`
	ObservedWidth    int32  `json:"observedWidth,omitempty"`
	ObservedHeight   int32  `json:"observedHeight,omitempty"`
	ScreenshotSHA256 string `json:"screenshotSha256,omitempty"`
}

func captureEvidence(result *runResult, profile viewportProfile) *commonv1.AssessmentEvidence {
	proof := runtimeCaptureEvidence{
		Profile: profile.id, RequestedWidth: profile.width, RequestedHeight: profile.height,
		ObservedWidth: result.viewportWidth, ObservedHeight: result.viewportHeight,
	}
	proof.ExecutionID = safeExecutionID(result.executionID)
	if len(result.screenshotPNG) > 0 {
		proof.ScreenshotSHA256 = fmt.Sprintf("%x", sha256.Sum256(result.screenshotPNG))
	}
	locator := ""
	if proof.ExecutionID != "" {
		locator = "bas-execution:" + proof.ExecutionID
	}
	return &commonv1.AssessmentEvidence{
		Kind:    "ui_health_runtime_capture.v1",
		Summary: fmt.Sprintf("Device Control observation for %s (%d × %d requested)", profile.id, profile.width, profile.height),
		Locator: locator,
		Payload: mustJSON(proof),
	}
}
