package capacity

import (
	"context"
	"errors"
	"testing"

	"github.com/vrooli/vrooli/internal/hostinventory"
)

// A 16 GiB host with five resident services and two loaded language models.
// Use the byte figures recorded together at an actual Image Tools refusal.
// Preserve the speaker's unexpected GPU use and the dynamic owner's excess.
// Only the three services whose next work we can guard participate in this
// replay. No test needs a real GPU, a live ledger or a resource restart.
func TestSharedGPUReplaysImageGenerationUnderContention(t *testing.T) {
	const mib = int64(1 << 20)
	ctx := context.Background()
	open, clock := admitTestStore(t)
	store, err := open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	root := findAdmissionRepoRoot(t)
	t.Setenv("VROOLI_SOURCE_ROOT", root)
	owners := []struct {
		name                   string
		grant, observed, floor int64
		fenced                 bool
	}{
		{"speaker-verification", 1914699776, 1660 * mib, 0, false},
		{"ollama", 4361237298, 4720 * mib, 0, false},
		{"whisper", 3492596941, 837 * mib, 0, true},
		{"kokoro", 3762500404, 2044 * mib, 1049624576, true},
		{"reranker", 2145386496, 1380 * mib, 1591738368, true},
	}
	snap, attr := snapshotWithProcs(), fakeAttributor{}
	snap.FieldProvenance = map[string]hostinventory.Provenance{"gpu_processes": {ObservedAt: clock()}}
	snap.GPUs[0].VRAMBytes = 16376 << 20
	snap.GPUs[0].VRAMUsedBytes = 11203 << 20
	snap.GPUs[0].VRAMReservedBytes = 440 << 20
	for i, owner := range owners {
		pid := 9000 + i
		attr[pid] = Attribution{OwnerID: owner.name}
		snap.GPUProcesses = append(snap.GPUProcesses, hostinventory.GPUProcess{
			PID: pid, ProcessName: owner.name, UsedBytes: uint64(owner.observed),
		})
		c := residentClaim(owner.name)
		c.AmountBytes, c.PreferredBytes, c.FloorBytes = owner.grant, owner.grant, 0
		c.ActivityState = ActivityIdle
		if owner.fenced {
			// Preserve the old controller's positive CPU/unloaded floors
			// on the real profiles, including each owner's idle policy.
			spec, found, err := LoadResourceClaimSpec(root, owner.name)
			if err != nil || !found || spec.Profile == nil || len(spec.Profile.Steps) < 2 {
				t.Fatalf("load %s: %v", owner.name, err)
			}
			spec.PreferredBytes, spec.FloorBytes = owner.grant, owner.floor
			spec.Profile.Steps[0].AmountBytes = owner.grant
			spec.Profile.Steps[1].AmountBytes = owner.floor
			c = spec.toRequest(owner.name).Claim(Verdict{Kind: VerdictGrant, GrantedBytes: owner.grant})
		}
		if _, err := store.CreateClaim(ctx, c, DefaultHeartbeatTTL); err != nil {
			t.Fatal(err)
		}
	}
	opts := AdmitOptions{Source: StaticSource{Inventory: snap}, Attributor: attr, Clock: clock}
	ao := AdmissionOptions{Source: opts.Source, Attributor: opts.Attributor, Clock: clock}
	job := Work{OwnerID: "image-tools:generate", Priority: PriorityInteractive, NoReclaim: true,
		Parts: []Part{{ResourceKind: ResourceKindVRAM, Amount: 3584 * mib}}}
	before, err := ProbeWork(ctx, store, job, ao)
	if err != nil || before.Verdict.Granted() || len(before.Verdict.Budgets) != 1 {
		t.Fatalf("initial check: %+v %v", before, err)
	}
	b := before.Verdict.Budgets[0]
	if b.Free != 0 || b.Deficit != 143654913 || b.Unobserved != 5106565121 || b.Observed != 11203*mib {
		t.Fatalf("lost live shortfall or double counted an owner: %+v", b)
	}
	t.Logf("before %+v", b)
	for _, owner := range owners {
		if !owner.fenced {
			continue
		}
		budget, err := ResidentBudget(ctx, store, owner.name)
		if err != nil || budget.AmountBytes != owner.grant || budget.FloorBytes != owner.floor {
			t.Fatalf("preflight %s: %+v %v", owner.name, budget, err)
		}
		c, err := SetResidentDemand(ctx, store, owner.name, false, opts)
		if err != nil || c.AmountBytes < max(owner.observed, owner.floor) || c.PreferredBytes != owner.grant ||
			c.FloorBytes != owner.floor || c.DegradeProfile.Steps[1].AmountBytes != owner.floor || c.Generation != budget.Generation+1 {
			t.Fatalf("fenced idle %s: %+v %v", owner.name, c, err)
		}
		t.Logf("%s held %d of %d while idle", owner.name, c.AmountBytes, owner.grant)
	}
	got, err := AdmitWork(ctx, store, job, ao)
	if err != nil || !got.Verdict.Granted() || len(got.Verdict.Budgets) != 1 || len(got.Claims) != 1 || got.Claims[0].AmountBytes != 3584*mib {
		t.Fatalf("streamed job did not fit: %+v %v", got, err)
	}
	b = got.Verdict.Budgets[0]
	if b.Free != 4342048357 || b.Deficit != 0 || b.Observed != 11203*mib || b.Reserve != 440*mib {
		t.Fatalf("unexpected idle budget: %+v", b)
	}
	t.Logf("before image grant %+v", b)
	// The small burst fits alongside the image. A second larger one must
	// wait until release. Its refusal cannot modify any existing promise.
	if _, err := SetResidentDemand(ctx, store, "reranker", true, opts); err != nil {
		t.Fatalf("small burst refused: %v", err)
	}
	var busy *NoReclaimRefusal
	if _, err := SetResidentDemand(ctx, store, "whisper", true, opts); !errors.As(err, &busy) {
		t.Fatalf("spent the image's reservation: %v", err)
	}
	if _, err := store.ReleaseClaim(ctx, got.Claims[0].ClaimID); err != nil {
		t.Fatal(err)
	}
	if _, err := SetResidentDemand(ctx, store, "whisper", true, opts); err != nil {
		t.Fatalf("no wake after release: %v", err)
	}
}
