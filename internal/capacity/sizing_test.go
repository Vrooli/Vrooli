package capacity

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

// sizingManifest declares one GPU resource with a two-rung ladder: gpu at
// 2 GiB and cpu at 0.
const sizingManifest = `{"acceleration":{"backends":["cuda","cpu"],"cuda":{},"cpu":{},"claim":{"resource_kind":"vram","default_preferred_bytes":2147483648,"floor_bytes":0,"default_priority":"service","confidence":"estimated","profile":{"steps":[{"label":"gpu","default_amount_bytes":2147483648},{"label":"cpu","default_amount_bytes":0}]}}}}`

func sizingSpec() ResourceClaimSpec {
	return ResourceClaimSpec{ResourceKind: ResourceKindVRAM, PreferredBytes: 2 * gib, Priority: "service", Profile: &DegradeProfile{Steps: []DegradeStep{{Label: "gpu", AmountBytes: 2 * gib}, {Label: "cpu", AmountBytes: 0}}}}
}

func TestSizeLadderDerivesEachRungFromItsEvidence(t *testing.T) {
	config := FootprintConfig{Resource: "model"}
	policy := DefaultPolicy()
	settled := int64(policy.SizingSettleSamples)
	row := func(peak, samples int64, source string) []Footprint {
		return []Footprint{{Resource: "model", Rung: "gpu", PeakBytes: peak, Samples: samples, Source: source}}
	}
	for _, tc := range []struct {
		name       string
		footprints []Footprint
		want       int64
		basis      kernel.Basis
	}{
		{"settled above declared raises to peak plus headroom", row(3*gib, settled, FootprintSourceMeasured), kernel.WithHeadroom(DefaultSizingHeadroomPct, 3*gib), kernel.Measured},
		{"settled below declared lowers to peak plus headroom", row(gib, settled, FootprintSourceMeasured), kernel.WithHeadroom(DefaultSizingHeadroomPct, gib), kernel.Measured},
		{"unsettled below declared keeps declared", row(gib, settled-1, FootprintSourceMeasured), 2 * gib, kernel.Sourced},
		{"unsettled above declared raises", row(3*gib, 1, FootprintSourceMeasured), kernel.WithHeadroom(DefaultSizingHeadroomPct, 3*gib), kernel.Sourced},
		{"manifest default is not a measurement", row(5*gib, settled, FootprintSourceManifestDefault), 2 * gib, kernel.Sourced},
		{"a peak equal to the declared amount is a seed, not a measurement", row(2*gib, settled, FootprintSourceMeasured), 2 * gib, kernel.Sourced},
		{"no footprint keeps declared", nil, 2 * gib, kernel.Sourced},
		{"another GPU does not bleed in", []Footprint{{Resource: "model", Rung: "gpu", GPUIndex: 1, PeakBytes: 5 * gib, Samples: settled, Source: FootprintSourceMeasured}}, 2 * gib, kernel.Sourced},
		{"another tunables key does not bleed in", []Footprint{{Resource: "model", Rung: "gpu", TunablesKey: "slots=4", PeakBytes: 5 * gib, Samples: settled, Source: FootprintSourceMeasured}}, 2 * gib, kernel.Sourced},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ladder := SizeLadder(sizingSpec(), config, tc.footprints, policy)
			gpu, ok := ladder.Rung("gpu")
			if !ok || gpu.AmountBytes != tc.want || gpu.Basis != tc.basis || gpu.DeclaredBytes != 2*gib {
				t.Fatalf("gpu rung = %+v, want amount %d basis %s declared %d", gpu, tc.want, tc.basis, 2*gib)
			}
			seed := len(tc.footprints) == 1 && tc.footprints[0].Source == FootprintSourceMeasured && tc.footprints[0].PeakBytes == 2*gib
			if gpu.SeedEqual != seed {
				t.Fatalf("gpu rung seed_equal = %t, want %t", gpu.SeedEqual, seed)
			}
			sized := ladder.Apply(sizingSpec())
			if sized.PreferredBytes != tc.want || sized.Profile.Steps[0].AmountBytes != tc.want || sizingSpec().Profile.Steps[0].AmountBytes != 2*gib {
				t.Fatalf("applied spec = %+v; want preferred and gpu step %d without mutating the declaration", sized, tc.want)
			}
		})
	}
}

