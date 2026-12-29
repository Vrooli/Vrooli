//nolint:goconst // test data deliberately reuses stable capacity fixtures.
package capacity

import (
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
)

const gib = int64(1) << 30

// snapshotWith builds a single-GPU snapshot with the given total/used VRAM.
func snapshotWith(totalGiB, usedGiB int64) hostinventory.Snapshot {
	return hostinventory.Snapshot{
		GPUs: []hostinventory.GPU{{
			Index:           0,
			Name:            "Test GPU",
			Source:          "nvidia-smi",
			VRAMBytes:       uint64(totalGiB * gib),
			VRAMUsedBytes:   uint64(usedGiB * gib),
			VRAMTotalStatus: "measured", VRAMUsedStatus: "measured",
		}},
	}
}

func vramReq(preferredGiB, floorGiB int64, priority int) CapacityRequest {
	return CapacityRequest{
		OwnerKind:      OwnerKindScenario,
		OwnerID:        "image-tools",
		ResourceKind:   ResourceKindVRAM,
		GPUIndex:       gpu(0),
		PreferredBytes: preferredGiB * gib,
		FloorBytes:     floorGiB * gib,
		Priority:       priority,
	}
}

func TestDecideGrantWhenFree(t *testing.T) {
	now := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)
	v := Decide(vramReq(4, 1, PriorityBatch), snapshotWith(16, 4), nil, DefaultPolicy(), now)
	if v.Kind != VerdictGrant {
		t.Fatalf("kind = %q, want grant (%s)", v.Kind, v.Reason)
	}
	if v.GrantedBytes != 4*gib {
		t.Errorf("granted = %d, want %d", v.GrantedBytes, 4*gib)
	}
	if len(v.ReclaimTargets) != 0 {
		t.Errorf("unexpected reclaim targets: %v", v.ReclaimTargets)
	}
}

func TestDecideNoReclaimIncludesIdleYieldTargets(t *testing.T) {
	now := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
	for _, priority := range []int{PriorityBatch, PriorityService, PriorityInteractive} {
		req := vramReq(6, 0, priority)
		req.NoReclaim = true
		req.Profile = &DegradeProfile{Steps: []DegradeStep{{Label: "gpu", AmountBytes: 6 * gib}, {Label: "cpu", AmountBytes: 0}}}
		lastActive := now.Add(-time.Hour)
		ledger := []CapacityClaim{{
			ClaimID: "idle-yield", ResourceKind: ResourceKindVRAM, GPUIndex: gpu(0),
			Status: StatusGranted, AmountBytes: 8 * gib, Priority: PriorityInteractive,
			YieldWhenIdle: true, ActivityState: ActivityIdle, LastActiveAt: &lastActive,
		}}
		// The 14 GiB in use includes these 8 GiB. Without that evidence
		// a separate 8 GiB promise would put the GPU over budget.
		ledger[0] = seenLoaded(ledger[0], now)
		v := Decide(req, snapshotWith(16, 14), ledger, DefaultPolicy(), now)
		if v.Kind != VerdictDegrade || v.Step != "cpu" || v.ReclaimBytes != 0 || len(v.ReclaimTargets) != 0 {
			t.Fatalf("priority %d: no-reclaim used another owner's memory: %+v", priority, v)
		}
		// The policy still permits work that fits already-free capacity.
		v = Decide(req, snapshotWith(16, 2), nil, DefaultPolicy(), now)
		if v.Kind != VerdictGrant || v.ReclaimBytes != 0 {
			t.Fatalf("priority %d: free capacity should remain usable: %+v", priority, v)
		}
	}
}

func TestDecideDegradeToFittingStep(t *testing.T) {
	now := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)
	req := vramReq(8, 1, PriorityBatch)
	req.Profile = &DegradeProfile{Steps: []DegradeStep{
		{Label: "fp16", AmountBytes: 8 * gib},
		{Label: "fp16-tiled", AmountBytes: 3 * gib},
		{Label: "cpu", AmountBytes: 0},
	}}
	// 16 total, 14 used -> 2 GiB free. fp16(8) and fp16-tiled(3) don't fit; cpu(0) does.
	v := Decide(req, snapshotWith(16, 14), nil, DefaultPolicy(), now)
	if v.Kind != VerdictDegrade {
		t.Fatalf("kind = %q, want degrade (%s)", v.Kind, v.Reason)
	}
	if v.Step != "cpu" || v.GrantedBytes != 0 {
		t.Errorf("step = %q amount = %d, want cpu/0", v.Step, v.GrantedBytes)
	}
}

