package capacity

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/testenv"
	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

// convergeFixture is one resident "model" (gpu 2 GiB, cpu 0) admitted on a
// ledger whose clock the test moves.
type convergeFixture struct {
	t     *testing.T
	ctx   context.Context
	root  string
	clk   *testenv.Clock
	open  func(context.Context) (AdmitStore, error)
	claim CapacityClaim
}

func newConvergeFixture(t *testing.T, manifest string) *convergeFixture {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	writeResourceManifest(t, root, "model", manifest)
	clk := testenv.NewClock(time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC))
	dbPath := filepath.Join(t.TempDir(), "capacity.db")
	open := func(ctx context.Context) (AdmitStore, error) {
		return NewSQLiteStore(ctx, Config{DBPath: dbPath, Clock: clk})
	}
	f := &convergeFixture{t: t, ctx: ctx, root: root, clk: clk, open: open}
	res, err := AdmitResource(ctx, AdmitOptions{Root: root, ResourceName: "model", Source: StaticSource{Inventory: snapshotWith(16, 0)}, OpenStore: open, Clock: clk.Now, EnforceEnv: EnforceAdvisory})
	if err != nil || res.ClaimBytes != 2*gib {
		t.Fatalf("admission = %+v, %v; want the declared 2 GiB", res, err)
	}
	f.claim = f.read(res.ClaimID)
	return f
}

func (f *convergeFixture) store() *SQLiteStore {
	f.t.Helper()
	store, err := f.open(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { store.Close() })
	return store.(*SQLiteStore)
}

func (f *convergeFixture) read(id string) CapacityClaim {
	f.t.Helper()
	claim, err := f.store().GetClaim(f.ctx, id)
	if err != nil {
		f.t.Fatal(err)
	}
	return claim
}

func (f *convergeFixture) report(state string) {
	f.t.Helper()
	claim := f.read(f.claim.ClaimID)
	if _, err := f.store().ReportActivity(f.ctx, claim.ClaimID, claim.Generation, state); err != nil {
		f.t.Fatal(err)
	}
}

func (f *convergeFixture) converge() []Convergence {
	f.t.Helper()
	store := f.store()
	policy, err := store.GetPolicy(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	out, err := ConvergeResidents(f.ctx, store, NewSizer(f.ctx, store, f.root, nil, policy), policy, f.clk.Now())
	if err != nil {
		f.t.Fatal(err)
	}
	return out
}

// The sweep sizes a live resident in place: it grows at once, and shrinks only
// once its owner has been idle past its grace. The claim keeps naming its rung.
func TestSweepConvergesAResidentToItsSizedRung(t *testing.T) {
	grace := DefaultPolicy().IdleGrace
	for _, tc := range []struct {
		name     string
		peak     int64
		activity string
		idleFor  time.Duration
		want     int64
	}{
		{"grows to a settled peak above the rung", 3 * gib, ActivityActive, 0, kernel.WithHeadroom(DefaultSizingHeadroomPct, 3*gib)},
		{"active work is not shrunk", gib, ActivityActive, 2 * grace, 2 * gib},
		{"idle within its grace is not shrunk", gib, ActivityIdle, grace / 2, 2 * gib},
		{"idle past its grace is shrunk", gib, ActivityIdle, grace + time.Second, kernel.WithHeadroom(DefaultSizingHeadroomPct, gib)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newConvergeFixture(t, sizingManifest)
			f.report(tc.activity)
			seedSizingLedger(t, f.open, tc.peak, 2)
			f.clk.Advance(tc.idleFor)

			f.converge()

			claim := f.read(f.claim.ClaimID)
			if claim.AmountBytes != tc.want || ClaimRung(claim) != "gpu" {
				t.Fatalf("claim = %d bytes at rung %q; want %d at gpu", claim.AmountBytes, ClaimRung(claim), tc.want)
			}
			if tc.want != 2*gib && (claim.PreferredBytes != tc.want || claim.DegradeProfile.Steps[0].AmountBytes != tc.want) {
				t.Fatalf("claim ladder = preferred %d, profile %+v; want the sized ladder stored with the amount", claim.PreferredBytes, claim.DegradeProfile)
			}
			if again := f.converge(); len(again) != 0 {
				t.Fatalf("second pass converged %+v; a converged claim must not churn", again)
			}
		})
	}
}