// A tunable that scales the footprint is part of its identity. Without
// operator state the configuration is unknown and is never guessed.
func TestSizerNeverGuessesATunableConfiguration(t *testing.T) {
	spec := sizingSpec()
	manifests := []DeclaredResource{{Name: "model", Claim: &spec, Tunables: []DeclaredCapacityTunable{{Name: "slots", Type: "integer", Default: float64(1)}}}}
	footprints := []Footprint{{Resource: "model", Rung: "gpu", TunablesKey: "slots=1", PeakBytes: 3 * gib, Samples: DefaultSizingSettleSamples, Source: FootprintSourceMeasured}}

	unknown := Sizer{Manifests: manifests, Footprints: footprints, Policy: DefaultPolicy()}.Ladder("model", nil, spec)
	if unknown.Unresolved == "" || unknown.Rungs[0].AmountBytes != 2*gib || unknown.Rungs[0].Basis != kernel.Sourced {
		t.Fatalf("ladder without operator state = %+v; want declared amounts and a reason", unknown)
	}
	known := Sizer{Manifests: manifests, Choices: map[string]FitResourceChoice{}, ChoicesKnown: true, Footprints: footprints, Policy: DefaultPolicy()}.Ladder("model", nil, spec)
	if known.Unresolved != "" || known.Rungs[0].AmountBytes != kernel.WithHeadroom(DefaultSizingHeadroomPct, 3*gib) {
		t.Fatalf("ladder with operator defaults = %+v; want the slots=1 footprint", known)
	}
	other := Sizer{Manifests: manifests, Choices: map[string]FitResourceChoice{"model": {Tunables: map[string]any{"slots": float64(4)}}}, ChoicesKnown: true, Footprints: footprints, Policy: DefaultPolicy()}.Ladder("model", nil, spec)
	if other.Rungs[0].AmountBytes != 2*gib {
		t.Fatalf("ladder with slots=4 = %+v; want declared, the slots=1 footprint is another configuration", other)
	}
}

// seedSizingLedger opens the admission test ledger, lowers the settle count to
// two samples and records one footprint for the gpu rung.
func seedSizingLedger(t *testing.T, open func(context.Context) (AdmitStore, error), peak int64, samples int) {
	t.Helper()
	ctx := context.Background()
	store, err := open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	sqlite := store.(*SQLiteStore)
	if _, err := sqlite.SetPolicyKey(ctx, "sizing_settle_samples", "2"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < samples; i++ {
		if _, err := sqlite.RecordFootprint(ctx, FootprintObservation{Resource: "model", Rung: "gpu", Bytes: peak, Source: FootprintSourceMeasured}); err != nil {
			t.Fatal(err)
		}
	}
}

// Fit, lifecycle admission and the claim view read one sizing rule, so for the
// same evidence they agree on the amount.
func TestFitAdmissionAndViewAgreeOnTheSizedAmount(t *testing.T) {
	for _, tc := range []struct {
		name    string
		peak    int64
		samples int
		want    int64
		basis   kernel.Basis
	}{
		{"settled above declared", 3 * gib, 2, kernel.WithHeadroom(DefaultSizingHeadroomPct, 3*gib), kernel.Measured},
		{"settled below declared", gib, 2, kernel.WithHeadroom(DefaultSizingHeadroomPct, gib), kernel.Measured},
		{"unsettled below declared", gib, 1, 2 * gib, kernel.Sourced},
		{"unsettled above declared", 3 * gib, 1, kernel.WithHeadroom(DefaultSizingHeadroomPct, 3*gib), kernel.Sourced},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			root := t.TempDir()
			writeResourceManifest(t, root, "model", sizingManifest)
			open, clk := admitTestStore(t)
			seedSizingLedger(t, open, tc.peak, tc.samples)

			res, err := AdmitResource(ctx, AdmitOptions{Root: root, ResourceName: "model", Source: StaticSource{Inventory: snapshotWith(16, 0)}, OpenStore: open, Clock: clk, EnforceEnv: EnforceAdvisory})
			if err != nil || res.ClaimBytes != tc.want {
				t.Fatalf("admission = %+v, %v; want claim of %d", res, err, tc.want)
			}

			store, err := open(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			policy, err := store.GetPolicy(ctx)
			if err != nil {
				t.Fatal(err)
			}
			sizer := NewSizer(ctx, store, root, nil, policy)
			claim, err := store.GetClaim(ctx, res.ClaimID)
			if err != nil {
				t.Fatal(err)
			}
			view, ok := sizer.Claim(claim)
			if !ok || view.SizedBytes != tc.want || view.Basis != tc.basis || view.Rung != "gpu" || view.DeclaredBytes != 2*gib {
				t.Fatalf("claim view sizing = %+v; want gpu at %d (%s), declared %d", view, tc.want, tc.basis, 2*gib)
			}

			enabled := true
			fit := Fit(FitMachine{VRAMBytes: 16 * gib, UsableBytes: 16 * gib, Backends: []string{"cuda", "cpu"}},
				FitState{Resources: map[string]FitResourceChoice{"model": {Enabled: &enabled}}}, sizer.Manifests, sizer.Footprints, policy)
			if fit.StaticBytes != tc.want {
				t.Fatalf("fit static bytes = %d, want %d", fit.StaticBytes, tc.want)
			}
		})
	}
}

