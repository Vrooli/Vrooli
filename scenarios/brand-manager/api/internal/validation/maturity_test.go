package validation

import (
	"testing"

	"github.com/vrooli/maturity-go/assessment"
)

// scenarioDir is brand-manager's root relative to this test package
// (api/internal/validation → api → brand-manager).
const scenarioDir = "../../.."

// TestEveryRuleHasMaturityMapping is the anti-drift guard between the rule
// registry and .vrooli/test-genie.json: every rule the scan can emit MUST have an
// explicit findings entry, or it would silently fall back to the L1 mapping and
// mis-rank every scenario that trips it.
func TestEveryRuleHasMaturityMapping(t *testing.T) {
	spec, err := assessment.LoadSpecFromScenario(scenarioDir)
	if err != nil {
		t.Fatalf("load maturity spec: %v", err)
	}
	for _, s := range questions {
		mapping, ok := spec.Findings[s.id]
		if !ok {
			t.Fatalf("rule %q has no entry in .vrooli/test-genie.json findings", s.id)
		}
		if mapping.CapabilityID == "" {
			t.Fatalf("rule %q has no capability_id in .vrooli/test-genie.json findings", s.id)
		}
	}
	if len(spec.Capabilities) != 5 {
		t.Fatalf("capabilities = %d, want 5", len(spec.Capabilities))
	}
	if spec.Fallback.CapabilityID == "" {
		t.Fatal("fallback must declare capability_id")
	}
}

// TestMaturityAssessmentBuildsForBrandManager confirms the spec + a representative
// finding set produce a valid assessment without error (the served path).
func TestMaturityAssessmentBuildsForBrandManager(t *testing.T) {
	spec, err := assessment.LoadSpecFromScenario(scenarioDir)
	if err != nil {
		t.Fatalf("load spec: %v", err)
	}
	findings := []Finding{
		{RuleID: "link", Severity: SeverityWarning, Title: "og", AutofixAvailable: true},
		{RuleID: "name", Severity: SeverityError, Title: "name"},
	}
	got, err := BuildMaturityAssessment("brand-manager", findings, *spec)
	if err != nil {
		t.Fatalf("BuildMaturityAssessment: %v", err)
	}
	if got == nil || got.GetLocal() == nil {
		t.Fatal("expected a populated maturity assessment")
	}
	if len(got.GetCapabilities()) != 5 {
		t.Fatalf("capabilities = %d, want 5", len(got.GetCapabilities()))
	}
	if got.GetFindings()[0].GetMaturity().GetCapabilityId() != "link" {
		t.Fatalf("link capability = %q, want link", got.GetFindings()[0].GetMaturity().GetCapabilityId())
	}
	if got.GetFindings()[1].GetMaturity().GetCapabilityId() != "name" {
		t.Fatalf("name capability = %q, want name", got.GetFindings()[1].GetMaturity().GetCapabilityId())
	}
	if got.GetHighestPriorityCapability().GetCapabilityId() == "" {
		t.Fatalf("highest priority must identify a capability: %#v", got.GetHighestPriorityCapability())
	}
}
