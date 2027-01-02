package provider

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	validation "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/validation"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	sv "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
)

func statusLabel(status sv.ValidationStatus) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(status.String(), "VALIDATION_STATUS_"), "_", " "))
}

func validationOutcome(response *sv.ValidateScenarioResponse) error {
	switch response.GetStatus() {
	case sv.ValidationStatus_VALIDATION_STATUS_PASSED, sv.ValidationStatus_VALIDATION_STATUS_DEGRADED, sv.ValidationStatus_VALIDATION_STATUS_SKIPPED:
		return nil
	case sv.ValidationStatus_VALIDATION_STATUS_FAILED:
		return fmt.Errorf("resolve the blocking branding findings for %s before release", response.GetScenario())
	default:
		return fmt.Errorf("branding validation for %s did not complete (%s)", response.GetScenario(), statusLabel(response.GetStatus()))
	}
}

func validationReport(response *sv.ValidateScenarioResponse, path string) cliapp.ListReport {
	scan, problem := brandingDetail(response)
	summary, results := presentationReport(response.GetAssessment().GetPresentation(), scan.GetFindings())
	report := cliapp.ListReport{
		Summary:        []string{headline(response, scan), summary},
		ResultsHeading: "Branding checks", Results: results,
	}
	if problem != "" {
		report.Summary = append(report.Summary, problem)
		return report
	}
	if len(scan.Findings) == 0 {
		return report
	}
	if n := scan.GetSummary().GetAutofixable(); n > 0 {
		report.Summary[1] += " · " + plural(n, "automatic fix", "automatic fixes")
	}
	report.ResultsHeading = "Branding findings and checks"
	rows, hints := findings(scan, path)
	report.Results, report.RetrievalHints = append(rows, results...), hints
	return report
}

func plural(n int32, single, multiple string) string {
	if n == 1 {
		return "1 " + single
	}
	return fmt.Sprintf("%d %s", n, multiple)
}

// A passing release gate can still have findings or incomplete coverage.
func headline(response *sv.ValidateScenarioResponse, scan *validation.BrandingScanResponse) string {
	p := response.GetAssessment().GetPresentation()
	counts := scan.GetSummary()
	skipped := max(counts.GetSkipped(), p.GetUnknownCount())
	label := statusLabel(response.GetStatus())
	switch response.GetStatus() {
	case sv.ValidationStatus_VALIDATION_STATUS_FAILED:
		label = "Release blocked"
	case sv.ValidationStatus_VALIDATION_STATUS_SKIPPED:
		label = "Branding checks skipped"
	case sv.ValidationStatus_VALIDATION_STATUS_PASSED:
		label = passedLabel(response, scan, skipped)
	}
	parts := []string{response.GetScenario(), label}
	if n := counts.GetErrors(); n > 0 {
		parts = append(parts, plural(n, "error", "errors"))
	}
	if n := counts.GetWarnings(); n > 0 {
		parts = append(parts, plural(n, "warning", "warnings"))
	}
	if skipped > 0 && response.GetStatus() != sv.ValidationStatus_VALIDATION_STATUS_SKIPPED {
		parts = append(parts, fmt.Sprintf("%d skipped", skipped))
	}
	return strings.Join(parts, " · ")
}

// An upstream pass describes release policy. Only consistent evidence
// across the native scan and every presented check earns an all-clear.
func passedLabel(response *sv.ValidateScenarioResponse, scan *validation.BrandingScanResponse, skipped int32) string {
	counts := scan.GetSummary()
	if len(scan.GetFindings()) > 0 || len(response.GetAssessment().GetFindings()) > 0 || counts.GetTotalFindings() > 0 || counts.GetErrors() > 0 || counts.GetWarnings() > 0 {
		return "Review needed"
	}
	if skipped > 0 || scan.GetStatus() == "partial" {
		return "Partial check"
	}
	if scan.GetStatus() == "passed" && allClear(response.GetAssessment().GetPresentation()) {
		return "All checks clear"
	}
	return "Incomplete evidence"
}

