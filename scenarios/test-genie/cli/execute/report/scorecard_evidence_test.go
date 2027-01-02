package report

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	execTypes "test-genie/cli/internal/execute"
)

func TestScorecardPersistsWarningsAndUnknownsWithoutObservations(t *testing.T) {
	st := nonMaxStanding()
	st.FocusCapabilityId = "arch"
	st.UnknownCount = 2
	st.Capabilities = []*commonv1.PhaseCapabilityPresentation{
		{Id: "docs", Label: "Docs", UnknownCount: 1},
		{Id: "detail", Label: "Details", UnknownCount: 1},
		{Id: "arch", BlockingFindingCodes: st.BlockingFindingCodes, Findings: []*commonv1.PhasePresentationFinding{
			{Code: "advice", Message: "Advice only", Count: 2},
			{Code: "arch.primitive_unverified", Message: "Missing\nprimitive", Locations: []string{"commands.go"}, Remediation: "Register the command.", Count: 1},
		}},
	}
	phase := execTypes.Phase{Name: "contracts", Status: "passed", PhasePresentation: st,
		FindingsSummary: &execTypes.FindingsSummary{Warnings: 3, Total: 3}}
	var buf bytes.Buffer
	pr := New(&buf, "example", "", nil, nil, false, nil, nil)
	pr.PrintResultsView(execTypes.RunStandingView{Success: true, Verdict: "PASS", Phases: []execTypes.Phase{phase}})
	out := buf.String()
	for _, want := range []string{"3 warnings · 2 unknown [Docs, Details]", "focus: Missing primitive [commands.go]", "next: Register the command.", "passed", "Review"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q\n%s", want, out)
		}
	}
	for _, wrong := range []string{"6 warnings", "4 unknown", "3 findings", "Advice only", "working correctly", "✅ phase-contracts", "✅ [1/1] CONTRACTS", "(1 tests)", "arch.primitive_unverified (+1 more)"} {
		if strings.Contains(out, wrong) {
			t.Errorf("unexpected %q\n%s", wrong, out)
		}
	}
}

func TestScorecardKeepsPartialEvidenceAtCeiling(t *testing.T) {
	st := &commonv1.PhasePresentation{AtMaximum: true, CurrentLevel: "L3", Capabilities: []*commonv1.PhaseCapabilityPresentation{
		{Id: "auth", Label: "Login", UnknownCount: 1, CurrentSummary: "No session available"},
	}}
	for _, status := range []string{"passed", "failed", "skipped"} {
		out := renderStanding(t, execTypes.Phase{Name: "example", Status: status, PhasePresentation: st})
		if !strings.Contains(out, "1 unknown [Login]") || !strings.Contains(out, "No session available") || strings.Contains(out, "maximum maturity") {
			t.Errorf("lost unknowns on %s\n%s", status, out)
		}
	}
}

func TestScorecardFallsBackToCapabilityCountsAndBoundsEvidence(t *testing.T) {
	st := &commonv1.PhasePresentation{Capabilities: []*commonv1.PhaseCapabilityPresentation{
		{Id: "checks", Findings: []*commonv1.PhasePresentationFinding{{Count: 7, Message: strings.Repeat("é", 300)}}},
		{Label: "One", UnknownCount: 1}, {Label: "Two", UnknownCount: 1}, {Label: "Three", UnknownCount: 1},
	}}
	got := ScorecardEvidence(execTypes.Phase{PhasePresentation: st})
	if got.Summary != "7 findings · 3 unknown [One, Two (+1 more)]" || !utf8.ValidString(got.Focus) || utf8.RuneCountInString(got.Focus) > 120 {
		t.Errorf("unexpected compact evidence: %+v", got)
	}
}

func TestScorecardSummaryWithoutPresentation(t *testing.T) {
	out := renderStanding(t, execTypes.Phase{Name: "example", Status: "failed", FindingsSummary: &execTypes.FindingsSummary{
		Blockers: 1, Errors: 2, Warnings: 1, Total: 4,
	}})
	if strings.Contains(out, "standing:") || !strings.Contains(out, "evidence: 1 blocker · 2 errors · 1 warning") {
		t.Fatalf("expected only a severity tally\n%s", out)
	}
}
