package capacity

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

const residentManifest = `{"acceleration":{"claim":{"resource_kind":"vram","default_preferred_bytes":4294967296,"floor_bytes":0,"default_priority":"service","yield_when_idle":true,"profile":{"steps":[{"label":"gpu","default_amount_bytes":4294967296},{"label":"cpu","default_amount_bytes":0}]}}}}`

func demandFixture(t *testing.T, total, occupied int64) (AdmitStore, CapacityClaim, AdmitOptions) {
	t.Helper()
	ctx := context.Background()
	open, clock := admitTestStore(t)
	store, err := open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	c := unloadable(residentClaim("voice"))
	c.AmountBytes, c.PreferredBytes, c.FloorBytes = 4*gib, 4*gib, 0
	c.DegradeProfile.Steps[0].AmountBytes = c.PreferredBytes
	c.YieldWhenIdle, c.ActivityState = true, ActivityActive
	claim, err := store.CreateClaim(ctx, c, DefaultHeartbeatTTL)
	if err != nil {
		t.Fatal(err)
	}
	snap, attr := residentSnapshot(clock(), total, map[string]int64{"voice": 1})
	snap.GPUs[0].VRAMUsedBytes = uint64(occupied * gib)
	return store, claim, AdmitOptions{Source: StaticSource{Inventory: snap}, Attributor: attr, Clock: clock}
}

func TestResidentDemandSharesOnlyFencedIdleSlack(t *testing.T) {
	ctx := context.Background()
	store, c, opts := demandFixture(t, 12, 4)
	ao := AdmissionOptions{Source: opts.Source, Attributor: opts.Attributor, Clock: opts.Clock}
	job := Work{OwnerID: "image-tools:still", Priority: PriorityInteractive, NoReclaim: true,
		Parts: []Part{{ResourceKind: ResourceKindVRAM, Amount: 6 * gib}}}
	before, err := ProbeWork(ctx, store, job, ao)
	if err != nil || before.Verdict.Granted() {
		t.Fatalf("granted active budget: %+v %v", before, err)
	}
	ordinary, err := store.ReportActivity(ctx, c.ClaimID, c.Generation, ActivityIdle)
	if err != nil || ordinary.AmountBytes != c.AmountBytes {
		t.Fatalf("ordinary idle loaned out memory: %+v %v", ordinary, err)
	}
	idle, err := SetResidentDemand(ctx, store, c.OwnerID, false, opts)
	if err != nil || idle.AmountBytes != kernel.WithHeadroom(DefaultSizingHeadroomPct, gib) || idle.PreferredBytes != 4*gib ||
		idle.ActivityState != ActivityIdle || idle.Generation != ordinary.Generation+1 || idle.ClaimID != c.ClaimID {
		t.Fatalf("retained %+v %v", idle, err)
	}
	again, err := SetResidentDemand(ctx, store, c.OwnerID, false, opts)
	if err != nil || again.Generation != idle.Generation {
		t.Fatalf("churn on repeated idle %+v %v", again, err)
	}
	got, err := AdmitWork(ctx, store, job, ao)
	if err != nil || !got.Verdict.Granted() || len(got.Claims) != 1 {
		t.Fatalf("failed to use idle slack: %+v %v", got, err)
	}
	_, err = SetResidentDemand(ctx, store, c.OwnerID, true, opts)
	var refusal *NoReclaimRefusal
	if !errors.As(err, &refusal) || refusal.Verdict.Refusal != "insufficient" {
		t.Fatalf("admitted burst while in use: %v", err)
	}
	still, err := store.GetClaim(ctx, c.ClaimID)
	if err != nil || still.Generation != idle.Generation || still.AmountBytes != idle.AmountBytes || still.ActivityState != ActivityIdle {
		t.Fatalf("refusal changed reservation: %+v %v", still, err)
	}
	if _, err := store.ReleaseClaim(ctx, got.Claims[0].ClaimID); err != nil {
		t.Fatal(err)
	}
	active, err := SetResidentDemand(ctx, store, c.OwnerID, true, opts)
	if err != nil || active.AmountBytes != 4*gib || active.ActivityState != ActivityActive || active.Generation != idle.Generation+1 {
		t.Fatalf("failed to reacquire: %+v %v", active, err)
	}
}

