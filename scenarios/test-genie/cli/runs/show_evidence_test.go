package runs

import (
	"strings"
	"testing"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	runspb "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs"
)

func TestShowRunPreservesEvidenceWithBoundedSuiteRows(t *testing.T) {
	phase := &runspb.PhaseInfo{Name: "example", Status: "passed",
		FindingsSummary: &runspb.PhaseFindingsSummary{Warnings: 3, Total: 3},
		PhasePresentation: &commonv1.PhasePresentation{UnknownCount: 2, Capabilities: []*commonv1.PhaseCapabilityPresentation{
			{Id: "route", Findings: []*commonv1.PhasePresentationFinding{{Message: "Missing route", Remediation: "Register the route.", Count: 3}}},
		}},
	}
	msg := &runspb.GetRunResponse{Run: &runspb.RunInfo{Phases: []*runspb.PhaseInfo{phase}}}
	got := strings.Join(getRunReport(nil, msg).Results, "\n")
	for _, want := range []string{"passed · 3 warnings · 2 unknown", "focus: Missing route", "next: Register the route."} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	msg.Run.Phases = append(msg.Run.Phases, &runspb.PhaseInfo{Name: "clean", Status: "passed"})
	got = strings.Join(getRunReport(nil, msg).Results, "\n")
	if got != "phase example        passed · 3 warnings · 2 unknown\nphase clean          passed" {
		t.Fatalf("expected one concise row per phase, got %q", got)
	}
}
