package runs

import (
	"maps"
	"testing"
	"time"

	"data-backup-manager/internal/capacity"
	"data-backup-manager/internal/preflight"
)

// The redundancy policy that used to live here (degraded writes only when a
// different device held another verified copy) is gone. Copy count never gates
// a write: the write gate proves writability with a bounded probe, and coverage
// reports how many devices hold a copy. These tests cover what preflight still
// owns — capacity inputs.

func TestBuildPreflightPlanUsesMeasuredIncrementAndRetentionCount(t *testing.T) {
	plan := PlanForRun{
		ID: "plan", TargetIDs: []string{"t1"}, DestinationIDs: []string{"d1"},
		KeepLatest: 2, KeepHourly: 24, KeepDaily: 7, KeepWeekly: 4, KeepMonthly: 6, KeepAnnual: 2,
	}
	got := buildPreflightPlan(plan, 2<<30, true, []TargetDestinationStatus{{
		TargetID: "t1", DestinationID: "d1", LastSuccessAt: time.Now(),
	}})
	if got.MeasuredIncrementalBytes != 2<<30 {
		t.Fatalf("measured increment = %d, want the last physical growth", got.MeasuredIncrementalBytes)
	}
	if got.RetainedSnapshots != 45 {
		t.Fatalf("retained snapshots = %d, want the GFS snapshot count", got.RetainedSnapshots)
	}
	if !got.Copied[preflight.Copy{TargetID: "t1", DestinationID: "d1"}] {
		t.Fatal("t1 succeeded on d1 and must count as copied there")
	}
	if got.CapacityPolicy != capacity.PolicyAdvisory {
		t.Fatalf("policy = %q, want advisory", got.CapacityPolicy)
	}
	if !got.AllowWriteProbe {
		t.Fatal("run preflight should opt into the bounded write probe")
	}
}

func TestBuildPreflightPlanKeepsEachPairApart(t *testing.T) {
	plan := PlanForRun{ID: "plan", TargetIDs: []string{"t1", "t2"}, DestinationIDs: []string{"d1"}}
	got := buildPreflightPlan(plan, 0, false, []TargetDestinationStatus{
		{TargetID: "t1", DestinationID: "d1", LastSuccessAt: time.Now()},
		{TargetID: "t2", DestinationID: "d1"},
	})
	want := map[preflight.Copy]bool{{TargetID: "t1", DestinationID: "d1"}: true}
	if !maps.Equal(got.Copied, want) {
		t.Fatalf("copied = %v, want only t1 on d1: t2 was tried and never succeeded", got.Copied)
	}
}

func TestBuildPreflightPlanDoesNotInventHistory(t *testing.T) {
	got := buildPreflightPlan(PlanForRun{ID: "plan", TargetIDs: []string{"t1"}, DestinationIDs: []string{"d1"}}, 0, false, nil)
	if got.MeasuredIncrementalBytes != 0 {
		t.Fatalf("measured increment = %d, want zero without history", got.MeasuredIncrementalBytes)
	}
	if len(got.Copied) != 0 {
		t.Fatalf("copied = %v, want nothing without a success", got.Copied)
	}
}