func TestResidentBurstAndWorkCannotSpendTheSameRoom(t *testing.T) {
	ctx := context.Background()
	store, c, opts := demandFixture(t, 12, 4)
	_, err := SetResidentDemand(ctx, store, c.OwnerID, false, opts)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	done := make(chan bool, 2)
	go func() {
		<-start
		_, err := SetResidentDemand(ctx, store, c.OwnerID, true, opts)
		var refusal *NoReclaimRefusal
		if err != nil && !errors.As(err, &refusal) {
			t.Errorf("burst: %v", err)
		}
		done <- err == nil
	}()
	go func() {
		<-start
		job := Work{OwnerID: "image-tools:still", Priority: PriorityInteractive, NoReclaim: true,
			Parts: []Part{{ResourceKind: ResourceKindVRAM, Amount: 6 * gib}}}
		got, err := AdmitWork(ctx, store, job, AdmissionOptions{Source: opts.Source, Attributor: opts.Attributor, Clock: opts.Clock})
		if err != nil {
			t.Errorf("admission: %v", err)
		}
		done <- got.Verdict.Granted()
	}()
	close(start)
	a, b := <-done, <-done
	if a == b {
		t.Fatalf("expected exactly one grant, got %t and %t", a, b)
	}
}

func TestResidentDemandRequiresCurrentOwnerEvidence(t *testing.T) {
	for _, tc := range []string{"stale", "future", "incomplete", "ambiguous", "other gpu", "missing occupancy", "retained too large", "zero"} {
		t.Run(tc, func(t *testing.T) {
			store, c, opts := demandFixture(t, 12, 4)
			snap := opts.Source.(StaticSource).Inventory
			switch tc {
			case "stale":
				snap.FieldProvenance["gpu_processes"] = hostinventory.Provenance{ObservedAt: opts.Clock().Add(-time.Minute)}
			case "future":
				snap.FieldProvenance["gpu_processes"] = hostinventory.Provenance{ObservedAt: opts.Clock().Add(time.Second)}
			case "incomplete":
				snap.ProbeStatuses["nvidia_gpu_processes"] = "unknown"
			case "ambiguous":
				opts.Attributor = fakeAttributor{9000: {OwnerID: "other", ContainerName: "/vrooli-voice-1"}}
			case "other gpu":
				snap.GPUProcesses[0].GPUIndex = 1
			case "missing occupancy":
				snap.GPUs[0].VRAMUsedStatus = "unknown"
			case "retained too large":
				snap.GPUs[0].VRAMUsedBytes = 900
			case "zero":
				snap.GPUProcesses[0].UsedBytes = 0
			}
			opts.Source = StaticSource{Inventory: snap}
			idle, err := SetResidentDemand(context.Background(), store, c.OwnerID, false, opts)
			if err != nil || !idle.PendingIdle || idle.ActivityState != ActivityIdle || idle.AmountBytes != c.AmountBytes {
				t.Fatalf("released without evidence: %+v %v", idle, err)
			}
		})
	}
}

func TestDecisionUsesItsOwnObservationAndExactGeneration(t *testing.T) {
	ctx := context.Background()
	store, c, opts := demandFixture(t, 12, 4)
	ao := AdmissionOptions{Source: opts.Source, Attributor: opts.Attributor, Clock: opts.Clock}
	sensed, err := SenseAdmission(ctx, store, ao)
	if err != nil {
		t.Fatal(err)
	}
	// A concurrent sweep now sees four GiB, including unrelated processes in
	// the earlier measurement. Crediting that to the old sample would admit 6.
	if _, err = store.RecordObserved(ctx, c.ClaimID, 4*gib, 4*gib, opts.Clock(), nil); err != nil {
		t.Fatal(err)
	}
	assertFree := func(want int64) {
		t.Helper()
		req := vramReq(6, 6, PriorityService)
		req.NoReclaim = true
		v, err := DecideAdmission(ctx, store, req, ao, sensed)
		if err != nil || v.Granted() || len(v.Budgets) != 1 || v.Budgets[0].Free != want {
			t.Fatalf("incoherent decision: %+v %v", v, err)
		}
	}
	assertFree(5 * gib)
	if _, err = store.ReportActivity(ctx, c.ClaimID, c.Generation, ActivityIdle); err != nil {
		t.Fatal(err)
	}
	assertFree(4 * gib)
}

