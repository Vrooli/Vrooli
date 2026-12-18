package reconcile

import (
	"encoding/json"
	"fmt"
	"math"

	"experience-manager/internal/spec"
)

// Record what was actually observed, including captures with no collection.
// These records describe coverage and do not certify visual quality.
func collectionCoverageEvidence(target CaptureTarget, snapshot Snapshot, contracts map[string]collectionExperienceContract) []Evidence {
	if snapshot.CollectionLayouts == nil {
		return []Evidence{{ClaimID: "rcl-collection-coverage", ClaimType: "collection-layout-observation", Verdict: "unverifiable", Message: "The browser did not provide collection observations."}}
	}
	if len(*snapshot.CollectionLayouts) == 0 {
		return []Evidence{{ClaimID: "rcl-collection-coverage", ClaimType: "collection-layout-observation", Verdict: "skipped", Message: "No RCL collection was observed in this capture."}}
	}
	evidence := make([]Evidence, 0, len(*snapshot.CollectionLayouts))
	for index, observation := range *snapshot.CollectionLayouts {
		// Hit testing cannot see every painted overlay (notably pointer-events:
		// none), so clear samples are evidence for review, not a visual pass.
		message := fmt.Sprintf("CollectionPage %s was sampled for advisory review; unobstructed rendering is not proven.", observation.ComponentVersion)
		_, found := contracts[observation.ComponentVersion]
		if observation.ComponentID != "react-component-library:CollectionPage" || !found || !observation.AtScrollStart || observation.ResultTop == nil || observation.ResultBottom == nil || observation.ResultsOccluded == nil {
			message = fmt.Sprintf("Collection %s@%s was observed, but its version or populated initial-view evidence is incomplete.", observation.ComponentID, observation.ComponentVersion)
		} else {
			instance := snapshot
			instance.CollectionLayouts = &[]CollectionLayoutObservation{observation}
			if len(collectionLayoutFindingsWithContracts("", target, instance, contracts, "")) > 0 {
				message = fmt.Sprintf("CollectionPage %s was observed and has advisory findings requiring review.", observation.ComponentVersion)
			}
		}
		data, _ := json.Marshal(observation)
		evidence = append(evidence, Evidence{ClaimID: fmt.Sprintf("rcl-collection-%d", index+1), ClaimType: "collection-layout-observation", Verdict: "unverifiable", StateID: target.StateID, MeasurementJSON: string(data), Message: message})
	}
	return evidence
}

// Collection layout findings are advisory because an independent form can be
// intentional and the appropriate amount of visible content depends on the
// task. The observations never include user-entered values or page text.
func collectionLayoutFindings(loc string, target CaptureTarget, snapshot Snapshot) []spec.Finding {
	return collectionLayoutFindingsWithContract(loc, target, snapshot, nil, "")
}

func collectionLayoutFindingsWithContract(loc string, target CaptureTarget, snapshot Snapshot, contract *collectionExperienceContract, contractError string) []spec.Finding {
	var contracts map[string]collectionExperienceContract
	if contract != nil {
		contracts = map[string]collectionExperienceContract{contract.Version: *contract}
	}
	return collectionLayoutFindingsWithContracts(loc, target, snapshot, contracts, contractError)
}

func collectionLayoutFindingsWithContracts(loc string, target CaptureTarget, snapshot Snapshot, contracts map[string]collectionExperienceContract, contractError string) []spec.Finding {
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
		contract, found := contracts[observation.ComponentVersion]
		if found && observation.ComponentID == "react-component-library:CollectionPage" {
			minimumVisible, narrowWidth, maxFraction, reviewForms = contract.MinimumVisiblePixels, contract.NarrowViewportMaximumWidth, contract.MaximumInitialViewportFraction, contract.ReviewTrailingForms
			reviewSections = contract.ReviewTrailingActionSections
		} else if contracts != nil || contractError != "" {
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
				Message:   fmt.Sprintf("%s has %d independent action area(s) after its results in the same main region", context, *observation.TrailingActionSections),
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
		if observation.ResultsOccluded != nil && *observation.ResultsOccluded {
			findings = append(findings, spec.Finding{
				Code: spec.CodeClaimUnproven, Severity: spec.SeverityWarning,
				Message:   fmt.Sprintf("%s has results covered by another surface", context),
				Locations: []string{loc}, Suggestion: "Review whether persistent or overlapping content obscures the collection.",
			})
		} else if observation.ResultsOccluded == nil && visible > 0 {
			findings = append(findings, spec.Finding{
				Code: spec.CodeClaimUnverifiable, Severity: spec.SeverityInfo,
				Message:   fmt.Sprintf("%s has no unobstructed-results observation", context),
				Locations: []string{loc}, Suggestion: "Capture with a current browser driver and without a modal covering the collection.",
			})
		}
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