// Re-admission converges a claim to its sized amount by the rule the sweep
// uses: it grows at once and shrinks only once its owner has been idle past
// its grace, so running work is never shrunk.
func TestReadmissionConvergesWithoutShrinkingActiveWork(t *testing.T) {
	grace := DefaultPolicy().IdleGrace
	for _, tc := range []struct {
		name     string
		activity string
		idleFor  time.Duration
		peak     int64
		want     int64
		replaced bool
	}{
		{"active claim is not shrunk", ActivityActive, 2 * grace, gib, 2 * gib, false},
		{"idle claim within its grace is not shrunk", ActivityIdle, grace / 2, gib, 2 * gib, false},
		{"idle claim past its grace is shrunk to its sized amount", ActivityIdle, grace + time.Second, gib, kernel.WithHeadroom(DefaultSizingHeadroomPct, gib), true},
		{"active claim grows", ActivityActive, 0, 3 * gib, kernel.WithHeadroom(DefaultSizingHeadroomPct, 3*gib), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newConvergeFixture(t, sizingManifest)
			f.report(tc.activity)
			seedSizingLedger(t, f.open, tc.peak, 2)
			f.clk.Advance(tc.idleFor)

			second, err := AdmitResource(f.ctx, AdmitOptions{Root: f.root, ResourceName: "model", Source: StaticSource{Inventory: snapshotWith(16, 0)}, OpenStore: f.open, Clock: f.clk.Now, EnforceEnv: EnforceAdvisory})
			if err != nil || second.ClaimBytes != tc.want || (second.ClaimID != f.claim.ClaimID) != tc.replaced {
				t.Fatalf("re-admission = %+v, %v; want %d bytes, replaced=%t", second, err, tc.want, tc.replaced)
			}
		})
	}
}

// An admission whose footprints cannot be read is sized from declared amounts
// and says so.
func TestAdmissionSaysWhenItCannotSize(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	writeResourceManifest(t, root, "model", `{"acceleration":{"backends":["cuda","cpu"],"cuda":{},"cpu":{},"capacity":{"tunables":[{"name":"slots","type":"integer","default":1}]},"claim":{"resource_kind":"vram","default_preferred_bytes":2147483648,"floor_bytes":0,"default_priority":"service","confidence":"estimated"}}}`)
	open, clk := admitTestStore(t)
	res, err := AdmitResource(ctx, AdmitOptions{Root: root, ResourceName: "model", Source: StaticSource{Inventory: snapshotWith(16, 0)}, OpenStore: open, Clock: clk, EnforceEnv: EnforceAdvisory})
	if err != nil || res.ClaimBytes != 2*gib {
		t.Fatalf("admission = %+v, %v; want the declared 2 GiB", res, err)
	}
	found := false
	for _, warning := range res.Verdict.Warnings {
		found = found || strings.Contains(warning, "sized from declared amounts") && strings.Contains(warning, "slots")
	}
	if !found {
		t.Fatalf("warnings = %v; want the reason sizing could not read footprints", res.Verdict.Warnings)
	}
}

