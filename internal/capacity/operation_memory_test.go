package capacity

import (
	"context"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

// memoryAttributor is a fake attributor that also reports holder descendants.
type memoryAttributor struct {
	fakeAttributor
	trees map[Holder][]ProcessUse
}

func (m memoryAttributor) Descendants(_ context.Context, holder Holder) ([]ProcessUse, bool) {
	procs, ok := m.trees[holder]
	return procs, ok
}

// ramHost is 64 GiB of RAM with 10 GiB in use and no GPU processes.
func ramHost(at time.Time) hostinventory.Snapshot {
	snapshot := snapshotWithProcs()
	snapshot.Memory = hostinventory.Memory{TotalBytes: uint64(64 * gib), AvailableBytes: uint64(54 * gib)}
	snapshot.FieldProvenance = map[string]hostinventory.Provenance{"gpu_processes": {ObservedAt: at}}
	return snapshot
}

func createHeldRAMClaim(t *testing.T, store *SQLiteStore, owner string, amount int64, holder Holder) CapacityClaim {
	t.Helper()
	c, err := store.CreateClaim(context.Background(), CapacityClaim{OwnerKind: OwnerKindOp, OwnerID: owner, ResourceKind: ResourceKindRAM, AmountBytes: amount, PreferredBytes: amount, FloorBytes: amount, Priority: PriorityBatch, Status: StatusGranted, ActivityState: ActivityActive, Holder: holder}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// liveHolder is this test process: a holder the expiry sweep finds alive.
func liveHolder(t *testing.T) Holder {
	t.Helper()
	holder := CurrentHolder()
	if holder.IsZero() {
		t.Skip("this platform cannot identify a holder")
	}
	return holder
}

func branch(pid int, started time.Time, bytes int64) ProcessUse {
	return ProcessUse{PID: pid, Start: "s", StartedAt: started, Branch: pid, Bytes: bytes, Known: true}
}

func under(pid, branchPID int, started time.Time, bytes int64) ProcessUse {
	return ProcessUse{PID: pid, Start: "s", StartedAt: started, Branch: branchPID, Bytes: bytes, Known: true}
}

// Only work the holder started after a claim was created is that claim's, and
// two claims of one holder never share a process.
func TestOperationMemoryAttributesOnlyWorkStartedForEachClaim(t *testing.T) {
	ctx := context.Background()
	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	store, clk := holderTestStore(t, t0)
	holder := liveHolder(t)
	first := createHeldRAMClaim(t, store, "forge:job-1", 4*gib, holder)
	clk.Advance(time.Minute)
	second := createHeldRAMClaim(t, store, "forge:job-2", 4*gib, holder)
	clk.Advance(time.Minute)

	attr := memoryAttributor{fakeAttributor: fakeAttributor{}, trees: map[Holder][]ProcessUse{holder: {
		branch(10, t0.Add(-time.Hour), 7*gib),                      // a worker older than every claim
		branch(11, t0.Add(10*time.Second), gib),                    // started for the first claim
		under(12, 11, t0.Add(90*time.Second), gib/2),               // its child, even after the second claim
		branch(13, t0.Add(70*time.Second), 2*gib),                  // started for the second claim
		under(14, 13, t0.Add(80*time.Second), gib/4),               // and its child
		{PID: 15, StartedAt: t0.Add(75 * time.Second), Branch: 13}, // unreadable memory
		under(16, 99, t0.Add(75*time.Second), 3*gib),               // a branch whose root was not read
		under(17, 13, t0.Add(65*time.Second), 5*gib),               // older than its branch: a reused PID
		branch(18, t0.Add(-time.Second), 6*gib),                    // one second before the first claim
	}}}
	result, err := Sweep(ctx, store, ramHost(clk.Now()), attr, DefaultPolicy(), clk.Now())
	if err != nil {
		t.Fatal(err)
	}
	if result.Sampled != 2 {
		t.Fatalf("sampled %d claims, want both RAM claims", result.Sampled)
	}
	for _, want := range []struct {
		claim CapacityClaim
		bytes int64
	}{{first, gib + gib/2}, {second, 2*gib + gib/4}} {
		got, err := store.GetClaim(ctx, want.claim.ClaimID)
		if err != nil || got.ObservedBytes != want.bytes || got.ObservedAt == nil {
			t.Fatalf("%s observed %d at %v (%v), want %d", want.claim.OwnerID, got.ObservedBytes, got.ObservedAt, err, want.bytes)
		}
	}
}

// A holder whose work runs in its own process has no attributed descendants:
// its claim is sampled as zero and keeps counting in full on top of what the
// host shows.
func TestOperationMemoryLeavesInProcessWorkCountingInFull(t *testing.T) {
	ctx := context.Background()
	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	store, clk := holderTestStore(t, t0)
	holder := liveHolder(t)
	claim := createHeldRAMClaim(t, store, "server:in-process", 4*gib, holder)
	clk.Advance(time.Minute)
	// A buggy reader that returned the holder itself would offer this entry;
	// the holder predates its claim, so it is never attributed.
	attr := memoryAttributor{fakeAttributor: fakeAttributor{}, trees: map[Holder][]ProcessUse{holder: {
		branch(holder.PID, t0.Add(-time.Hour), 3*gib),
	}}}
	snapshot := ramHost(clk.Now())
	if _, err := Sweep(ctx, store, snapshot, attr, DefaultPolicy(), clk.Now()); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetClaim(ctx, claim.ClaimID)
	if err != nil || got.ObservedBytes != 0 {
		t.Fatalf("in-process claim observed %d (%v), want 0", got.ObservedBytes, err)
	}
	free, ok := FreeCapacity(ResourceKindRAM, nil, snapshot, []CapacityClaim{got}, DefaultPolicy(), clk.Now())
	if !ok || free != 64*gib-10*gib-4*gib {
		t.Fatalf("free RAM = %d, want total - observed - the whole claim (%d)", free, 64*gib-10*gib-4*gib)
	}
}

// Occupied for a running measured operation is the observation plus the part
// of the claim sensing does not show: the measured part is not counted twice.
// A sample older than a heartbeat TTL is not trusted.
func TestMeasuredOperationIsNotCountedTwice(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	snapshot := ramHost(now)
	observedAt := now.Add(-5 * time.Second)
	claim := CapacityClaim{ClaimID: "op", OwnerKind: OwnerKindOp, OwnerID: "forge:job-1", ResourceKind: ResourceKindRAM, AmountBytes: 4 * gib, Status: StatusGranted, ActivityState: ActivityActive, ObservedBytes: 3 * gib, ObservedAt: &observedAt}
	free, ok := FreeCapacity(ResourceKindRAM, nil, snapshot, []CapacityClaim{claim}, DefaultPolicy(), now)
	if want := 64*gib - (10*gib + (4*gib - 3*gib)); !ok || free != want {
		t.Fatalf("free RAM with a measured operation = %d, want total - (observed + unmeasured remainder) = %d", free, want)
	}
	stale := now.Add(-DefaultHeartbeatTTL - time.Second)
	claim.ObservedAt = &stale
	free, ok = FreeCapacity(ResourceKindRAM, nil, snapshot, []CapacityClaim{claim}, DefaultPolicy(), now)
	if want := 64*gib - 10*gib - 4*gib; !ok || free != want {
		t.Fatalf("free RAM with a stale sample = %d, want the whole claim counted (%d)", free, want)
	}
}

// The maintenance pass records an operation's measured use as its family's
// footprint, after the same dwell resident samples wait.
func TestOperationMemoryRecordsTheFamilyFootprint(t *testing.T) {
	ctx := context.Background()
	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	store, clk := holderTestStore(t, t0)
	holder := liveHolder(t)
	createHeldRAMClaim(t, store, "forge:job-1", 4*gib, holder)
	attr := memoryAttributor{fakeAttributor: fakeAttributor{}, trees: map[Holder][]ProcessUse{holder: {branch(11, t0.Add(time.Second), 3*gib)}}}
	resolve := func(CapacityClaim) (FootprintIdentity, error) { return FootprintIdentity{}, errNoResolverForTest }
	policy := DefaultPolicy()

	clk.Advance(2 * time.Second) // inside the dwell
	if _, err := SweepWithFootprints(ctx, store, ramHost(clk.Now()), attr, policy, clk.Now(), resolve); err != nil {
		t.Fatal(err)
	}
	rows, err := store.ListFootprints(ctx, FootprintFilter{Resource: "forge"})
	if err != nil || len(rows) != 0 {
		t.Fatalf("footprints inside the dwell = %+v, %v; want none", rows, err)
	}
	clk.Advance(policy.DegradeDebounce)
	if _, err := SweepWithFootprints(ctx, store, ramHost(clk.Now()), attr, policy, clk.Now(), resolve); err != nil {
		t.Fatal(err)
	}
	rows, err = store.ListFootprints(ctx, FootprintFilter{Resource: "forge"})
	if err != nil || len(rows) != 1 || rows[0].Rung != FootprintRungOperation || rows[0].PeakBytes != 3*gib || rows[0].Source != FootprintSourceMeasured || rows[0].Samples != 1 || rows[0].GPUIndex != 0 || rows[0].TunablesKey != "" {
		t.Fatalf("family footprint = %+v, %v; want one measured 3 GiB sample at the operation rung", rows, err)
	}
}

type testError string

func (e testError) Error() string { return string(e) }

const errNoResolverForTest = testError("operations need no resolver")

// recordOperationFootprint writes samples of an operation family's footprint.
func recordOperationFootprint(t *testing.T, store *SQLiteStore, family string, peak int64, samples int) {
	t.Helper()
	for i := 0; i < samples; i++ {
		if _, err := store.RecordFootprint(context.Background(), FootprintObservation{Resource: family, Rung: FootprintRungOperation, Bytes: peak, Source: FootprintSourceMeasured}); err != nil {
			t.Fatal(err)
		}
	}
}

// Admission sizes an operation's RAM from its family footprint. A process-tree
// measurement may miss work that runs outside the tree, so it is only a lower
// bound: however many samples it has it never settles, raises the caller's
// literal when its peak is above it, and never lowers it. The claim view shows
// declared, sized and the partial basis.
func TestAdmitWorkSizesOperationRAMFromItsFamilyFootprint(t *testing.T) {
	ctx := context.Background()
	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	store, clk := holderTestStore(t, t0)
	policy, err := store.GetPolicy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	const mb = int64(1) << 20
	samples := int(sizingSettleSamples(policy)) + 40
	recordOperationFootprint(t, store, "image-build", 30*mb, samples) // a client whose work runs elsewhere
	recordOperationFootprint(t, store, "forge", 2*gib, samples)       // a tree peak above the literal
	recordOperationFootprint(t, store, "scribe", gib/2, 2)            // few samples, below the literal
	recordOperationFootprint(t, store, "forge-cpu", 6*gib, samples)   // another family: no evidence for "plain"
	opts := admitWorkOptions(workHost(2), clk.Now, EnforceOn)
	rows, err := store.ListFootprints(ctx, FootprintFilter{})
	if err != nil {
		t.Fatal(err)
	}
	sizer := Sizer{Footprints: rows, Policy: policy} // what the claim view reads

	for _, tc := range []struct {
		owner       string
		literal     int64
		wantBytes   int64
		wantPartial bool
	}{
		{"image-build:lama", 16 * gib, 16 * gib, true},
		{"forge:job-1", gib, kernel.WithHeadroom(DefaultSizingHeadroomPct, 2*gib), true},
		{"scribe:job-1", gib, gib, true},
		{"plain:job-1", gib, gib, false},
	} {
		admitted, err := AdmitWork(ctx, store, Work{OwnerID: tc.owner, Priority: PriorityBatch, NoReclaim: true, Parts: []Part{
			{ResourceKind: ResourceKindRAM, Amount: tc.literal}, {ResourceKind: ResourceKindCPU, Amount: 500},
		}}, opts)
		if err != nil || !admitted.Verdict.Granted() || len(admitted.Claims) != 2 {
			t.Fatalf("%s: admission = %+v, %v", tc.owner, admitted, err)
		}
		for _, claim := range admitted.Claims {
			if claim.ResourceKind == ResourceKindCPU {
				if claim.AmountBytes != 500 {
					t.Fatalf("%s: CPU part was resized to %d", tc.owner, claim.AmountBytes)
				}
				continue
			}
			if claim.AmountBytes != tc.wantBytes || claim.PreferredBytes != tc.literal {
				t.Fatalf("%s: RAM claim amount %d preferred %d, want amount %d and the literal %d kept as declared", tc.owner, claim.AmountBytes, claim.PreferredBytes, tc.wantBytes, tc.literal)
			}
			sized, ok := sizer.Claim(claim)
			if !ok || sized.Rung != FootprintRungOperation || sized.DeclaredBytes != tc.literal || sized.SizedBytes != tc.wantBytes || sized.Basis != kernel.Sourced || sized.Partial != tc.wantPartial {
				t.Fatalf("%s: claim sizing = %+v (%t), want rung %s declared %d sized %d basis sourced partial=%t", tc.owner, sized, ok, FootprintRungOperation, tc.literal, tc.wantBytes, tc.wantPartial)
			}
		}
	}
}

// Only an operation's tree measurement is partial evidence; a resident's
// footprint with the same samples settles and may lower its rung.
func TestOnlyTreeMeasurementIsPartialEvidence(t *testing.T) {
	policy := DefaultPolicy()
	settle := sizingSettleSamples(policy)
	spec := ResourceClaimSpec{ResourceKind: ResourceKindVRAM, PreferredBytes: 4 * gib, FloorBytes: 4 * gib,
		Profile: &DegradeProfile{Steps: []DegradeStep{{Label: "gpu", AmountBytes: 4 * gib}}}}
	resident := SizeLadder(spec, FootprintConfig{Resource: "model"},
		[]Footprint{{Resource: "model", Rung: "gpu", PeakBytes: gib, Samples: settle, Source: FootprintSourceMeasured}}, policy).Rungs[0]
	if !resident.Settled || resident.Partial || resident.AmountBytes != kernel.WithHeadroom(DefaultSizingHeadroomPct, gib) || resident.Basis != kernel.Measured {
		t.Fatalf("resident rung = %+v; want settled, complete and lowered to the measured peak", resident)
	}
	if MeasuresCompletely(FootprintRungOperation) || !MeasuresCompletely("gpu") || !MeasuresCompletely(FootprintRungDynamic) {
		t.Fatal("only the operation rung is measured partially")
	}
}

// Image inference and the UI build share a scenario slug. A 16 GiB inference
// peak must not make recompiling the UI require the same amount of RAM.
func TestBuildMemoryTracksTheComponentAcrossRuns(t *testing.T) {
	ctx := context.Background()
	store, _ := holderTestStore(t, time.Now())
	policy, err := store.GetPolicy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	recordOperationFootprint(t, store, "image-tools", 16*gib, 3)
	const declared = 752 << 20
	check := func(id string, want int64) {
		t.Helper()
		got, note := OperationSizer(ctx, store, id, policy).Operation(id, declared)
		if note != "" || got.AmountBytes != want {
			t.Fatalf("%s sized to %d, want %d (%s)", id, got.AmountBytes, want, note)
		}
	}
	check("image-tools:first:build-ui", declared)
	key := OperationFootprint("image-tools:first:build-ui")
	if _, err = store.RecordFootprint(ctx, FootprintObservation{Resource: key.Resource, Rung: key.Rung, TunablesKey: key.TunablesKey, Bytes: gib, Source: FootprintSourceMeasured}); err != nil {
		t.Fatal(err)
	}
	check("image-tools:second:build-ui", kernel.WithHeadroom(DefaultSizingHeadroomPct, gib))
	check("image-tools:second:build-api", declared)
	check("image-tools:inference", kernel.WithHeadroom(DefaultSizingHeadroomPct, 16*gib))
}