func TestDecideDegradePrefersHighestFittingStep(t *testing.T) {
	now := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)
	req := vramReq(8, 1, PriorityBatch)
	req.Profile = &DegradeProfile{Steps: []DegradeStep{
		{Label: "large", AmountBytes: 8 * gib},
		{Label: "medium", AmountBytes: 3 * gib},
		{Label: "small", AmountBytes: 1 * gib},
	}}
	// 5 GiB free -> medium(3) is the highest fitting step.
	v := Decide(req, snapshotWith(16, 11), nil, DefaultPolicy(), now)
	if v.Kind != VerdictDegrade || v.Step != "medium" {
		t.Fatalf("got %q/%q, want degrade/medium (%s)", v.Kind, v.Step, v.Reason)
	}
}

func TestDecideEffectiveUsedCountsLedgerCommitments(t *testing.T) {
	now := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)
	// Observed used is 0 but a granted claim commits 14 GiB that hasn't loaded
	// yet — the new request must see only 2 GiB free, not 16.
	ledger := []CapacityClaim{{
		ClaimID: "clm-resident", OwnerID: "whisper", ResourceKind: ResourceKindVRAM,
		GPUIndex: gpu(0), AmountBytes: 14 * gib, Status: StatusGranted, Priority: PriorityService,
	}}
	// floor==preferred==4 GiB doesn't fit the 2 GiB the commitment leaves, and
	// the resident claim is higher priority (service > batch) so unreclaimable.
	v := Decide(vramReq(4, 4, PriorityBatch), snapshotWith(16, 0), ledger, DefaultPolicy(), now)
	if v.Kind != VerdictDeny {
		t.Fatalf("kind = %q, want deny (committed should be counted) (%s)", v.Kind, v.Reason)
	}
}

func TestDecideReclaimsIdleLowerPriority(t *testing.T) {
	now := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)
	lastActive := now.Add(-10 * time.Minute)
	created := now.Add(-20 * time.Minute)
	// A lower-priority idle batch claim holds 8 GiB, loaded and able to unload.
	ledger := []CapacityClaim{unloadable(seenLoaded(CapacityClaim{
		ClaimID: "clm-batch", OwnerID: "image-tools", ResourceKind: ResourceKindVRAM,
		GPUIndex: gpu(0), AmountBytes: 8 * gib, Status: StatusGranted, Priority: PriorityBatch,
		ActivityState: ActivityIdle, LastActiveAt: &lastActive, CreatedAt: created,
	}, now))}
	// Interactive request needs 6 GiB; only 2 free observed, but reclaiming the
	// idle batch claim frees 8 more.
	req := vramReq(6, 1, PriorityInteractive)
	req.OwnerID = "whisper"
	v := Decide(req, snapshotWith(16, 14), ledger, DefaultPolicy(), now)
	if v.Kind != VerdictGrant {
		t.Fatalf("kind = %q, want grant via reclaim (%s)", v.Kind, v.Reason)
	}
	if len(v.ReclaimTargets) != 1 || v.ReclaimTargets[0] != "clm-batch" {
		t.Errorf("reclaim targets = %v, want [clm-batch]", v.ReclaimTargets)
	}
}

func TestDecideNeverReclaimsProtectedOrActive(t *testing.T) {
	now := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)
	lastActive := now.Add(-1 * time.Minute)
	// Lower priority but ACTIVE+protected -> must not be reclaimed.
	ledger := []CapacityClaim{{
		ClaimID: "clm-active", OwnerID: "image-tools", ResourceKind: ResourceKindVRAM,
		GPUIndex: gpu(0), AmountBytes: 8 * gib, Status: StatusGranted, Priority: PriorityBatch,
		ActivityState: ActivityActive, Protected: true, LastActiveAt: &lastActive,
	}}
	req := vramReq(6, 6, PriorityInteractive)
	v := Decide(req, snapshotWith(16, 14), ledger, DefaultPolicy(), now)
	// 2 free, can't reclaim the active claim, but it COULD be reclaimed if it
	// went idle -> queue, never grant.
	if v.Kind == VerdictGrant {
		t.Fatalf("must not grant by reclaiming a protected/active claim; got %+v", v)
	}
}