func allClear(p *commonv1.PhasePresentation) bool {
	if p.GetContractVersion() != "v1" || !p.GetClean() || len(p.GetCapabilities()) == 0 {
		return false
	}
	for _, check := range p.GetCapabilities() {
		if !check.GetClean() || check.GetUnknownCount() != 0 {
			return false
		}
	}
	return true
}

func brandingDetail(response *sv.ValidateScenarioResponse) (*validation.BrandingScanResponse, string) {
	detail := response.GetNativeDetail()
	if detail == nil {
		return nil, "Branding details unavailable. The provider returned no scan."
	}
	var scan validation.BrandingScanResponse
	if err := detail.UnmarshalTo(&scan); err != nil {
		return nil, "Branding details unavailable: " + err.Error()
	}
	if scan.Scenario != response.GetScenario() {
		return nil, "Branding details refer to a different app. Refresh the scan before making changes."
	}
	return &scan, ""
}

func findings(scan *validation.BrandingScanResponse, path string) (rows, hints []string) {
	for _, f := range scan.Findings {
		row := fmt.Sprintf("[%s] %s %s", f.GetSeverity(), f.GetTitle(), f.GetDescription())
		if path := f.GetFilePath(); path != "" {
			row += " (" + path + ")"
		}
		if fix := f.GetRecommendedRemediation(); fix != "" {
			row += " — " + fix
		}
		rows = append(rows, row)
		if f.GetAutofixAvailable() {
			hints = append(hints, command("fix", scan.Scenario, path, f.GetRuleId()))
		}
	}
	return rows, hints
}

// presentationReport is intentionally a shallow adapter. It displays the
// provider-owned projection in its supplied capability order and never derives
// a phase story from the assessment when presentation is absent or historical.
func presentationReport(p *commonv1.PhasePresentation, findings []*validation.BrandingFinding) (string, []string) {
	if p == nil {
		return "presentation: unavailable (provider returned no PhasePresentation)", []string{"Raw assessment and provider-native detail remain available."}
	}
	if p.GetContractVersion() != "v1" {
		return fmt.Sprintf("presentation: historical or unsupported contract %q", p.GetContractVersion()), []string{"Raw assessment and provider-native detail remain available; no phase story was synthesized."}
	}
	total := len(p.GetCapabilities())
	if int(p.GetUnknownCount()) > total {
		return "Incomplete coverage", []string{"The provider reported more skipped checks than questions. Recheck the app."}
	}
	checked := total - int(p.GetUnknownCount())
	clear := 0
	lines := make([]string, 0, len(p.GetCapabilities()))
	for _, capability := range p.GetCapabilities() {
		if capability.GetClean() && capability.GetUnknownCount() == 0 {
			clear++
		}
		// Native findings already explain this question and how to fix it.
		if capability == nil || slices.ContainsFunc(findings, func(f *validation.BrandingFinding) bool { return f.GetRuleId() == capability.GetId() }) {
			continue
		}
		lines = append(lines, capabilityLine(capability))
	}
	if len(p.GetCapabilities()) == 0 {
		lines = append(lines, "No capability detail was supplied by the provider.")
	}
	return fmt.Sprintf("%d of %d checked · %d clear", checked, total, clear), lines
}

func capabilityLine(capability *commonv1.PhaseCapabilityPresentation) string {
	label := cmp.Or(capability.GetLabel(), capability.GetId())
	current := cmp.Or(capability.GetCurrentLevelLabel(), capability.GetCurrentLevel())
	line := fmt.Sprintf("%s: %s", label, current)
	detail := strings.TrimSpace(capability.GetCurrentSummary())
	if detail != "" {
		line += " — " + detail
	}
	if next := strings.TrimSpace(capability.GetNextUnlock()); capability.GetUnknownCount() > 0 && next != "" && next != detail {
		line += " · " + next
	}
	return line
}
