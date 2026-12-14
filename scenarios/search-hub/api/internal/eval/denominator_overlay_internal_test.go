package eval

import (
	"context"
	"testing"
	"time"

	evalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/eval"
	"google.golang.org/protobuf/proto"
)

type fixedSnapshotReader struct {
	snapshot *evalv1.FixedDenominatorSnapshot
}

func (r fixedSnapshotReader) GetFixedDenominator(context.Context, string) (*evalv1.FixedDenominatorSnapshot, error) {
	return r.snapshot, nil
}

func TestPrepareEvaluationSuiteDoesNotMutateLiveCases(t *testing.T) {
	live := &evalv1.EvalSuite{
		SuiteId:    "suite",
		ProviderId: "provider",
		Cases: []*evalv1.EvalCase{
			{CaseId: "reviewed", Query: "reviewed query", ExpectIds: []string{"doc-reviewed"}},
			{CaseId: "new", Query: "new query", ExpectIds: []string{"doc-new"}, Tags: []string{"owner-tag"}},
		},
	}
	snapshot, err := NewFixedDenominatorSnapshot(
		&evalv1.EvalSuite{SuiteId: live.GetSuiteId(), ProviderId: live.GetProviderId(), Cases: live.GetCases()[:1]},
		"independent-reviewer", "https://evidence.example/review/suite", time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC),
	)
	if err != nil {
		t.Fatal(err)
	}
	before := proto.Clone(live).(*evalv1.EvalSuite)

	prepared, _, err := prepareEvaluationSuite(context.Background(), live, fixedSnapshotReader{snapshot: snapshot})
	if err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(live, before) {
		t.Fatalf("preparing an evaluation mutated the caller-owned suite:\n before: %v\n after:  %v", before, live)
	}
	if got := prepared.GetCases()[1]; got.GetStatus() != "candidate" || got.GetTags()[0] != "owner-tag" || got.GetTags()[1] != "fixed-denominator-pending-review" {
		t.Fatalf("new positive case was not marked pending review in the prepared copy: %v", got)
	}
}