func TestDecideAgeAloneDoesNotReclaim(t *testing.T) {
	now := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)
	lastActive := now.Add(-3 * time.Hour) // very old, but currently ACTIVE
	ledger := []CapacityClaim{{
		ClaimID: "clm-old-active", OwnerID: "ollama", ResourceKind: ResourceKindVRAM,
		GPUIndex: gpu(0), AmountBytes: 8 * gib, Status: StatusGranted, Priority: PriorityBatch,
		ActivityState: ActivityActive, LastActiveAt: &lastActive,
	}}
	req := vramReq(6, 6, PriorityInteractive)
	v := Decide(req, snapshotWith(16, 14), ledger, DefaultPolicy(), now)
	if len(v.ReclaimTargets) != 0 {
		t.Errorf("age alone must not make an active claim reclaimable; targets = %v", v.ReclaimTargets)
	}
}

func TestDecideIdleGraceMustElapse(t *testing.T) {
	now := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)
	// Idle, but only just (5s < 60s default grace).
	lastActive := now.Add(-5 * time.Second)
	ledger := []CapacityClaim{unloadable(seenLoaded(CapacityClaim{
		ClaimID: "clm-just-idle", OwnerID: "image-tools", ResourceKind: ResourceKindVRAM,
		GPUIndex: gpu(0), AmountBytes: 8 * gib, Status: StatusGranted, Priority: PriorityBatch,
		ActivityState: ActivityIdle, LastActiveAt: &lastActive,
	}, now))}
	req := vramReq(6, 6, PriorityInteractive)
	v := Decide(req, snapshotWith(16, 14), ledger, DefaultPolicy(), now)
	if len(v.ReclaimTargets) != 0 {
		t.Errorf("claim within idle grace must not be reclaimable; targets = %v", v.ReclaimTargets)
	}
	if v.Kind != VerdictQueue {
		t.Errorf("kind = %q, want queue (will be reclaimable after grace) (%s)", v.Kind, v.Reason)
	}
}

func TestDecideClaimSpecificIdleGraceOverridesGlobalGrace(t *testing.T) {
	now := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)
	lastActive := now.Add(-2 * time.Minute)
	ledger := []CapacityClaim{unloadable(seenLoaded(CapacityClaim{
		ClaimID: "clm-warm-stt", OwnerID: "kyutai-stt", ResourceKind: ResourceKindVRAM,
		GPUIndex: gpu(0), AmountBytes: 3 * gib, Status: StatusGranted, Priority: PriorityService,
		ActivityState: ActivityIdle, LastActiveAt: &lastActive, CreatedAt: now.Add(-30 * time.Minute),
		YieldWhenIdle: true, IdleGrace: 15 * time.Minute,
	}, now))}
	req := vramReq(6, 6, PriorityService)
	v := Decide(req, snapshotWith(16, 13), ledger, DefaultPolicy(), now)
	if len(v.ReclaimTargets) != 0 {
		t.Fatalf("warm idle claim should not be reclaimable yet; targets = %v", v.ReclaimTargets)
	}
	if v.Kind != VerdictQueue {
		t.Fatalf("kind = %q, want queue until claim-specific idle grace elapses (%s)", v.Kind, v.Reason)
	}

	cold := ledger
	cold[0].LastActiveAt = ptrTime(now.Add(-16 * time.Minute))
	v = Decide(req, snapshotWith(16, 13), cold, DefaultPolicy(), now)
	if v.Kind != VerdictGrant {
		t.Fatalf("kind = %q, want grant after claim-specific idle grace (%s)", v.Kind, v.Reason)
	}
	if len(v.ReclaimTargets) != 1 || v.ReclaimTargets[0] != "clm-warm-stt" {
		t.Fatalf("reclaim targets = %v, want [clm-warm-stt]", v.ReclaimTargets)
	}
}

