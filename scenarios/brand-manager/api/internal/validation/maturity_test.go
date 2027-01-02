package validation

import (
	"testing"

	"brand-manager/internal/catalog"

	"github.com/vrooli/maturity-go/assessment"
)

// scenarioDir is brand-manager's root relative to this test package
// (api/internal/validation → api → brand-manager).
const scenarioDir = "../../.."

// TestEveryRuleHasMaturityMapping is the anti-drift guard between the rule
// registry and .vrooli/test-genie.json: every rule the scan can emit MUST have an
// explicit entry that blocks the checked level for that same capability.
func TestEveryRuleHasMaturityMapping(t *testing.T) {
	spec, err := assessment.LoadSpecFromScenario(scenarioDir)
	if err != nil {
		t.Fatalf("load maturity spec: %v", err)
	}
	for _, s := range catalog.Questions() {
		mapping, ok := spec.Findings[s.ID]
		if !ok {
			t.Fatalf("rule %q has no entry in .vrooli/test-genie.json findings", s.ID)
		}
		if mapping.CapabilityID != s.ID || mapping.LocalLevelImpact != "L2" {
			t.Fatalf("rule %q should block its own checked level, got %+v", s.ID, mapping)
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
	got, err := BuildMaturityAssessment(&ScanResult{Scenario: "brand-manager", Findings: findings}, *spec)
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

func TestSkippedChecksExplainBothTheReasonAndTheNextAction(t *testing.T) {
	spec, err := assessment.LoadSpecFromScenario(scenarioDir)
	if err != nil {
		t.Fatal(err)
	}
	scan := &ScanResult{Scenario: "books", Skipped: map[string]string{}}
	for _, q := range catalog.Questions() {
		scan.Skipped[q.ID] = "Input unavailable"
	}
	got, err := BuildMaturityAssessment(scan, *spec)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range got.Capabilities {
		if c.CurrentLevel != "L0" || c.CurrentSummary != "Input unavailable" || c.NextUnlock == "" || c.NextUnlock == c.CurrentSummary || c.Clean {
			t.Errorf("missing skip reason or recovery for %s: %+v", c.Id, c)
		}
	}
	if len(got.Findings) != 0 {
		t.Fatal("a skipped check created a repair task")
	}
}