// Growing a resident to its measured size is bookkeeping, not a new demand:
// the use is already attributed to the claim and counted as occupied, so the
// pool's free capacity does not move. (With headroom, only the headroom above
// the current use is newly reserved.)
func TestConvergenceGrowthDoesNotChangeOccupiedCapacity(t *testing.T) {
	f := newConvergeFixture(t, sizingManifest)
	store := f.store()
	if _, err := store.SetPolicyKey(f.ctx, "sizing_headroom", "0"); err != nil {
		t.Fatal(err)
	}
	seedSizingLedger(t, f.open, 3*gib, 2)
	if _, err := store.RecordObserved(f.ctx, f.claim.ClaimID, 3*gib, 3*gib, f.clk.Now(), nil); err != nil {
		t.Fatal(err)
	}
	policy, err := store.GetPolicy(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	host := snapshotWith(16, 3)
	free := func() int64 {
		t.Helper()
		ledger, err := store.ListClaims(f.ctx, ClaimFilter{Statuses: ActiveClaimStatuses()})
		if err != nil {
			t.Fatal(err)
		}
		amount, ok := FreeCapacity(ResourceKindVRAM, gpu(0), host, ledger, policy, f.clk.Now())
		if !ok {
			t.Fatal("pool not sensed")
		}
		return amount
	}
	before := free()

	if got := f.converge(); len(got) != 1 || got[0].AmountBytes != 3*gib {
		t.Fatalf("converged %+v; want the claim grown to its measured 3 GiB", got)
	}
	if after := free(); after != before {
		t.Fatalf("free capacity %d -> %d; growing a claim to the use it already has must not change it", before, after)
	}
}

// A convergence keeps the rung, so it keeps the amount clock: footprint
// recording goes on at once instead of waiting out a fresh dwell every time
// the evidence moves the amount.
func TestConvergedClaimKeepsRecordingItsFootprint(t *testing.T) {
	f := newConvergeFixture(t, sizingManifest)
	f.report(ActivityActive)
	seedSizingLedger(t, f.open, 3*gib, 2)
	store := f.store()
	policy, err := store.GetPolicy(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	f.clk.Advance(policy.DegradeDebounce + time.Second)
	if got := f.converge(); len(got) != 1 {
		t.Fatalf("converged %+v; want the claim grown", got)
	}
	claim := f.read(f.claim.ClaimID)
	if claim.AmountChangedAt == nil || !claim.AmountChangedAt.Equal(*f.claim.AmountChangedAt) {
		t.Fatalf("amount clock %v -> %v; a convergence is the same rung and must keep it", f.claim.AmountChangedAt, claim.AmountChangedAt)
	}

	sizer := NewSizer(f.ctx, store, f.root, nil, policy)
	snap := snapshotWithProcs(hostinventory.GPUProcess{GPUIndex: 0, PID: 4242, ProcessName: "model", UsedBytes: uint64(3 * gib)})
	attr := fakeAttributor{4242: {OwnerKind: OwnerKindResource, OwnerID: "model"}}
	if n := SampleObservedUsageWithFootprints(f.ctx, store, []CapacityClaim{claim}, snap, attr, policy, f.clk.Now(), sizer.Resolver()); n != 1 {
		t.Fatalf("sampled %d claims, want 1", n)
	}
	rows, err := store.ListFootprints(f.ctx, FootprintFilter{Resource: "model", Rung: "gpu"})
	if err != nil || len(rows) != 1 || rows[0].Samples != 3 {
		t.Fatalf("footprints = %+v, %v; want the sample after convergence recorded on gpu (3 samples)", rows, err)
	}
}

// A claim without a profile is named by the labels a ladder without a profile
// has: "preferred" and "floor". A resource that declares a profile keeps an
// exact owner amount as dynamic.
func TestClaimWithoutAProfileIsNamedPreferredOrFloor(t *testing.T) {
	for _, tc := range []struct {
		amount int64
		want   string
	}{
		{2 * gib, "preferred"},
		{gib, "floor"},
		{3 * gib / 2, FootprintRungDynamic},
	} {
		c := CapacityClaim{OwnerKind: OwnerKindResource, OwnerID: "ram-model", AmountBytes: tc.amount, PreferredBytes: 2 * gib, FloorBytes: gib}
		if got := ClaimRung(c); got != tc.want {
			t.Fatalf("ClaimRung(%d of 2 GiB/1 GiB) = %q, want %q", tc.amount, got, tc.want)
		}
	}

	noProfile := ResourceClaimSpec{ResourceKind: ResourceKindRAM, PreferredBytes: 2 * gib, FloorBytes: gib}
	profiled := sizingSpec()
	sizer := Sizer{Manifests: []DeclaredResource{{Name: "ram-model", Claim: &noProfile}, {Name: "model", Claim: &profiled}}, ChoicesKnown: true}
	ram := CapacityClaim{OwnerKind: OwnerKindResource, OwnerID: "ram-model", ResourceKind: ResourceKindRAM, AmountBytes: 2 * gib, PreferredBytes: 2 * gib, FloorBytes: gib}
	if identity, err := sizer.Resolver()(ram); err != nil || identity.Rung != "preferred" {
		t.Fatalf("resolver(no-profile claim) = %+v, %v; want rung preferred", identity, err)
	}
	exact := CapacityClaim{OwnerKind: OwnerKindResource, OwnerID: "model", ResourceKind: ResourceKindVRAM, AmountBytes: 5 * gib, PreferredBytes: 5 * gib, FloorBytes: 5 * gib}
	if identity, err := sizer.Resolver()(exact); err != nil || identity.Rung != FootprintRungDynamic {
		t.Fatalf("resolver(exact owner claim) = %+v, %v; want dynamic", identity, err)
	}
}

// A resource without a profile is measured and sized like any other: its
// footprint is recorded under "preferred" and the sweep converges its claim.
func TestResourceWithoutAProfileIsMeasuredAndSized(t *testing.T) {
	f := newConvergeFixture(t, `{"acceleration":{"backends":["cuda","cpu"],"cuda":{},"cpu":{},"claim":{"resource_kind":"vram","default_preferred_bytes":2147483648,"floor_bytes":0,"default_priority":"service","confidence":"estimated"}}}`)
	if ClaimRung(f.claim) != "preferred" {
		t.Fatalf("admitted claim rung = %q, want preferred", ClaimRung(f.claim))
	}
	store := f.store()
	policy, err := store.GetPolicy(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetPolicyKey(f.ctx, "sizing_settle_samples", "1"); err != nil {
		t.Fatal(err)
	}
	f.clk.Advance(policy.DegradeDebounce + time.Second)
	snap := snapshotWithProcs(hostinventory.GPUProcess{GPUIndex: 0, PID: 4242, ProcessName: "model", UsedBytes: uint64(3 * gib)})
	attr := fakeAttributor{4242: {OwnerKind: OwnerKindResource, OwnerID: "model"}}
	if n := SampleObservedUsageWithFootprints(f.ctx, store, []CapacityClaim{f.claim}, snap, attr, policy, f.clk.Now(), NewSizer(f.ctx, store, f.root, nil, policy).Resolver()); n != 1 {
		t.Fatalf("sampled %d claims, want 1", n)
	}
	rows, err := store.ListFootprints(f.ctx, FootprintFilter{Resource: "model"})
	if err != nil || len(rows) != 1 || rows[0].Rung != "preferred" {
		t.Fatalf("footprints = %+v, %v; want one row on preferred", rows, err)
	}
	f.converge()
	if claim := f.read(f.claim.ClaimID); claim.AmountBytes != kernel.WithHeadroom(DefaultSizingHeadroomPct, 3*gib) || ClaimRung(claim) != "preferred" {
		t.Fatalf("claim = %d at %q; want the measured size at preferred", claim.AmountBytes, ClaimRung(claim))
	}
}

// An owner that names a rung, such as the model an Ollama reservation loads,
// gets the ledger's sized amount for it. The declared figure is the ladder's
// amount for that label, or the owner's estimate for a label the ladder lacks.
func TestOwnerRungIsSizedFromItsFootprint(t *testing.T) {
	const manifest = `{"acceleration":{"backends":["cuda","cpu"],"cuda":{},"cpu":{},"claim":{"resource_kind":"vram","default_preferred_bytes":6442450944,"floor_bytes":0,"default_priority":"service","confidence":"estimated","profile":{"steps":[{"label":"m:4b","default_amount_bytes":6442450944},{"label":"cpu","default_amount_bytes":0}]}}}}`
	for _, tc := range []struct {
		name     string
		rung     string
		estimate int64
		peak     int64 // zero: no footprint
		want     int64
		basis    kernel.Basis
	}{
		{"a settled footprint above the estimate sets it", "m:4b", 6 * gib, 10 * gib, kernel.WithHeadroom(DefaultSizingHeadroomPct, 10*gib), kernel.Measured},
		{"no footprint keeps the estimate", "m:4b", 6 * gib, 0, 6 * gib, kernel.Sourced},
		{"a seed-equal row keeps the estimate", "m:4b", 6 * gib, 6 * gib, 6 * gib, kernel.Sourced},
		{"the ladder's figure is the declared one, so a seed of it is recognised", "m:4b", 6*gib + 1, 6 * gib, 6 * gib, kernel.Sourced},
		{"a model the ladder lacks uses the owner's estimate", "m:8b", 4 * gib, 5 * gib, kernel.WithHeadroom(DefaultSizingHeadroomPct, 5*gib), kernel.Measured},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			root := t.TempDir()
			writeResourceManifest(t, root, "ollama", manifest)
			open, _ := admitTestStore(t)
			store, err := open(ctx)
			if err != nil {
				t.Fatal(err)
			}
			sqlite := store.(*SQLiteStore)
			if _, err := sqlite.SetPolicyKey(ctx, "sizing_settle_samples", "2"); err != nil {
				t.Fatal(err)
			}
			for i := 0; tc.peak > 0 && i < 2; i++ {
				if _, err := sqlite.RecordFootprint(ctx, FootprintObservation{Resource: "ollama", Rung: tc.rung, Bytes: tc.peak, Source: FootprintSourceMeasured}); err != nil {
					t.Fatal(err)
				}
			}
			store.Close()

			rung, unresolved, err := SizeOwnerRung(ctx, SizeOwnerRungOptions{Root: root, Resource: "ollama", Rung: tc.rung, Estimate: tc.estimate, OpenStore: open})
			if err != nil || unresolved != "" || rung.AmountBytes != tc.want || rung.Basis != tc.basis {
				t.Fatalf("SizeOwnerRung = %+v, %q, %v; want %d (%s)", rung, unresolved, err, tc.want, tc.basis)
			}
		})
	}
}