func TestZeroPlacementDriftCannotRewriteTheContract(t *testing.T) {
	for _, label := range []string{"cpu", ResidencyBackendUnloaded} {
		spec := sizingSpec()
		spec.Profile.Steps[1].Label = label
		row := Footprint{Resource: "model", Rung: label, PeakBytes: 2 * gib, Samples: 400, Source: FootprintSourceMeasured}
		sized := SizeLadder(spec, FootprintConfig{Resource: "model"}, []Footprint{row}, DefaultPolicy()).Apply(spec)
		if sized.FloorBytes != 0 || sized.Profile.Steps[1].AmountBytes != 0 {
			t.Fatalf("drift raised %s: %+v", label, sized)
		}
	}
	snap, attr := residentSnapshot(time.Now(), 8, map[string]int64{"model": 2})
	c := sizingSpec().toRequest("model").Claim(Verdict{Kind: VerdictDegrade})
	c.ClaimID = "voice"
	findings := Reconcile(context.Background(), snap, []CapacityClaim{c}, attr, DefaultPolicy(), nil)
	if len(findings) != 1 || findings[0].Class != FindingOverClaim {
		t.Fatalf("GPU use on CPU hidden: %+v", findings)
	}
	if free, ok := FreeCapacity(ResourceKindVRAM, nil, snap, []CapacityClaim{c}, DefaultPolicy(), time.Now()); !ok || free != 6*gib {
		t.Fatalf("unexpected GPU use disappeared: %d", free)
	}
}

func TestReclaimPaysDownPriorDeficitBeforeFundingANewGrant(t *testing.T) {
	now := time.Now()
	// Two GiB are over budget. The idle owner can give back six, leaving
	// four for the request. The device's ten measured GiB are foreign.
	c := whisperYieldClaim(8*gib, time.Hour, now)
	v := Decide(vramReq(4, 4, PriorityInteractive), snapshotWith(16, 10), []CapacityClaim{c}, DefaultPolicy(), now)
	if !v.Granted() || v.ReclaimBytes != 6*gib || v.Budgets[0].Deficit != 2*gib || v.Budgets[0].AfterReclaim != 4*gib {
		t.Fatalf("wrong deficit: %+v", v)
	}
	v = Decide(vramReq(5, 5, PriorityInteractive), snapshotWith(16, 10), []CapacityClaim{c}, DefaultPolicy(), now)
	if v.Kind != VerdictDeny || v.Refusal != "insufficient" {
		t.Fatalf("spent a deficit %+v", v)
	}
}

func TestDriverReserveAndForeignUseSurviveReclaim(t *testing.T) {
	now := time.Now()
	snap := snapshotWith(16, 10)
	snap.GPUs[0].VRAMReservedBytes = 512 << 20
	c := seenLoaded(whisperYieldClaim(8*gib, time.Hour, now), now)
	v := Decide(vramReq(6, 6, PriorityInteractive), snap, []CapacityClaim{c}, DefaultPolicy(), now)
	if !v.Granted() || v.ReclaimBytes != gib/2 || v.Budgets[0].Reserve != gib/2 || v.Budgets[0].Free != 11*gib/2 {
		t.Fatalf("lost driver reserve: %+v", v)
	}
	// A one-byte boundary distinguishes grantable capacity from raw unused VRAM.
	q := vramReq(6, 6, PriorityInteractive)
	q.NoReclaim = true
	q.PreferredBytes, q.FloorBytes = 11*gib/2, 11*gib/2
	if !Decide(q, snap, []CapacityClaim{c}, DefaultPolicy(), now).Granted() {
		t.Fatal("exact fit refused")
	}
	q.PreferredBytes++
	q.FloorBytes++
	if Decide(q, snap, []CapacityClaim{c}, DefaultPolicy(), now).Granted() {
		t.Fatal("spent driver's allocation")
	}
}

