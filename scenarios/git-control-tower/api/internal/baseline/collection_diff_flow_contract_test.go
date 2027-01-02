package baseline

import (
	"errors"
	"testing"
	"time"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

// These bounded replays exercise the pure lifecycle/projection owners used by
// collection_service.go. They intentionally avoid Service, storage, Git, and
// Test Genie adapters: those systems do not own this projection contract.
func TestCollectionDiffLifecyclePureOwnerReplay(t *testing.T) {
	childCases := []struct {
		name  string
		input collectionDiffStartOutcome
		want  CollectionDiffChildLifecycle
	}{
		{"dispatch_claim_without_run", collectionDiffStartOutcome{status: "pending"}, CollectionDiffChildDispatching},
		{"run_id_attached", collectionDiffStartOutcome{status: "pending", runID: "run-1"}, CollectionDiffChildAwaiting},
		{"dispatch_retries_exhausted", collectionDiffStartOutcome{status: "failed"}, CollectionDiffChildFailed},
	}
	for _, tc := range childCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := collectionDiffChildLifecycle(tc.input); got != tc.want {
				t.Fatalf("child lifecycle = %q, want %q", got, tc.want)
			}
		})
	}

	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	operationCases := []struct {
		name          string
		members       []CollectionDiffMember
		children      []*commonv1.OperationStanding
		wantAggregate string
		wantStanding  string
	}{
		{"empty operation", nil, nil, "preparing", "preparing"},
		{"unassigned child dispatch", []CollectionDiffMember{{Status: "pending", Lifecycle: CollectionDiffChildDispatching}}, nil, "executing", "dispatching"},
		{"run-backed child awaiting", []CollectionDiffMember{{Status: "pending", RunID: "run-1", Lifecycle: CollectionDiffChildAwaiting}}, []*commonv1.OperationStanding{{Lifecycle: "running"}}, "executing", "executing"},
		{"run-backed child is reconciling", []CollectionDiffMember{{Status: "pending", RunID: "run-1", Lifecycle: CollectionDiffChildReconciling}}, []*commonv1.OperationStanding{{Lifecycle: "terminal"}}, "executing", "finalizing"},
		{"one terminal sibling cannot close active aggregate", []CollectionDiffMember{{Status: "ready", Lifecycle: CollectionDiffChildPassed}, {Status: "pending", RunID: "run-2", Lifecycle: CollectionDiffChildAwaiting}}, []*commonv1.OperationStanding{{Lifecycle: "running"}}, "executing", "executing"},
		{"all terminal children", []CollectionDiffMember{{Status: "ready", Lifecycle: CollectionDiffChildPassed}, {Status: "failed", Lifecycle: CollectionDiffChildFailed}}, nil, "terminal", "terminal"},
	}
	for _, tc := range operationCases {
		t.Run(tc.name, func(t *testing.T) {
			op := CollectionDiffOperation{Members: tc.members, CreatedAt: now, LastProgressAt: now}
			if got := collectionDiffLifecycle(op); got != tc.wantAggregate {
				t.Fatalf("aggregate lifecycle = %q, want %q", got, tc.wantAggregate)
			}
			op.Lifecycle = collectionDiffLifecycle(op)
			if got := collectionDiffStandingLifecycle(op, tc.children); got != tc.wantStanding {
				t.Fatalf("standing lifecycle = %q, want %q", got, tc.wantStanding)
			}
		})
	}
}

func TestCollectionDiffDispatchFailurePureOwnerReplay(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name         string
		attempts     int
		wantStatus   string
		wantAttempts int
		wantLease    bool
	}{
		{"first transient start failure remains dispatchable", 0, "pending", 1, true},
		{"last bounded attempt terminalizes child", maxCollectionDiffDispatchAttempts - 1, "failed", maxCollectionDiffDispatchAttempts, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyCollectionDiffStartFailure(collectionDiffStartOutcome{
				status: "pending", attempts: tc.attempts,
			}, errors.New("synthetic start failure"), now)
			if got.status != tc.wantStatus || got.attempts != tc.wantAttempts || got.lease.IsZero() == tc.wantLease {
				t.Fatalf("classified start failure = %+v", got)
			}
			wantLifecycle := CollectionDiffChildDispatching
			if tc.wantStatus == "failed" {
				wantLifecycle = CollectionDiffChildFailed
			}
			if lifecycle := collectionDiffChildLifecycle(got); lifecycle != wantLifecycle {
				t.Fatalf("child lifecycle = %q, want %q", lifecycle, wantLifecycle)
			}
		})
	}
}

func TestCollectionDiffAggregatePureOwnerReplay(t *testing.T) {
	readyCollection := CollectionManifest{Name: "suite", Branch: "main", Members: []CollectionMember{
		{Scenario: "alpha", BaselineName: "alpha", Required: true, Status: CollectionMemberReady, RunID: "base-a"},
		{Scenario: "beta", BaselineName: "beta", Required: true, Status: CollectionMemberReady, RunID: "base-b"},
		{Scenario: "advisory", BaselineName: "advisory", Required: false, Status: CollectionMemberFailed},
	}}
	cases := []struct {
		name     string
		coverage []CollectionMemberStatus
		members  []CollectionDiffMember
		want     CollectionDiffVerdict
	}{
		{"required capture still pending", []CollectionMemberStatus{CollectionMemberPending, CollectionMemberReady}, nil, CollectionDiffNotReady},
		{"required capture failed", []CollectionMemberStatus{CollectionMemberFailed, CollectionMemberReady}, nil, CollectionDiffNotComparable},
		{"all required comparisons clean; advisory failure ignored", nil, []CollectionDiffMember{{Scenario: "alpha", Required: true, Status: "ready", Verdict: VerdictClean}, {Scenario: "beta", Required: true, Status: "ready", Verdict: VerdictPreexisting}, {Scenario: "advisory", Required: false, Status: "failed"}}, CollectionDiffClean},
		{"required comparison pending", nil, []CollectionDiffMember{{Scenario: "alpha", Required: true, Status: "pending"}, {Scenario: "beta", Required: true, Status: "ready", Verdict: VerdictClean}}, CollectionDiffNotReady},
		{"regression wins over pending sibling", nil, []CollectionDiffMember{{Scenario: "alpha", Required: true, Status: "pending"}, {Scenario: "beta", Required: true, Status: "ready", Verdict: VerdictRegression}}, CollectionDiffRegression},
		{"required comparison unavailable", nil, []CollectionDiffMember{{Scenario: "alpha", Required: true, Status: "failed"}, {Scenario: "beta", Required: true, Status: "ready", Verdict: VerdictClean}}, CollectionDiffNotComparable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			collection := readyCollection
			collection.Members = append([]CollectionMember(nil), readyCollection.Members...)
			if tc.coverage != nil {
				for i, status := range tc.coverage {
					collection.Members[i].Status = status
					if status != CollectionMemberReady {
						collection.Members[i].RunID = ""
					}
				}
			}
			got := AggregateCollectionDiff(collection, tc.members)
			if got.Verdict != tc.want {
				t.Fatalf("aggregate verdict = %q, want %q (coverage=%+v)", got.Verdict, tc.want, got.Coverage)
			}
		})
	}
}
