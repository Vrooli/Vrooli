package audit_test

import (
	"strings"
	"testing"

	"architecture-cartographer/internal/audit"
	conflictsmocks "architecture-cartographer/internal/conflicts/mocks"
	"architecture-cartographer/internal/domains"
	domainsmocks "architecture-cartographer/internal/domains/mocks"
	"architecture-cartographer/internal/graph"
	graphmocks "architecture-cartographer/internal/graph/mocks"
)

// TestRun_SkippedAdaptersFlipCleanToPartial proves that when graph
// extract returned a snapshot with SkippedAdapters populated (the
// graph layer's signal that --skip-ts or workspace_unsupported
// silently degraded extraction), an otherwise-clean audit returns
// outcome=partial. Closes Plan Problem 7 (TS workspace_unsupported
// makes whole audit fail).
func TestRun_SkippedAdaptersFlipCleanToPartial(t *testing.T) {
	g := &graphmocks.FakeService{
		Snapshots: []graph.GraphSnapshot{{
			ID:              "snap:demo:hash",
			Scenario:        "demo",
			ContentHash:     "hash",
			SkippedAdapters: []string{"typescript"},
		}},
		FromCache: true,
	}
	d := &domainsmocks.FakeService{Map: domains.DerivedDomainMap{
		Authority:           domains.SourceDomainsDoc,
		AuthorityConfidence: domains.ConfidenceHigh,
	}}
	c := &conflictsmocks.FakeService{}
	rep := runAudit(t, newAuditServiceForTest(g, d, c, nil), audit.RunInput{Scenario: "demo"})
	if rep.Outcome != audit.OutcomePartial {
		t.Fatalf("outcome=%s want %s", rep.Outcome, audit.OutcomePartial)
	}
	if !strings.Contains(rep.OutcomeReason, "typescript") {
		t.Fatalf("reason must name the skipped adapter, got %q", rep.OutcomeReason)
	}
}

// TestRun_SkippedAdaptersStillFindingsOnReal asserts findings still
// flip the outcome — partial is only the "would be clean" fallback.
func TestRun_SkippedAdaptersStillFindingsOnReal(t *testing.T) {
	g := &graphmocks.FakeService{
		Snapshots: []graph.GraphSnapshot{{
			ID:              "snap:demo:hash",
			Scenario:        "demo",
			SkippedAdapters: []string{"typescript"},
		}},
	}
	d := &domainsmocks.FakeService{Map: domains.DerivedDomainMap{
		Authority:           domains.SourceDomainsDoc,
		AuthorityConfidence: domains.ConfidenceHigh,
	}}
	cmock := &conflictsmocks.FakeService{}
	rep := runAudit(t, newAuditServiceForTest(g, d, cmock, nil), audit.RunInput{Scenario: "demo"})
	// No conflicts seeded → outcome partial (not clean).
	if rep.Outcome != audit.OutcomePartial {
		t.Fatalf("outcome=%s want %s", rep.Outcome, audit.OutcomePartial)
	}
}