func TestDecideQueueVsDeny(t *testing.T) {
	now := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)
	// Host full with a SAME-priority claim (can never be reclaimed) -> deny.
	ledger := []CapacityClaim{{
		ClaimID: "clm-peer", OwnerID: "kyutai-stt", ResourceKind: ResourceKindVRAM,
		GPUIndex: gpu(0), AmountBytes: 15 * gib, Status: StatusGranted, Priority: PriorityInteractive,
		ActivityState: ActivityActive,
	}}
	req := vramReq(6, 6, PriorityInteractive)
	v := Decide(req, snapshotWith(16, 15), ledger, DefaultPolicy(), now)
	if v.Kind != VerdictDeny {
		t.Fatalf("kind = %q, want deny (peer priority, nothing reclaimable) (%s)", v.Kind, v.Reason)
	}
}

// A refusal names what was counted so it can be checked against the ledger. It
// must not claim that anything was reclaimed: Decide only counts.
func TestDecideDenialStatesWhatWasCounted(t *testing.T) {
	now := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)
	ledger := []CapacityClaim{{
		ClaimID: "clm-peer", OwnerID: "kyutai-stt", ResourceKind: ResourceKindVRAM,
		GPUIndex: gpu(0), AmountBytes: 15 * gib, Status: StatusGranted, Priority: PriorityInteractive,
		ActivityState: ActivityActive,
	}}

	v := Decide(vramReq(6, 6, PriorityInteractive), snapshotWith(16, 15), ledger, DefaultPolicy(), now)
	for _, want := range []string{"insufficient vram", "available now", "free", "reclaimable at this priority"} {
		if !strings.Contains(v.Reason, want) {
			t.Errorf("reason %q lacks %q", v.Reason, want)
		}
	}
	if strings.Contains(v.Reason, "even after reclaiming") {
		t.Errorf("reason %q claims a reclaim happened; Decide only counts", v.Reason)
	}

	noReclaim := vramReq(6, 6, PriorityInteractive)
	noReclaim.NoReclaim = true
	v = Decide(noReclaim, snapshotWith(16, 15), ledger, DefaultPolicy(), now)
	if !strings.Contains(v.Reason, "no-reclaim request") || !strings.Contains(v.Reason, "were not reclaimed") {
		t.Errorf("no-reclaim reason %q must say other owners' claims were not reclaimed", v.Reason)
	}
}

func ptrTime(t time.Time) *time.Time { return &t }

func TestDecideNoGPUDenies(t *testing.T) {
	now := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)
	v := Decide(vramReq(4, 1, PriorityBatch), hostinventory.Snapshot{}, nil, DefaultPolicy(), now)
	if v.Kind != VerdictDeny {
		t.Errorf("kind = %q, want deny when no GPU present", v.Kind)
	}
}

func TestDecideCPURequiresKnownCapacity(t *testing.T) {
	now := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)
	req := CapacityRequest{OwnerID: "x", ResourceKind: ResourceKindCPU, PreferredBytes: 500, FloorBytes: 500}
	v := Decide(req, hostinventory.Snapshot{CPU: hostinventory.CPU{Cores: 4}}, nil, DefaultPolicy(), now)
	if v.Kind != VerdictGrant {
		t.Errorf("cpu kind = %q, want grant with known capacity", v.Kind)
	}
	unknown := Decide(req, hostinventory.Snapshot{}, nil, DefaultPolicy(), now)
	if unknown.Kind != VerdictDeny {
		t.Errorf("unknown cpu kind = %q, want deny", unknown.Kind)
	}
}

func TestDecideRejectsFloorAbovePreferred(t *testing.T) {
	now := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)
	req := vramReq(2, 8, PriorityBatch) // floor 8 > preferred 2
	v := Decide(req, snapshotWith(16, 0), nil, DefaultPolicy(), now)
	if v.Kind != VerdictDeny {
		t.Errorf("kind = %q, want deny for floor > preferred", v.Kind)
	}
}

func TestDecideGrantedHelper(t *testing.T) {
	if !(Verdict{Kind: VerdictGrant}).Granted() || !(Verdict{Kind: VerdictDegrade}).Granted() {
		t.Error("grant/degrade should report Granted()")
	}
	if (Verdict{Kind: VerdictQueue}).Granted() || (Verdict{Kind: VerdictDeny}).Granted() {
		t.Error("queue/deny should not report Granted()")
	}
}

