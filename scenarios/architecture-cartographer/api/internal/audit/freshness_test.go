package audit_test

import (
	"context"
	"errors"
	"testing"

	"architecture-cartographer/internal/audit"
	conflictsmocks "architecture-cartographer/internal/conflicts/mocks"
	"architecture-cartographer/internal/domains"
	domainsmocks "architecture-cartographer/internal/domains/mocks"
	"architecture-cartographer/internal/graph"
	graphmocks "architecture-cartographer/internal/graph/mocks"
)

type graphWithMetadataFailure struct {
	*graphmocks.FakeService
	err error
}

func (g graphWithMetadataFailure) LatestSnapshotMeta(context.Context, string) (graph.GraphSnapshotMeta, error) {
	return graph.GraphSnapshotMeta{}, g.err
}

func TestRun_ReportsSnapshotFreshness(t *testing.T) {
	// These inputs model the graph owner's reported cache state and prior
	// snapshots. The expected labels are the audit report contract consumed by
	// the CLI, so keep them independent of the production constants.
	cases := []struct {
		name      string
		snapshots []graph.GraphSnapshot
		fromCache bool
		metaErr   error
		want      string
	}{
		{name: "cache hit", snapshots: []graph.GraphSnapshot{{ID: "old", Scenario: "demo", ContentHash: "h1"}}, fromCache: true, want: "cached"},
		{name: "prior snapshot re-extracted", snapshots: []graph.GraphSnapshot{{ID: "old", Scenario: "demo", ContentHash: "h1"}}, want: "re-extracted"},
		{name: "no prior snapshot", want: "fresh"},
		// An empty API value maps to the proto unspecified enum and CLI label.
		{name: "prior metadata unavailable", snapshots: []graph.GraphSnapshot{{ID: "old", Scenario: "demo", ContentHash: "h1"}}, metaErr: errors.New("metadata store unavailable"), want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := &graphmocks.FakeService{Snapshots: tc.snapshots, FromCache: tc.fromCache}
			var graphService graph.Service = g
			if tc.metaErr != nil {
				graphService = graphWithMetadataFailure{FakeService: g, err: tc.metaErr}
			}
			d := &domainsmocks.FakeService{Map: domains.DerivedDomainMap{
				Authority:           domains.SourceAPIFolders,
				AuthorityConfidence: "low",
			}}
			svc := newAuditServiceForTest(graphService, d, &conflictsmocks.FakeService{}, nil)
			rep := runAudit(t, svc, audit.RunInput{Scenario: "demo"})
			if rep.Outcome == audit.OutcomeToolError {
				t.Fatalf("Run outcome = %q, want audit to continue with freshness evidence", rep.Outcome)
			}
			if string(rep.SnapshotFreshness) != tc.want {
				t.Fatalf("freshness = %q, want %q", rep.SnapshotFreshness, tc.want)
			}
		})
	}
}