// The footprint list marks a seed-equal row by the rung's declared amount, so
// an operator sees which rows sizing ignores.
func TestSizerMarksSeedEqualFootprintRows(t *testing.T) {
	spec := sizingSpec()
	sizer := Sizer{Manifests: []DeclaredResource{{Name: "model", Claim: &spec}}}
	for _, tc := range []struct {
		row  Footprint
		want bool
	}{
		{Footprint{Resource: "model", Rung: "gpu", PeakBytes: 2 * gib}, true},
		{Footprint{Resource: "model", Rung: "gpu", PeakBytes: 2*gib + 1}, false},
		{Footprint{Resource: "model", Rung: "cpu", PeakBytes: gib}, false},
		{Footprint{Resource: "other", Rung: "gpu", PeakBytes: 2 * gib}, false},
	} {
		if got := sizer.SeedEqual(tc.row); got != tc.want {
			t.Fatalf("SeedEqual(%+v) = %t, want %t", tc.row, got, tc.want)
		}
	}
}

// A footprint is recorded only once a claim has held its rung for the degrade
// debounce: right after a rung change the process is still unloading or
// loading, and its use belongs to neither rung.
func TestFootprintWaitsUntilTheClaimHasHeldItsRung(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	store, clk := holderTestStore(t, start)
	policy := DefaultPolicy()
	policy.DegradeDebounce = time.Minute
	profile := &DegradeProfile{Steps: []DegradeStep{{Label: "full", AmountBytes: 4 * gib}, {Label: "small", AmountBytes: 2 * gib}}}
	claim, err := store.CreateClaim(ctx, CapacityClaim{OwnerKind: OwnerKindResource, OwnerID: "model", ResourceKind: ResourceKindVRAM, GPUIndex: gpu(0),
		AmountBytes: 4 * gib, PreferredBytes: 4 * gib, FloorBytes: 2 * gib, Priority: PriorityService, Status: StatusGranted, ActivityState: ActivityIdle, DegradeProfile: profile}, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	attr := fakeAttributor{4242: {OwnerKind: OwnerKindResource, OwnerID: "model"}}
	resolver := func(c CapacityClaim) (FootprintIdentity, error) {
		return FootprintIdentity{Resource: "model", Rung: ClaimRung(c)}, nil
	}
	sample := func(used int64) {
		t.Helper()
		current, err := store.GetClaim(ctx, claim.ClaimID)
		if err != nil {
			t.Fatal(err)
		}
		snap := snapshotWithProcs(hostinventory.GPUProcess{GPUIndex: 0, PID: 4242, ProcessName: "model", UsedBytes: uint64(used)})
		if n := SampleObservedUsageWithFootprints(ctx, store, []CapacityClaim{current}, snap, attr, policy, clk.Now(), resolver); n != 1 {
			t.Fatalf("sampled %d claims, want 1", n)
		}
	}
	rungs := func() map[string]int64 {
		t.Helper()
		rows, err := store.ListFootprints(ctx, FootprintFilter{Resource: "model"})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]int64{}
		for _, row := range rows {
			out[row.Rung] = row.PeakBytes
		}
		return out
	}

	sample(3 * gib)
	if got := rungs(); len(got) != 0 {
		t.Fatalf("footprints right after creation = %v, want none", got)
	}
	clk.Advance(time.Minute)
	sample(3 * gib)
	if got := rungs(); len(got) != 1 || got["full"] != 3*gib {
		t.Fatalf("footprints after the dwell = %v, want full at 3 GiB", got)
	}

	current, err := store.GetClaim(ctx, claim.ClaimID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.DegradeClaim(ctx, current.ClaimID, current.Generation, "small", 2*gib); err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Second)
	sample(3 * gib) // the full rung is still unloading
	if got := rungs(); len(got) != 1 || got["small"] != 0 {
		t.Fatalf("footprints right after the degrade = %v, want nothing for small", got)
	}
	// An activity report mid-dwell moves updated_at but not the amount clock,
	// so the dwell still counts from the degrade.
	clk.Advance(30 * time.Second)
	current, err = store.GetClaim(ctx, claim.ClaimID)
	if err == nil {
		_, err = store.ReportActivity(ctx, current.ClaimID, current.Generation, ActivityActive)
	}
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(30 * time.Second)
	sample(gib + gib/2)
	if got := rungs(); got["small"] != gib+gib/2 || got["full"] != 3*gib {
		t.Fatalf("footprints after the dwell on small = %v, want small at 1.5 GiB and full unchanged", got)
	}
}