func TestDecideCannotReclaimAnotherGPU(t *testing.T) {
	now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	other := idleClaim("other-device", PriorityBatch, 8*gib, time.Hour, now)
	other.GPUIndex = gpu(1)
	snap := snapshotWith(16, 16)
	snap.GPUs = append(snap.GPUs, hostinventory.GPU{Index: 1, VRAMBytes: uint64(16 * gib)})
	req := CapacityRequest{ResourceKind: ResourceKindVRAM, GPUIndex: gpu(0), PreferredBytes: 4 * gib, FloorBytes: 4 * gib, Priority: PriorityInteractive}
	got := Decide(req, snap, []CapacityClaim{other}, DefaultPolicy(), now)
	if got.Kind != VerdictDeny || len(got.ReclaimTargets) != 0 {
		t.Fatalf("wrong-GPU reclaim changed verdict: %+v", got)
	}
}

// Old shared inventory caches may contain the retired RAM/2 estimate. Neither
// admission nor recovery may turn that value into dedicated GPU capacity.
func TestLegacyUnifiedMemoryCannotFundVRAMAdmissionOrUpshift(t *testing.T) {
	snapshot := snapshotWith(16, 1)
	snapshot.GPUs[0].Source = hostinventory.SourceDarwinUnifiedMemory
	verdict := Decide(vramReq(4, 1, PriorityBatch), snapshot, nil, DefaultPolicy(), time.Now())
	if verdict.Kind == VerdictGrant || verdict.GrantedBytes > 0 {
		t.Fatalf("fabricated unified-memory estimate funded a VRAM grant: %+v", verdict)
	}
	if headroom, _ := FreeCapacity(ResourceKindVRAM, gpu(0), snapshot, nil, DefaultPolicy(), time.Now()); headroom != 0 {
		t.Fatalf("fabricated unified-memory estimate funded upshift headroom: %d", headroom)
	}
}

func TestMeasuredDedicatedVRAMStillFundsAdmissionAndUpshift(t *testing.T) {
	for _, source := range []string{hostinventory.SourceNvidiaSMI, hostinventory.SourceROCmSMI, hostinventory.SourceSystemProfiler} {
		t.Run(source, func(t *testing.T) {
			snapshot := snapshotWith(16, 1)
			snapshot.GPUs[0].Source = source
			verdict := Decide(vramReq(4, 1, PriorityBatch), snapshot, nil, DefaultPolicy(), time.Now())
			if verdict.Kind != VerdictGrant || verdict.GrantedBytes != 4*gib {
				t.Fatalf("measured memory grant = %+v", verdict)
			}
			if headroom, ok := FreeCapacity(ResourceKindVRAM, gpu(0), snapshot, nil, DefaultPolicy(), time.Now()); !ok || headroom != 15*gib {
				t.Fatalf("measured headroom = %d", headroom)
			}
		})
	}
}

