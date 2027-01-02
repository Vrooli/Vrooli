package capacity

import (
	"testing"
	"time"
)

func idleClaim(id string, priority int, amount int64, idleFor time.Duration, now time.Time) CapacityClaim {
	last := now.Add(-idleFor)
	return CapacityClaim{
		ClaimID: id, OwnerID: id, ResourceKind: ResourceKindVRAM, GPUIndex: gpu(0),
		AmountBytes: amount, Status: StatusGranted, Priority: priority,
		ActivityState: ActivityIdle, LastActiveAt: &last,
	}
}

func TestEscalationProtectedAndActiveNeverTouched(t *testing.T) {
	now := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)
	pol := DefaultPolicy()

	protectedLast := now.Add(-1 * time.Hour)
	activeLast := now.Add(-1 * time.Hour)
	candidates := []CapacityClaim{
		{ClaimID: "prot", OwnerID: "prot", ResourceKind: ResourceKindVRAM, GPUIndex: gpu(0), AmountBytes: 8 * gib, Status: StatusGranted, Priority: PriorityBatch, ActivityState: ActivityIdle, Protected: true, LastActiveAt: &protectedLast},
		{ClaimID: "act", OwnerID: "act", ResourceKind: ResourceKindVRAM, GPUIndex: gpu(0), AmountBytes: 8 * gib, Status: StatusGranted, Priority: PriorityBatch, ActivityState: ActivityActive, LastActiveAt: &activeLast},
	}
	plan := PlanEscalation(PriorityInteractive, 6*gib, candidates, pol, now)
	if len(plan.Actions) != 0 {
		t.Fatalf("protected/active claims must never be reclaimed; got %+v", plan.Actions)
	}
	if plan.Satisfied {
		t.Error("plan should not be satisfied when nothing is eligible")
	}
}

func TestEscalationAgeAloneDoesNotReclaim(t *testing.T) {
	now := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)
	pol := DefaultPolicy()
	// Very old, but currently ACTIVE -> never eligible.
	last := now.Add(-5 * time.Hour)
	c := CapacityClaim{ClaimID: "old", OwnerID: "old", ResourceKind: ResourceKindVRAM, GPUIndex: gpu(0), AmountBytes: 8 * gib, Status: StatusGranted, Priority: PriorityBatch, ActivityState: ActivityActive, LastActiveAt: &last}
	plan := PlanEscalation(PriorityInteractive, 6*gib, []CapacityClaim{c}, pol, now)
	if len(plan.Actions) != 0 {
		t.Fatalf("age alone must not reclaim an active claim; got %+v", plan.Actions)
	}
}

func TestEscalationWithinIdleGraceNotEligible(t *testing.T) {
	now := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)
	pol := DefaultPolicy() // 60s grace
	c := idleClaim("fresh", PriorityBatch, 8*gib, 5*time.Second, now)
	plan := PlanEscalation(PriorityInteractive, 6*gib, []CapacityClaim{c}, pol, now)
	if len(plan.Actions) != 0 {
		t.Fatalf("claim within idle grace must not be reclaimed; got %+v", plan.Actions)
	}
}

func TestEscalationDegradesToTheHighestRungThatFrees(t *testing.T) {
	now := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)
	pol := DefaultPolicy()
	c := idleClaim("whisper", PriorityService, 7*gib, 10*time.Minute, now)
	c.DegradeProfile = &DegradeProfile{Steps: []DegradeStep{
		{Label: "large-v3", AmountBytes: 7 * gib},
		{Label: "medium", AmountBytes: 2 * gib},
		{Label: "small", AmountBytes: 1 * gib},
	}}
	// Need 3 GiB; degrading large-v3->medium frees 5 GiB.
	plan := PlanEscalation(PriorityInteractive, 3*gib, []CapacityClaim{c}, pol, now)
	if len(plan.Actions) != 1 {
		t.Fatalf("want one action; got %+v", plan.Actions)
	}
	a := plan.Actions[0]
	if a.Action != ActionRequestDegrade {
		t.Errorf("action = %q, want request-degrade", a.Action)
	}
	if a.ToStep != "medium" {
		t.Errorf("to_step = %q, want medium (highest rung that frees enough)", a.ToStep)
	}
	if !plan.Satisfied {
		t.Error("plan should be satisfied by the degrade")
	}
}

// A claim with no lower rung gives nothing back: it is reported, never stopped.
func TestEscalationClaimWithoutLowerRungIsOnlyReported(t *testing.T) {
	now := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)
	c := idleClaim("blob", PriorityBatch, 8*gib, 10*time.Minute, now)
	plan := PlanEscalation(PriorityInteractive, 6*gib, []CapacityClaim{c}, DefaultPolicy(), now)
	if len(plan.Actions) != 1 || plan.Actions[0].Action != ActionWarn || plan.FreedBytes != 0 {
		t.Fatalf("want one warn that frees nothing; got %+v", plan)
	}
	if plan.Satisfied {
		t.Error("a claim with no lower rung cannot satisfy the deficit")
	}
}

func TestEscalationReclaimsLowestPriorityFirst(t *testing.T) {
	now := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)
	pol := DefaultPolicy()
	ladder := &DegradeProfile{Steps: []DegradeStep{{Label: "full", AmountBytes: 4 * gib}, {Label: "small", AmountBytes: gib / 2}}}
	batch := idleClaim("batch", PriorityBatch, 4*gib, 10*time.Minute, now)
	batch.DegradeProfile = ladder
	service := idleClaim("service", PriorityService, 4*gib, 10*time.Minute, now)
	service.DegradeProfile = ladder
	// Need only 3 GiB; should reclaim the batch (lowest priority) and stop.
	plan := PlanEscalation(PriorityInteractive, 3*gib, []CapacityClaim{service, batch}, pol, now)
	if len(plan.Actions) != 1 || plan.Actions[0].OwnerID != "batch" {
		t.Fatalf("want only the batch reclaimed first; got %+v", plan.Actions)
	}
}
