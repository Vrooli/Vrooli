package visualhealth

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"

	visualpb "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth"
)

//go:embed rendered_invariants.json
var renderedInvariantData []byte

type renderedInvariant struct {
	ID                string   `json:"id"`
	RequiredArtifacts []string `json:"requiredArtifacts"`
	Remediation       string   `json:"remediation"`
}

type renderedRect struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

func renderedInvariants(step *visualpb.VisualStepArtifact, layout map[string]any, snap layoutSnapshot) []*visualpb.VisualFinding {
	request, present := layout["renderedInvariantProbe"]
	if !present || request == false {
		return nil
	}
	// A full probe exercises the token change and overlay lifecycle. A passive
	// layout snapshot can request a specific invariant it actually measured.
	selected, _ := request.(string)
	var rules []renderedInvariant
	var findings []*visualpb.VisualFinding
	if err := json.Unmarshal(renderedInvariantData, &rules); err != nil {
		return []*visualpb.VisualFinding{invariantFinding(renderedInvariant{ID: "probe"}, step, "invalid rules", "could not load the rendered invariant rules")}
	}
	for _, rule := range rules {
		if request != true && rule.ID != selected {
			continue
		}
		code, evidence, measured := evaluateRenderedInvariant(rule.ID, layout, snap)
		if !measured {
			findings = append(findings, invariantFinding(rule, step, "rendered invariant evidence is missing", "missing required rendered evidence: "+strings.Join(rule.RequiredArtifacts, ", ")))
			continue
		}
		findings = append(findings, invariantFinding(rule, step, code, evidence))
	}
	if len(findings) == 0 {
		return []*visualpb.VisualFinding{invariantFinding(renderedInvariant{ID: "probe"}, step, "invalid probe", "expected a boolean or a known rendered invariant ID")}
	}
	return findings
}

func evaluateRenderedInvariant(id string, layout map[string]any, snap layoutSnapshot) (code, evidence string, measured bool) {
	switch id {
	case "design_token_diff_confined":
		diff, ok := layout["tokenDiff"].(map[string]any)
		if !ok || firstString(diff, "beforeScreenshotSha256") == "" || firstString(diff, "afterScreenshotSha256") == "" ||
			firstString(diff, "token") == "" || len(arrayValue(diff, "tokenBoundSurfaces")) == 0 || len(arrayValue(diff, "changedPixelBounds")) == 0 {
			return "", "", false
		}
		surfaces := rects(diff["tokenBoundSurfaces"])
		changes := rects(diff["changedPixelBounds"])
		if len(surfaces) == 0 || len(changes) == 0 {
			return "", "", false
		}
		for _, change := range changes {
			contained := false
			for _, surface := range surfaces {
				if rectContains(surface, change) {
					contained = true
					break
				}
			}
			if !contained {
				return id, fmt.Sprintf("token %s changed pixels outside token-bound surfaces: %+v", firstString(diff, "token"), change), true
			}
		}
		return "", "token diff bounds are contained by rendered token-bound surfaces", true
	case "overlay_focus_restored":
		probes := arrayValue(layout, "overlayCloseFocusProbes")
		if len(probes) == 0 {
			return "", "", false
		}
		for _, raw := range probes {
			probe, ok := raw.(map[string]any)
			if !ok || firstString(probe, "opener") == "" || firstString(probe, "focusedAfterClose") == "" {
				return "", "", false
			}
			if firstString(probe, "opener") != firstString(probe, "focusedAfterClose") {
				return id, fmt.Sprintf("overlay %q returned focus to %q; opener was %q", firstString(probe, "overlay"), firstString(probe, "focusedAfterClose"), firstString(probe, "opener")), true
			}
		}
		return "", fmt.Sprintf("focus returned to the opener after %d rendered overlay close(s)", len(probes)), true
	case "viewport_360_no_horizontal_overflow":
		if snap.ViewportWidth != 360 || snap.DocumentWidth <= 0 {
			return "", "", false
		}
		if snap.DocumentWidth > 360 {
			return id, fmt.Sprintf("document width %.0fpx exceeds the 360px viewport", snap.DocumentWidth), true
		}
		return "", "document width is at most 360px", true
	default:
		return "", "", false
	}
}

func invariantFinding(rule renderedInvariant, step *visualpb.VisualStepArtifact, result, evidence string) *visualpb.VisualFinding {
	severity := visualpb.VisualSeverity_VISUAL_SEVERITY_INFO
	verdict := "pass"
	if result != "" {
		severity = severityError
		verdict = "fail"
	}
	return &visualpb.VisualFinding{
		Code: "rendered_invariant_" + rule.ID + "_" + verdict, Severity: severity, Category: categoryLayout,
		Message: "rendered UI invariant " + verdict, Evidence: evidence,
		Remediation: rule.Remediation, Location: locationFor(step), StepId: step.GetStepId(),
	}
}

func rects(raw any) []renderedRect {
	items := arrayValue(map[string]any{"rects": raw}, "rects")
	out := make([]renderedRect, 0, len(items))
	for _, item := range items {
		if rect, ok := item.(map[string]any); ok {
			out = append(out, renderedRect{X: firstNumber(rect, "x"), Y: firstNumber(rect, "y"), Width: firstNumber(rect, "width"), Height: firstNumber(rect, "height")})
		}
	}
	return out
}

func rectContains(outer, inner renderedRect) bool {
	return inner.X >= outer.X && inner.Y >= outer.Y && inner.X+inner.Width <= outer.X+outer.Width && inner.Y+inner.Height <= outer.Y+outer.Height
}