// A sized claim keeps the sized ladder in its stored profile, so its rung is
// named by that ladder: re-admission, the resolver and the claim view all say
// the declared label, never "dynamic".
func TestSizedClaimIsNamedByItsSizedRung(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	writeResourceManifest(t, root, "model", sizingManifest)
	open, clk := admitTestStore(t)
	seedSizingLedger(t, open, gib, 2)
	want := kernel.WithHeadroom(DefaultSizingHeadroomPct, gib)
	opts := AdmitOptions{Root: root, ResourceName: "model", Source: StaticSource{Inventory: snapshotWith(16, 0)}, OpenStore: open, Clock: clk, EnforceEnv: EnforceAdvisory}
	first, err := AdmitResource(ctx, opts)
	if err != nil || first.ClaimBytes != want || first.ClaimBytes == 2*gib {
		t.Fatalf("admission = %+v, %v; want the sized %d", first, err, want)
	}
	second, err := AdmitResource(ctx, opts)
	if err != nil || second.ClaimID != first.ClaimID || second.Verdict.Step != "gpu" {
		t.Fatalf("re-admission = %+v, %v; want the same claim reused at rung gpu", second, err)
	}
	store, err := open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	claim, err := store.GetClaim(ctx, first.ClaimID)
	if err != nil {
		t.Fatal(err)
	}
	if rung := ClaimRung(claim); rung != "gpu" {
		t.Fatalf("ClaimRung(sized claim at %d) = %q, want gpu", claim.AmountBytes, rung)
	}
	policy, err := store.GetPolicy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sizer := NewSizer(ctx, store, root, nil, policy)
	identity, err := sizer.Resolver()(claim)
	if err != nil || identity.Rung != "gpu" {
		t.Fatalf("resolver = %+v, %v; want rung gpu", identity, err)
	}
	if view, ok := sizer.Claim(claim); !ok || view.Rung != "gpu" || view.Basis != kernel.Measured || view.SizedBytes != want {
		t.Fatalf("claim view = %+v; want gpu, measured, %d", view, want)
	}
}

// A resident that uses more than its declared rung is safe before any settled
// footprint exists, with no help from its companion: the sweep measures the
// use, and the next admission raises the rung to cover it.
func TestUnderDeclaredResidentGrowsAtTheNextAdmission(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	writeResourceManifest(t, root, "model", sizingManifest)
	open, clk := admitTestStore(t)
	opts := AdmitOptions{Root: root, ResourceName: "model", Source: StaticSource{Inventory: snapshotWith(16, 0)}, OpenStore: open, Clock: clk, EnforceEnv: EnforceAdvisory}
	first, err := AdmitResource(ctx, opts)
	if err != nil || first.ClaimBytes != 2*gib {
		t.Fatalf("first admission = %+v, %v; want the declared 2 GiB", first, err)
	}

	store, err := open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := store.GetPolicy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	claim, err := store.GetClaim(ctx, first.ClaimID)
	if err != nil {
		t.Fatal(err)
	}
	resolver := NewSizer(ctx, store, root, nil, policy).Resolver()
	snap := snapshotWithProcs(hostinventory.GPUProcess{GPUIndex: 0, PID: 4242, ProcessName: "model", UsedBytes: uint64(3 * gib)})
	attr := fakeAttributor{4242: {OwnerKind: OwnerKindResource, OwnerID: "model"}}
	after := clk().Add(policy.DegradeDebounce + time.Second)
	if n := SampleObservedUsageWithFootprints(ctx, store, []CapacityClaim{claim}, snap, attr, policy, after, resolver); n != 1 {
		t.Fatalf("sampled %d claims, want 1", n)
	}
	rows, err := store.(*SQLiteStore).ListFootprints(ctx, FootprintFilter{Resource: "model"})
	store.Close()
	if err != nil || len(rows) != 1 || rows[0].Rung != "gpu" || rows[0].PeakBytes != 3*gib || rows[0].Samples >= int64(policy.SizingSettleSamples) {
		t.Fatalf("footprints = %+v, %v; want one unsettled 3 GiB sample on the gpu rung", rows, err)
	}

	second, err := AdmitResource(ctx, opts)
	if want := kernel.WithHeadroom(DefaultSizingHeadroomPct, 3*gib); err != nil || second.ClaimBytes != want {
		t.Fatalf("re-admission = %+v, %v; want the rung raised to %d", second, err, want)
	}
}
