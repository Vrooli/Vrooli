package visualhealth

import (
	"fmt"
	"strings"

	"ui-health/internal/visualhealth/pixel"

	visualpb "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth"
)

const (
	steadyStateLabelPrefix   = "steady-state:"
	minimumFlickerChangeRate = 0.12
)

type temporalFinding struct {
	stepIndex int
	finding   *visualpb.VisualFinding
}

// temporalFlickerFindings checks only explicitly repeated steady-state
// captures. Ordinary journey steps are transitions and cannot be judged as
// flicker without an expected-state contract.
func (a Analyzer) temporalFlickerFindings(steps []*visualpb.VisualStepArtifact) []temporalFinding {
	var out []temporalFinding
	for i := 0; i+2 < len(steps); i++ {
		first, middle, last := steps[i], steps[i+1], steps[i+2]
		if !sameSteadyState(first, middle, last) {
			continue
		}
		before, err := pixel.Compare(first.GetScreenshotPng(), middle.GetScreenshotPng(), a.thresholds)
		if err != nil || before.ChangedFraction < minimumFlickerChangeRate {
			continue
		}
		after, err := pixel.Compare(middle.GetScreenshotPng(), last.GetScreenshotPng(), a.thresholds)
		if err != nil || after.ChangedFraction < minimumFlickerChangeRate {
			continue
		}
		settled, err := pixel.Compare(first.GetScreenshotPng(), last.GetScreenshotPng(), a.thresholds)
		if err != nil || !settled.Identical {
			continue
		}
		out = append(out, temporalFinding{
			stepIndex: i + 1,
			finding: &visualpb.VisualFinding{
				Code: "visual_temporal_flicker", Severity: visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR,
				Category: visualpb.VisualCategory_VISUAL_CATEGORY_PIXEL,
				Message:  "a repeated steady-state capture briefly changed and then returned to its prior appearance",
				Location: locationFor(middle),
				Evidence: fmt.Sprintf("stable frames %q → %q differ from the middle frame (%.0f%%, %.0f%% changed); first and last differ by %.1f%%",
					first.GetStepId(), last.GetStepId(), before.ChangedFraction*100, after.ChangedFraction*100, settled.ChangedFraction*100),
				Remediation: "Keep the rendered state stable after readiness, or declare the changing region as intentional in the capture contract.",
				StepId:      middle.GetStepId(),
			},
		})
	}
	return out
}

func sameSteadyState(steps ...*visualpb.VisualStepArtifact) bool {
	if len(steps) != 3 || steps[0] == nil || steps[1] == nil || steps[2] == nil {
		return false
	}
	label := strings.TrimSpace(steps[0].GetLabel())
	if !strings.HasPrefix(label, steadyStateLabelPrefix) || label == steadyStateLabelPrefix {
		return false
	}
	for _, step := range steps {
		if strings.TrimSpace(step.GetLabel()) != label || strings.TrimSpace(step.GetUrl()) != strings.TrimSpace(steps[0].GetUrl()) ||
			!sameViewport(step.GetViewport(), steps[0].GetViewport()) || len(step.GetScreenshotPng()) == 0 {
			return false
		}
	}
	return true
}

func sameViewport(a, b *visualpb.Viewport) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.GetWidth() == b.GetWidth() && a.GetHeight() == b.GetHeight() &&
		a.GetDeviceProfile() == b.GetDeviceProfile() && a.GetDeviceScaleFactor() == b.GetDeviceScaleFactor()
}