// A Python job can obscure absence but does not erase the exact worker
// already seen. Credit each byte only to its own claim, and do not turn a
// partial reading into permission to shrink the resident.
func TestUnknownWorkerPreservesOtherPositiveEvidence(t *testing.T) {
	ctx := context.Background()
	store, c, opts := demandFixture(t, 12, 4)
	snap := opts.Source.(StaticSource).Inventory
	snap.GPUProcesses = append(snap.GPUProcesses, hostinventory.GPUProcess{GPUIndex: 0, PID: 9012, ProcessName: "python", UsedBytes: uint64(2 * gib)})
	opts.Source = StaticSource{Inventory: snap}
	observed := ProjectGPUUsage(ctx, []CapacityClaim{c}, snap, opts.Attributor, opts.Clock())
	if observed[0].ObservedBytes != gib {
		t.Fatalf("expected the exact worker only, got %d", observed[0].ObservedBytes)
	}
	ao := AdmissionOptions{Source: opts.Source, Attributor: opts.Attributor, Clock: opts.Clock}
	probe, err := ProbeWork(ctx, store, Work{OwnerID: "image-tools:another", Priority: PriorityInteractive, NoReclaim: true, Parts: []Part{{ResourceKind: ResourceKindVRAM, Amount: 5 * gib}}}, ao)
	if err != nil || !probe.Verdict.Granted() || probe.Verdict.Budgets[0].Free != 5*gib {
		t.Fatalf("double-counted resident: %+v %v", probe, err)
	}
	got, err := SetResidentDemand(ctx, store, c.OwnerID, false, opts)
	if err != nil || !got.PendingIdle || got.AmountBytes != c.AmountBytes || got.ObservedAt != nil {
		t.Fatalf("partial reading lowered the grant or was recorded as a full footprint: %+v %v", got, err)
	}
}

