package validation

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/vrooli/maturity-go/assessment"
	architecturev1 "github.com/vrooli/vrooli/packages/proto/gen/go/architecture/v1"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

// severityToAssessment maps a normalized branding severity to the assessment
// vocabulary the maturity-go normalizer expects.
func severityToAssessment(s Severity) string {
	switch s {
	case SeverityError:
		return "SEVERITY_ERROR"
	case SeverityWarning:
		return "SEVERITY_WARNING"
	case SeverityInfo:
		return "SEVERITY_INFO"
	default:
		return "SEVERITY_WARNING"
	}
}

// BuildMaturityAssessment projects branding findings onto the branding maturity
// ladder declared in brand-manager's .vrooli/test-genie.json (spec) and returns
// the shared MaturityAssessment test-genie reads.
func BuildMaturityAssessment(scan *ScanResult, spec assessment.Spec) (*commonv1.MaturityAssessment, error) {
	assessed := make([]assessment.Finding, 0, len(scan.Findings))
	for _, f := range scan.Findings {
		proof, err := assessmentEvidence(f)
		if err != nil {
			return nil, err
		}
		fixClass := string(assessment.FixClassManual)
		if f.AutofixAvailable {
			fixClass = "autofix"
		}
		assessed = append(assessed, assessment.Finding{
			Evidence:         proof,
			FixClass:         fixClass,
			Code:             f.RuleID,
			Severity:         severityToAssessment(f.Severity),
			Title:            f.Title,
			Message:          f.Description,
			Location:         f.FilePath,
			Remediation:      f.RecommendedRemediation,
			Source:           architecturev1.FindingSource_FINDING_SOURCE_BRANDING,
			Phase:            spec.Phase,
			AutofixAvailable: f.AutofixAvailable,
		})
	}
	// Keep checked questions ahead of skips when all findings are clear.
	spec.Capabilities = slices.Clone(spec.Capabilities)
	slices.SortStableFunc(spec.Capabilities, func(a, b assessment.CapabilitySpec) int {
		_, left := scan.Skipped[a.ID]
		_, right := scan.Skipped[b.ID]
		if left == right {
			return 0
		}
		if left {
			return 1
		}
		return -1
	})
	got, err := assessment.BuildProtoAssessment(assessment.BuildInput{
		Scenario: scan.Scenario,
		Spec:     spec,
		Findings: assessed,
	})
	if err != nil {
		return nil, err
	}
	if len(scan.Skipped) > 0 {
		scan.markSkipped(got, spec)
		got.Presentation = assessment.BuildPhasePresentation(got)
	}
	return got, assessment.ValidateAssessment(got)
}

// The shared normalizer sees no finding for a skip and assumes a pass.
// Retain all three levels and the reason without creating a repair task.
func (scan *ScanResult) markSkipped(got *commonv1.MaturityAssessment, spec assessment.Spec) {
	focus := got.GetHighestPriorityCapability()
	for _, c := range got.Capabilities {
		reason, skipped := scan.Skipped[c.Id]
		if !skipped {
			continue
		}
		c.CurrentLevel, c.NextLevel = "L0", "L1"
		c.PriorityReason, c.CurrentSummary = reason, reason
		for _, capability := range spec.Capabilities {
			if capability.ID == c.Id && len(capability.Levels) > 0 {
				c.NextUnlock = capability.Levels[0].NextUnlock
				break
			}
		}
		c.Clean = false
		got.Local.Clean = false
		c.UnknownCount = 1
		got.Local.UnknownCount++
		if focus.GetCapabilityId() == c.Id {
			focus.CurrentLevel, focus.NextLevel, focus.Reason = c.CurrentLevel, c.NextLevel, reason
			got.Local.CurrentLevel, got.Local.NextLevel = c.CurrentLevel, c.NextLevel
		}
	}
}

// Native detail includes full diagnostics. Keep the shared evidence small
// because Test Genie persists it for each finding across repeated runs.
func assessmentEvidence(f Finding) ([]*commonv1.AssessmentEvidence, error) {
	if len(f.Evidence) == 0 {
		return nil, nil
	}
	payload, err := json.Marshal(f.Evidence)
	if err != nil {
		return nil, fmt.Errorf("encode %s observations: %w", f.RuleID, err)
	}
	proof := &commonv1.AssessmentEvidence{Kind: "branding." + f.RuleID, Locator: f.FilePath, Summary: f.WhyItMatters}
	if len(payload) <= 4096 {
		proof.Payload = payload
	} else {
		proof.Summary += " See the full observations in Brand Manager."
	}
	return []*commonv1.AssessmentEvidence{proof}, nil
}
