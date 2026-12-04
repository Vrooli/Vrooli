package reconcile

import (
	"fmt"
	"math"

	"experience-manager/internal/spec"
)

// Collection layout findings are advisory because an independent form can be
// intentional and the appropriate amount of visible content depends on the
// task. The observations never include user-entered values or page text.
func collectionLayoutFindings(loc string, target CaptureTarget, snapshot Snapshot) []spec.Finding {
	return collectionLayoutFindingsWithContract(loc, target, snapshot, nil, "")
}

func collectionLayoutFindingsWithContract(loc string, target CaptureTarget, snapshot Snapshot, contract *collectionExperienceContract, contractError string) []spec.Finding {
	if snapshot.CollectionLayouts == nil {
		return []spec.Finding{{
			Code: spec.CodeClaimUnverifiable, Severity: spec.SeverityInfo,
			Message:   fmt.Sprintf("collection layout was not observed in state %q at viewport %q", target.StateID, target.ViewportID),
			Locations: []string{loc}, Suggestion: "Capture again with a Browser Automation Studio driver that supplies collection layout observations.",
		}}
	}
	var findings []spec.Finding
	for index, observation := range *snapshot.CollectionLayouts {
		context := fmt.Sprintf("collection %d in state %q at viewport %q", index+1, target.StateID, target.ViewportID)
		minimumVisible, narrowWidth, maxFraction, reviewForms := 40.0, 600.0, 0.6, true
		reviewSections := true
		if contract != nil && observation.ComponentID == "react-component-library:CollectionPage" && observation.ComponentVersion == contract.Version {
			minimumVisible, narrowWidth, maxFraction, reviewForms = contract.MinimumVisiblePixels, contract.NarrowViewportMaximumWidth, contract.MaximumInitialViewportFraction, contract.ReviewTrailingForms
			reviewSections = contract.ReviewTrailingActionSections
		} else if contract != nil || contractError != "" {
			reason := "the rendered component version does not match the canonical experience contract"
			if observation.ComponentID == "" || observation.ComponentVersion == "" {
				reason = "the rendered component has no exact version identity"
			}
			if contractError != "" {
				reason = "the canonical experience contract could not be loaded"
			}
			findings = append(findings, spec.Finding{
				Code: spec.CodeClaimUnverifiable, Severity: spec.SeverityInfo,
				Message:   fmt.Sprintf("%s uses advisory defaults because %s", context, reason),
				Locations: []string{loc}, Suggestion: "Use a version-stamped CollectionPage matching its RCL experience contract to inherit its parameters.",
			})
		}
		if reviewForms && observation.TrailingForms > 0 {
			findings = append(findings, spec.Finding{
				Code: spec.CodeClaimUnproven, Severity: spec.SeverityWarning,
				Message:   fmt.Sprintf("%s has %d form(s) after its results in the same main region", context, observation.TrailingForms),
				Locations: []string{loc}, Suggestion: "Review whether these tasks remain discoverable as the collection grows.",
			})
		}
		if reviewSections && observation.TrailingActionSections == nil {
			findings = append(findings, spec.Finding{
				Code: spec.CodeClaimUnverifiable, Severity: spec.SeverityInfo,
				Message:   fmt.Sprintf("%s did not report trailing action section observations", context),
				Locations: []string{loc}, Suggestion: "Capture again with a current Browser Automation Studio driver.",
			})
		} else if reviewSections && *observation.TrailingActionSections > 0 {
			findings = append(findings, spec.Finding{
				Code: spec.CodeClaimUnproven, Severity: spec.SeverityWarning,
				Message:   fmt.Sprintf("%s has %d independent action section(s) after its results in the same main region", context, *observation.TrailingActionSections),
				Locations: []string{loc}, Suggestion: "Review whether these tasks remain discoverable as the collection grows.",
			})
		}
		if !observation.AtScrollStart || observation.ResultTop == nil || observation.ResultBottom == nil {
			findings = append(findings, spec.Finding{
				Code: spec.CodeClaimUnverifiable, Severity: spec.SeverityInfo,
				Message:   fmt.Sprintf("%s did not provide an initial view of populated results", context),
				Locations: []string{loc}, Suggestion: "Capture a populated collection at the start of its scroll region to review initial result visibility.",
			})
			continue
		}
		viewportHeight := observation.ViewportBottom - observation.ViewportTop
		resultHeight := *observation.ResultBottom - *observation.ResultTop
		if viewportHeight <= 0 || resultHeight <= 0 {
			findings = append(findings, spec.Finding{
				Code: spec.CodeClaimUnverifiable, Severity: spec.SeverityInfo,
				Message:   fmt.Sprintf("%s has no measurable result or scroll viewport height", context),
				Locations: []string{loc}, Suggestion: "Capture a populated collection with a measurable scroll viewport.",
			})
			continue
		}
		visible := math.Max(0, math.Min(*observation.ResultBottom, observation.ViewportBottom)-math.Max(*observation.ResultTop, observation.ViewportTop))
		required := math.Min(minimumVisible, resultHeight)
		if visible < required {
			findings = append(findings, spec.Finding{
				Code: spec.CodeClaimUnproven, Severity: spec.SeverityWarning,
				Message:   fmt.Sprintf("%s shows %.0fpx of results in its %.0fpx scroll viewport", context, visible, viewportHeight),
				Locations: []string{loc}, Suggestion: "Review whether the collection controls leave enough room for results.",
			})
		} else if target.ViewportWidth > 0 && float64(target.ViewportWidth) <= narrowWidth && (*observation.ResultTop-observation.ViewportTop)/viewportHeight > maxFraction {
			used := 100 * (*observation.ResultTop - observation.ViewportTop) / viewportHeight
			findings = append(findings, spec.Finding{
				Code: spec.CodeClaimUnproven, Severity: spec.SeverityWarning,
				Message:   fmt.Sprintf("%s begins after %.0f%% of its scroll viewport", context, used),
				Locations: []string{loc}, Suggestion: "Review the space used by collection controls before the first result.",
			})
		}
	}
	return findings
}