// Rechecking a live worker for a strict managed start must not charge
// its process once as foreign use and again in the requested work budget.
func TestStrictResidentRestartRechecksOnlyMissingBudget(t *testing.T) {
	for _, tc := range []struct {
		name              string
		held, used, floor int64
		grant             bool
	}{
		{"full exact fit", 4, 9, 0, true}, {"retained exact fit", 2, 9, 0, true},
		{"full existing deficit", 4, 10, 0, false}, {"retained insufficient", 2, 10, 0, false},
		{"legacy full exact fit", 4, 9, 2, true}, {"legacy retained exact fit", 2, 9, 2, true},
		{"legacy retained insufficient", 2, 10, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			open, clk := admitTestStore(t)
			store, err := open(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			root := t.TempDir()
			writeResourceManifest(t, root, "voice", residentManifest)
			spec, _, err := LoadResourceClaimSpec(root, "voice")
			if err != nil {
				t.Fatal(err)
			}
			claim := spec.toRequest("voice").Claim(Verdict{Kind: VerdictGrant, GrantedBytes: tc.held * gib})
			claim.FloorBytes, claim.DegradeProfile.Steps[1].AmountBytes = tc.floor*gib, tc.floor*gib
			c, err := store.CreateClaim(ctx, claim, time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			snap, attr := residentSnapshot(clk(), 12, map[string]int64{"voice": 1})
			snap.GPUs[0].VRAMUsedBytes = uint64(tc.used * gib)
			opts := AdmitOptions{Root: root, ResourceName: "voice", NoReclaim: true, Source: StaticSource{Inventory: snap}, Attributor: attr, OpenStore: open, Clock: clk, EnforceEnv: EnforceOn}
			result, err := AdmitResource(ctx, opts)
			current, getErr := store.GetClaim(ctx, c.ClaimID)
			if getErr != nil || current.FloorBytes != tc.floor*gib || current.DegradeProfile.Steps[1].AmountBytes != tc.floor*gib {
				t.Fatalf("renewal replaced floor: %+v %v", current, getErr)
			}
			if tc.grant {
				if err != nil || result.ClaimCreated || result.ClaimID != c.ClaimID || result.ClaimBytes != 4*gib || current.AmountBytes != 4*gib || !result.Verdict.Granted() || len(result.Verdict.Budgets) != 1 || result.Verdict.Budgets[0].Requested != (4-tc.held)*gib {
					t.Fatalf("failed renewal: %+v err=%v current=%+v", result, err, current)
				}
			} else if !errors.As(err, new(*NoReclaimRefusal)) || current.AmountBytes != c.AmountBytes || current.Generation != c.Generation || current.Status != StatusGranted {
				t.Fatalf("refused renewal mutated its lease: %+v err=%v current=%+v", result, err, current)
			}
		})
	}
}

func TestLegacyResidentFloorIsStillReserved(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	t.Setenv("VROOLI_SOURCE_ROOT", root)
	writeResourceManifest(t, root, "voice", residentManifest)
	open, clock := admitTestStore(t)
	store, err := open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	spec, _, err := LoadResourceClaimSpec(root, "voice")
	if err != nil {
		t.Fatal(err)
	}
	claim := spec.toRequest("voice").Claim(Verdict{Kind: VerdictGrant, GrantedBytes: 4 * gib})
	claim.FloorBytes, claim.DegradeProfile.Steps[1].AmountBytes = 2*gib, 2*gib
	claim.ActivityState = ActivityActive
	created, err := store.CreateClaim(ctx, claim, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	snap, attr := residentSnapshot(clock(), 12, map[string]int64{"voice": 1})
	opts := AdmitOptions{Source: StaticSource{Inventory: snap}, Attributor: attr, Clock: clock}
	idle, err := SetResidentDemand(ctx, store, "voice", false, opts)
	if err != nil || idle.PendingIdle || idle.AmountBytes != 2*gib || idle.Status != StatusGranted || idle.Generation != created.Generation+1 {
		t.Fatalf("did not retain the floor: %+v %v", idle, err)
	}
	// Equality with the old CPU amount does not put the GPU worker on CPU.
	policy := DefaultPolicy()
	later := clock().Add(time.Hour)
	sizer := NewSizer(ctx, store, root, nil, policy)
	if view, _ := sizer.Claim(idle.CapacityClaim); view.Rung != FootprintRungDynamic || !strings.Contains(view.Note, "reacquire") {
		t.Fatalf("classified retained GPU as CPU: %+v", view)
	}
	if change, ok := sizer.Converge(idle.CapacityClaim, policy, later); ok {
		t.Fatalf("maintenance rewrote the retained budget: %+v", change)
	}
	if plan := PlanEscalation(PriorityInteractive, 1, []CapacityClaim{idle.CapacityClaim}, policy, later); plan.Satisfied || plan.FreedBytes != 0 {
		t.Fatalf("reclaimed below the stored floor: %+v", plan)
	}
	// A retained grant does not acquire a dynamic model owner's permission
	// to correct its floor from measurements alone.
	lateSnapshot, _ := residentSnapshot(later, 12, map[string]int64{"voice": 1})
	correction, err := AdmitResource(ctx, AdmitOptions{Root: root, ResourceName: "voice", NoReclaim: true, OpenStore: open,
		EnforceEnv: EnforceOn, Source: StaticSource{Inventory: lateSnapshot}, Attributor: attr, Clock: func() time.Time { return later },
		PreferredBytesOverride: gib, ObservedResidentBytes: gib, AllowIdleResidentShrink: true})
	if err != nil || correction.ClaimBytes != idle.AmountBytes {
		t.Fatalf("dynamic correction changed a retained floor: %+v %v", correction, err)
	}
	// Only 10 GiB are free. The missing two GiB for a wake cannot overlap
	// any part of the new job, even when actual device use is just one GiB.
	job := Work{OwnerID: "image-tools:still", Priority: PriorityInteractive, NoReclaim: true,
		Parts: []Part{{ResourceKind: ResourceKindVRAM, Amount: 8*gib + 1}}}
	admission, err := AdmitWork(ctx, store, job, AdmissionOptions{Source: opts.Source, Attributor: attr, Clock: clock})
	if err != nil || len(admission.Claims) != 1 || len(admission.Verdict.Budgets) != 1 || admission.Verdict.Budgets[0].Free != 10*gib {
		t.Fatalf("wrong room: %+v %v", admission, err)
	}
	if _, err := SetResidentDemand(ctx, store, "voice", true, opts); !errors.As(err, new(*NoReclaimRefusal)) {
		t.Fatalf("spent one byte of another grant: %v", err)
	}
	if kept, err := ResidentBudget(ctx, store, "voice"); err != nil || kept.Generation != idle.Generation || kept.AmountBytes != idle.AmountBytes {
		t.Fatalf("refusal changed the grant: %+v %v", kept, err)
	}
	if _, err := store.ReleaseClaim(ctx, admission.Claims[0].ClaimID); err != nil {
		t.Fatal(err)
	}
	active, err := SetResidentDemand(ctx, store, "voice", true, opts)
	if err != nil || active.AmountBytes != 4*gib || active.ActivityState != ActivityActive || active.FloorBytes != 2*gib {
		t.Fatalf("could not resume: %+v %v", active, err)
	}
}

func TestLegacyResidentRequiresTheMatchingOwnerDeclaration(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	t.Setenv("VROOLI_SOURCE_ROOT", root)
	writeResourceManifest(t, root, "voice", residentManifest)
	claim := func() CapacityClaim {
		spec := sizingSpec()
		spec.YieldWhenIdle = true
		spec.FloorBytes, spec.Profile.Steps[1].AmountBytes = gib, gib
		return spec.toRequest("voice").Claim(Verdict{Kind: VerdictGrant, GrantedBytes: spec.PreferredBytes})
	}
	if _, err := ResidentBudget(ctx, fakeClaimList{claim()}, "voice"); err != nil {
		t.Fatalf("valid sized grant rejected: %v", err)
	}
	for name, change := range map[string]func(*CapacityClaim){
		"wrong owner":      func(c *CapacityClaim) { c.OwnerID = "other" },
		"wrong GPU":        func(c *CapacityClaim) { c.GPUIndex = gpu(1) },
		"degraded":         func(c *CapacityClaim) { c.Status = StatusDegraded },
		"reserved":         func(c *CapacityClaim) { c.Status = StatusReserved },
		"held below floor": func(c *CapacityClaim) { c.AmountBytes = c.FloorBytes - 1 },
		"floor disagrees":  func(c *CapacityClaim) { c.FloorBytes-- },
		"no floor":         func(c *CapacityClaim) { c.FloorBytes = 0 },
		"wrong budget":     func(c *CapacityClaim) { c.PreferredBytes++ },
		"wrong model":      func(c *CapacityClaim) { c.DegradeProfile.Model.Name = "other" },
		"wrong verb":       func(c *CapacityClaim) { c.DegradeProfile.Apply.Verb = "other" },
		"wrong grace":      func(c *CapacityClaim) { c.IdleGrace = time.Hour },
		"wrong label":      func(c *CapacityClaim) { c.DegradeProfile.Steps[1].Label = "unloaded" },
		"extra step": func(c *CapacityClaim) {
			c.DegradeProfile.Steps = append(c.DegradeProfile.Steps, DegradeStep{Label: "unloaded"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := claim()
			change(&c)
			if _, err := ResidentBudget(ctx, fakeClaimList{c}, "voice"); !errors.Is(err, ErrInvalidClaim) {
				t.Fatalf("invalid grant accepted: %v", err)
			}
		})
	}
	for _, tc := range []struct{ name, manifest, label string }{
		{"unknown", "", "cpu"},
		{"unreadable", "{", "cpu"},
		{"positive CPU", strings.Replace(residentManifest, `"default_amount_bytes":0`, `"default_amount_bytes":1`, 1), "cpu"},
		{"unknown bytes", strings.Replace(residentManifest, `,"default_amount_bytes":0`, "", 1), "cpu"},
		{"arbitrary alternative", strings.Replace(residentManifest, `"cpu"`, `"small"`, 1), "small"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("VROOLI_SOURCE_ROOT", root)
			if tc.manifest != "" {
				writeResourceManifest(t, root, "voice", tc.manifest)
			}
			c := claim()
			c.DegradeProfile.Steps[1].Label = tc.label
			if _, err := ResidentBudget(ctx, fakeClaimList{c}, "voice"); err == nil {
				t.Fatal("trusted an unverified placement")
			}
		})
	}
}