// Host-wide RAM and CPU sensing attributes nothing to a claim, so measured
// usage cannot show how much of a granted budget has materialized. Each grant
// is charged above the observed baseline, whoever holds it: reading the ledger
// as already inside the observation let every request in a burst spend the
// same headroom.
func TestDecideChargesOperationBudgetsAboveObservedUsage(t *testing.T) {
	now := time.Date(2026, 11, 12, 22, 22, 18, 0, time.UTC)
	host := hostinventory.Snapshot{
		CPU:    hostinventory.CPU{Cores: 32},
		Load:   hostinventory.Load{Load1: 22},
		Memory: hostinventory.Memory{TotalBytes: uint64(61 * gib), AvailableBytes: uint64(26 * gib)},
	}
	op := func(kind string, amount int64) CapacityClaim {
		return CapacityClaim{ClaimID: "clm-" + kind, OwnerKind: OwnerKindOp, OwnerID: "image-tools:job:" + kind, ResourceKind: kind, AmountBytes: amount, Status: StatusGranted, Priority: PriorityBatch, ActivityState: ActivityActive}
	}
	request := func(kind string, amount int64) CapacityRequest {
		return CapacityRequest{OwnerKind: OwnerKindOp, OwnerID: "image-tools:next", ResourceKind: kind, PreferredBytes: amount, FloorBytes: amount, Priority: PriorityBatch, NoReclaim: true}
	}
	cases := []struct {
		name   string
		req    CapacityRequest
		ledger []CapacityClaim
		want   string
	}{
		// 22 observed cores + 8 granted = 30; 4 more exceeds 32.
		{"cpu", request(ResourceKindCPU, 4_000), []CapacityClaim{op(ResourceKindCPU, 4_000), op(ResourceKindCPU, 4_000)}, VerdictDeny},
		{"cpu fits", request(ResourceKindCPU, 4_000), []CapacityClaim{op(ResourceKindCPU, 4_000)}, VerdictGrant},
		// 35 GiB observed + 24 GiB granted = 59; 8 more exceeds 61.
		{"ram", request(ResourceKindRAM, 8*gib), []CapacityClaim{op(ResourceKindRAM, 8*gib), op(ResourceKindRAM, 8*gib), op(ResourceKindRAM, 8*gib)}, VerdictDeny},
		{"ram fits", request(ResourceKindRAM, 8*gib), []CapacityClaim{op(ResourceKindRAM, 8*gib), op(ResourceKindRAM, 8*gib)}, VerdictGrant},
		// A resident's RAM is no more attributable than an operation's: 35 GiB observed + 20 GiB granted = 55; 8 more exceeds 61.
		{"resident", request(ResourceKindRAM, 8*gib), []CapacityClaim{{ClaimID: "clm-resident", OwnerKind: OwnerKindResource, OwnerID: "ollama", ResourceKind: ResourceKindRAM, AmountBytes: 20 * gib, Status: StatusGranted, Priority: PriorityService, ActivityState: ActivityActive}}, VerdictDeny},
		{"resident fits", request(ResourceKindRAM, 6*gib), []CapacityClaim{{ClaimID: "clm-resident", OwnerKind: OwnerKindResource, OwnerID: "ollama", ResourceKind: ResourceKindRAM, AmountBytes: 20 * gib, Status: StatusGranted, Priority: PriorityService, ActivityState: ActivityActive}}, VerdictGrant},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := Decide(tc.req, host, tc.ledger, DefaultPolicy(), now)
			if v.Kind != tc.want {
				t.Fatalf("kind = %q, want %q (%s)", v.Kind, tc.want, v.Reason)
			}
		})
	}
}

func TestMissingGPUUsageCannotFundWork(t *testing.T) {
	now := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC)
	req := vramReq(4, 4, PriorityBatch)
	policy := DefaultPolicy()
	for _, status := range []string{"", "unsupported", "error", "measured"} {
		t.Run("usage-"+status, func(t *testing.T) {
			snap := snapshotWith(16, 0)
			snap.GPUs[0].VRAMUsedStatus = status
			decision := Decide(req, snap, nil, policy, now)
			free, known := FreeCapacity(ResourceKindVRAM, gpu(0), snap, nil, policy, now)
			samples := SampleUsage(snap, nil, policy, now)
			if status == "measured" {
				if decision.Kind != VerdictGrant || !known || free != 16*gib || len(samples) != 1 || samples[0].Measured == nil || *samples[0].Measured != 0 {
					t.Fatalf("lost measured zero: %+v free=%d samples=%+v", decision, free, samples)
				}
				return
			}
			if decision.Kind != VerdictDeny || decision.GrantedBytes != 0 || known || free != 0 || len(samples) != 0 {
				t.Fatalf("unknown usage treated as free: %+v free=%d known=%t samples=%+v", decision, free, known, samples)
			}
			hours := []UsageHour{{Pool: poolOf(req.ResourceKind, req.GPUIndex), Hour: now.Add(time.Hour), Samples: 60, Total: 16 * gib}}
			windows := JobWindows(snap, []CapacityRequest{req}, hours, now, time.Hour)
			if len(windows) == 0 || windows[0].Outlook != "unknown" || len(windows[0].MissingPools) != 1 {
				t.Fatalf("history substituted for missing GPU: %+v", windows)
			}
		})
	}
}
