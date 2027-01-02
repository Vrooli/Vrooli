package capacity

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/clock"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/testenv"
)

// A ledger created before the holder columns opens, gains them, keeps its
// claims with the zero holder, and a later open is a read again.
func TestOpeningALedgerWithoutHolderColumnsAddsThemOnce(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "capacity.db")
	first, err := NewSQLiteStore(ctx, Config{DBPath: dbPath, Clock: clock.Real{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	// Rewind the file to the pre-holder shape and write a claim the way an
	// older binary does, naming its columns.
	raw, err := sql.Open("sqlite", buildDSN(dbPath))
	if err != nil {
		t.Fatal(err)
	}
	for _, column := range []string{"holder_namespace", "holder_start", "holder_pid"} {
		if _, err := raw.ExecContext(ctx, `ALTER TABLE capacity_claims DROP COLUMN `+column); err != nil {
			t.Fatalf("drop %s: %v", column, err)
		}
	}
	if _, err := raw.ExecContext(ctx, `INSERT INTO capacity_claims (claim_id, owner_kind, owner_id, resource_kind, status, created_at, updated_at) VALUES ('clm_legacy', 'op', 'legacy:run:phase', 'ram', 'granted', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if present, err := addedColumnsPresent(ctx, raw); err != nil || present {
		t.Fatalf("pre-holder ledger reports holder columns present=%t err=%v", present, err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	upgraded, err := NewSQLiteStore(ctx, Config{DBPath: dbPath, Clock: clock.Real{}})
	if err != nil {
		t.Fatalf("open pre-holder ledger: %v", err)
	}
	if present, err := addedColumnsPresent(ctx, upgraded.db); err != nil || !present {
		t.Fatalf("holder columns present=%t err=%v after open", present, err)
	}
	legacy, err := upgraded.GetClaim(ctx, "clm_legacy")
	if err != nil || !legacy.Holder.IsZero() || legacy.Holder != (Holder{}) {
		t.Fatalf("legacy claim = %+v, %v; want the zero holder", legacy, err)
	}
	holder := Holder{Namespace: "pid:[7]", PID: 42, Start: "99"}
	created, err := upgraded.CreateClaim(ctx, CapacityClaim{OwnerKind: OwnerKindOp, OwnerID: "new:run:phase", ResourceKind: ResourceKindRAM, AmountBytes: 1, Holder: holder}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := upgraded.GetClaim(ctx, created.ClaimID); err != nil || got.Holder != holder {
		t.Fatalf("round-tripped holder = %+v, %v; want %+v", got.Holder, err, holder)
	}
	if err := upgraded.Close(); err != nil {
		t.Fatal(err)
	}

	// The second open is a no-op: it completes while another writer holds
	// the only writer slot.
	writer, err := sql.Open("sqlite", buildDSN(dbPath))
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	writer.SetMaxOpenConns(1)
	tx, err := writer.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO capacity_policy (key, value, updated_at) VALUES ('test-writer-lock', '1', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	openCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	again, err := NewSQLiteStore(openCtx, Config{DBPath: dbPath, Clock: clock.Real{}})
	if err != nil {
		t.Fatalf("second open of an upgraded ledger needed the writer lock: %v", err)
	}
	defer again.Close()
	if _, err := again.GetClaim(openCtx, "clm_legacy"); err != nil {
		t.Fatal(err)
	}
}

// lineageAttributor is a fake attributor that also supplies process ancestry.
type lineageAttributor struct {
	fakeAttributor
	chains map[int][]Holder
}

func (l lineageAttributor) Ancestors(_ context.Context, pid int) []Holder { return l.chains[pid] }

// localHolder is a holder this test process may probe.
func localHolder(t *testing.T, pid int, start string) Holder {
	t.Helper()
	namespace, ok := ownNamespace()
	if !ok {
		t.Skip("this platform cannot identify a holder's PID namespace")
	}
	return Holder{Namespace: namespace, PID: pid, Start: start}
}

func holderTestStore(t *testing.T, at time.Time) (*SQLiteStore, *testenv.Clock) {
	t.Helper()
	clk := testenv.NewClock(at)
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: clk})
	})
	return store, clk
}

func createHeldVRAMClaim(t *testing.T, store *SQLiteStore, clk *testenv.Clock, ownerID string, amount int64, holder Holder) CapacityClaim {
	t.Helper()
	created, err := store.CreateClaim(context.Background(), CapacityClaim{OwnerKind: OwnerKindOp, OwnerID: ownerID, ResourceKind: ResourceKindVRAM, GPUIndex: gpu(0), AmountBytes: amount, PreferredBytes: amount, FloorBytes: amount, Priority: PriorityInteractive, Status: StatusGranted, ActivityState: ActivityActive, Holder: holder}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Second)
	return created
}

// An operation claim named only by its resource family is never sampled by
// identity. A GPU process descending from the claim's holder is attributed to
// it, and the claim is sampled.
func TestGPUProcessDescendingFromAHolderSamplesItsSingleClaim(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	store, clk := holderTestStore(t, now)
	holder := localHolder(t, 500, "77")
	job := createHeldVRAMClaim(t, store, clk, "image-tools:job-1", 6*gib, holder)

	worker := hostinventory.GPUProcess{GPUIndex: 0, PID: 900, ProcessName: "python", UsedBytes: uint64(3 * gib)}
	snap := snapshotWithProcs(worker)
	attr := lineageAttributor{
		fakeAttributor: fakeAttributor{900: {OwnerID: "image-tools"}},
		chains:         map[int][]Holder{900: {{Namespace: holder.Namespace, PID: 900, Start: "5"}, holder, {Namespace: holder.Namespace, PID: 1, Start: "1"}}},
	}
	claims := []CapacityClaim{job}

	usage := observeClaimUsage(ctx, claims, snap, attr)
	if len(usage.assigned[job.ClaimID]) != 1 || usage.uncertain.Contains(job.ClaimID) || len(usage.unbound) != 0 || len(usage.shares) != 0 {
		t.Fatalf("usage = %+v, want the worker assigned to the held claim", usage)
	}
	if n := SampleObservedUsage(ctx, store, claims, snap, attr, DefaultPolicy(), clk.Now()); n != 1 {
		t.Fatalf("sampled %d claims, want 1", n)
	}
	got, err := store.GetClaim(ctx, job.ClaimID)
	if err != nil || got.ObservedBytes != 3*gib || got.ObservedAt == nil {
		t.Fatalf("held claim after sampling = %+v, %v; want 3 GiB observed", got, err)
	}

	// The same process with no holder in its ancestry keeps the old answer:
	// the family name does not identify the operation.
	orphan := attr
	orphan.chains = map[int][]Holder{900: {{Namespace: holder.Namespace, PID: 900, Start: "5"}, {Namespace: holder.Namespace, PID: 1, Start: "1"}}}
	unheld := job
	unheld.Holder = Holder{}
	for name, tc := range map[string]struct {
		attr   Attributor
		claims []CapacityClaim
	}{
		"no holder ancestor":          {orphan, claims},
		"claim without holder":        {attr, []CapacityClaim{unheld}},
		"holder in another namespace": {attr, []CapacityClaim{withHolder(job, Holder{Namespace: "pid:[1]", PID: holder.PID, Start: holder.Start})}},
		"holder with another start":   {attr, []CapacityClaim{withHolder(job, Holder{Namespace: holder.Namespace, PID: holder.PID, Start: "78"})}},
	} {
		usage := observeClaimUsage(ctx, tc.claims, snap, tc.attr)
		if len(usage.assigned) != 0 || usage.uncertain[job.ClaimID] != "resource family does not identify an operation" || len(usage.unbound) != 1 || usage.unbound[0].reason != "no exact owner binding" {
			t.Errorf("%s: usage = %+v, want the family claim uncertain and the worker unbound as before", name, usage)
		}
	}

	// A family process outside the holder's tree (the resource's own server)
	// stays unbound, and the holder's worker still binds the claim.
	server := hostinventory.GPUProcess{GPUIndex: 0, PID: 700, ProcessName: "image-tools", UsedBytes: uint64(gib)}
	both := attr
	both.fakeAttributor = fakeAttributor{900: {OwnerID: "image-tools"}, 700: {OwnerID: "image-tools"}}
	both.chains = map[int][]Holder{900: attr.chains[900], 700: {{Namespace: holder.Namespace, PID: 700, Start: "3"}}}
	usage = observeClaimUsage(ctx, claims, snapshotWithProcs(server, worker), both)
	if len(usage.assigned[job.ClaimID]) != 1 || usage.assigned[job.ClaimID][0].PID != 900 || usage.uncertain.Contains(job.ClaimID) || len(usage.unbound) != 1 || usage.unbound[0].proc.PID != 700 {
		t.Fatalf("usage = %+v, want the holder's worker on the claim and the server unbound", usage)
	}
}

func withHolder(c CapacityClaim, h Holder) CapacityClaim {
	c.Holder = h
	return c
}

// A holder with several VRAM claims on one GPU has its processes' total
// apportioned across them in creation order, each up to its amount. Shares
// are sampled but never written as durable footprints.
func TestHolderTotalIsApportionedAcrossItsClaimsInCreationOrder(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	store, clk := holderTestStore(t, now)
	holder := localHolder(t, 500, "77")
	first := createHeldVRAMClaim(t, store, clk, "image-tools:job-1", 2*gib, holder)
	second := createHeldVRAMClaim(t, store, clk, "image-tools:job-2", 4*gib, holder)
	claims := []CapacityClaim{second, first} // ledger order must not matter

	chain := func(pid int) []Holder {
		return []Holder{{Namespace: holder.Namespace, PID: pid, Start: "5"}, holder}
	}
	attr := lineageAttributor{fakeAttributor: fakeAttributor{}, chains: map[int][]Holder{900: chain(900), 901: chain(901)}}
	snap := snapshotWithProcs(
		hostinventory.GPUProcess{GPUIndex: 0, PID: 900, ProcessName: "python", UsedBytes: uint64(2 * gib)},
		hostinventory.GPUProcess{GPUIndex: 0, PID: 901, ProcessName: "python", UsedBytes: uint64(gib)},
	)
	usage := observeClaimUsage(ctx, claims, snap, attr)
	if usage.shares[first.ClaimID] != 2*gib || usage.shares[second.ClaimID] != gib || len(usage.assigned) != 0 || len(usage.unbound) != 0 {
		t.Fatalf("shares = %v assigned = %v unbound = %v; want 2 GiB then 1 GiB", usage.shares, usage.assigned, usage.unbound)
	}
	resolved := 0
	resolver := func(CapacityClaim) (FootprintIdentity, error) {
		resolved++
		return FootprintIdentity{Resource: "image-tools", Rung: "default", GPUIndex: 0}, nil
	}
	if n := SampleObservedUsageWithFootprints(ctx, store, claims, snap, attr, DefaultPolicy(), clk.Now(), resolver); n != 2 {
		t.Fatalf("sampled %d claims, want 2", n)
	}
	if resolved != 0 {
		t.Fatalf("an apportioned share resolved %d durable footprints, want none", resolved)
	}
	for _, want := range []struct {
		claim CapacityClaim
		bytes int64
	}{{first, 2 * gib}, {second, gib}} {
		got, err := store.GetClaim(ctx, want.claim.ClaimID)
		if err != nil || got.ObservedBytes != want.bytes || got.ObservedBytes > got.AmountBytes {
			t.Fatalf("claim %s observed %d (amount %d), %v; want %d", want.claim.OwnerID, got.ObservedBytes, got.AmountBytes, err, want.bytes)
		}
	}

	// More than the claims grant: each share stops at its amount and the
	// excess is reported, not invented on a claim.
	big := snapshotWithProcs(hostinventory.GPUProcess{GPUIndex: 0, PID: 900, ProcessName: "python", UsedBytes: uint64(9 * gib)})
	usage = observeClaimUsage(ctx, claims, big, attr)
	if usage.shares[first.ClaimID] != 2*gib || usage.shares[second.ClaimID] != 4*gib {
		t.Fatalf("overflow shares = %v, want each claim capped at its amount", usage.shares)
	}
	findings := Reconcile(ctx, big, claims, attr, DefaultPolicy(), nil)
	overflow := false
	for _, f := range findings {
		if f.ClaimID != "" && f.Class == FindingClaimed && f.ObservedBytes > f.ClaimedBytes {
			t.Fatalf("share above its claim: %+v", f)
		}
		if f.Class == FindingOverClaim && f.ObservedBytes == 9*gib && f.ClaimedBytes == 6*gib {
			overflow = true
		}
	}
	if !overflow {
		t.Fatalf("findings = %+v, want the holder's excess over its claims reported", findings)
	}

	// An apportioned share is not a residency measurement.
	resident := first
	resident.OwnerKind = OwnerKindResource
	snapFresh := big
	snapFresh.FieldProvenance = map[string]hostinventory.Provenance{"gpu_processes": {ObservedAt: clk.Now()}}
	if _, err := MeasureClaimResidency(ctx, []CapacityClaim{resident, second}, resident, snapFresh, attr, clk.Now()); err == nil {
		t.Fatal("residency measurement accepted an apportioned share")
	}
}

// Holder attribution claims a process for the holder's claims only. Whatever
// the identity rules conclude about any other claim from that process stands,
// and a claim it would have matched exactly becomes uncertain, never absent.
func TestHolderAttributionIsNeverEvidenceForAnotherClaim(t *testing.T) {
	ctx := context.Background()
	holder := localHolder(t, 500, "77")
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	held := CapacityClaim{ClaimID: "held", OwnerKind: OwnerKindOp, OwnerID: "image-tools:job-1", ResourceKind: ResourceKindVRAM, Status: StatusGranted, AmountBytes: 4 * gib, CreatedAt: now, Holder: holder}
	exact := CapacityClaim{ClaimID: "exact", OwnerKind: OwnerKindResource, OwnerID: "whisper", ResourceKind: ResourceKindVRAM, Status: StatusGranted, AmountBytes: 4 * gib, CreatedAt: now}
	resident := CapacityClaim{ClaimID: "resident", OwnerKind: OwnerKindResource, OwnerID: "ollama", ResourceKind: ResourceKindVRAM, Status: StatusGranted, AmountBytes: 4 * gib, CreatedAt: now}
	chain := []Holder{{Namespace: holder.Namespace, PID: 900, Start: "5"}, holder}
	snap := snapshotWithProcs(hostinventory.GPUProcess{GPUIndex: 0, PID: 900, ProcessName: "python", UsedBytes: uint64(gib)})
	snap.FieldProvenance = map[string]hostinventory.Provenance{"gpu_processes": {ObservedAt: now}}

	// The process names whisper exactly but descends from the holder.
	named := lineageAttributor{fakeAttributor: fakeAttributor{900: {OwnerID: "whisper"}}, chains: map[int][]Holder{900: chain}}
	usage := observeClaimUsage(ctx, []CapacityClaim{held, exact}, snap, named)
	if len(usage.assigned["held"]) != 1 || len(usage.assigned["exact"]) != 0 || !usage.uncertain.Contains("exact") {
		t.Fatalf("usage = %+v, want the worker on the holder's claim and the exact match uncertain", usage)
	}

	// An unnamed generic process could hide any resident owner. Descending
	// from a holder does not rule that out for other claims.
	generic := lineageAttributor{fakeAttributor: fakeAttributor{}, chains: map[int][]Holder{900: chain}}
	usage = observeClaimUsage(ctx, []CapacityClaim{held, resident}, snap, generic)
	if len(usage.assigned["held"]) != 1 || usage.uncertain["resident"] != "process ownership is unknown" {
		t.Fatalf("usage = %+v, want the resident claim still uncertain", usage)
	}
	result, err := Sweep(ctx, fakeClaimList{held, resident}, snap, generic, DefaultPolicy(), now)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Deferred.Contains("resident") {
		t.Fatalf("sweep = %+v, want the resident claim deferred, not proven absent", result)
	}
}

// fakeClaimList is a read-only ClaimRepository over fixed claims for sweep
// decisions; mutations report success without effect.
type fakeClaimList []CapacityClaim

func (f fakeClaimList) CreateClaim(context.Context, CapacityClaim, time.Duration) (CapacityClaim, error) {
	return CapacityClaim{}, nil
}
func (f fakeClaimList) HeartbeatClaim(_ context.Context, id string, _ int64, _ time.Duration) (CapacityClaim, error) {
	return f.get(id), nil
}
func (f fakeClaimList) ReportActivity(_ context.Context, id string, _ int64, _ string) (CapacityClaim, error) {
	return f.get(id), nil
}
func (f fakeClaimList) DegradeClaim(_ context.Context, id string, _ int64, _ string, _ int64) (CapacityClaim, error) {
	return f.get(id), nil
}
func (f fakeClaimList) UpshiftClaim(_ context.Context, id string, _ int64, _ string, _ int64) (CapacityClaim, error) {
	return f.get(id), nil
}
func (f fakeClaimList) ResizeClaim(_ context.Context, id string, _ int64, _ int64) (CapacityClaim, error) {
	return f.get(id), nil
}
func (f fakeClaimList) ReleaseClaim(_ context.Context, id string) (CapacityClaim, error) {
	return f.get(id), nil
}
func (f fakeClaimList) ExpireStaleClaims(context.Context, time.Time, AbsenceProofs) ([]CapacityClaim, error) {
	return nil, nil
}
func (f fakeClaimList) RecordObserved(_ context.Context, id string, _, _ int64, _ time.Time, _ *AbsenceProof) (CapacityClaim, error) {
	return f.get(id), nil
}
func (f fakeClaimList) GetClaim(_ context.Context, id string) (CapacityClaim, error) {
	return f.get(id), nil
}
func (f fakeClaimList) ListClaims(context.Context, ClaimFilter) ([]CapacityClaim, error) {
	return append([]CapacityClaim(nil), f...), nil
}
func (f fakeClaimList) get(id string) CapacityClaim {
	for _, c := range f {
		if c.ClaimID == id {
			return c
		}
	}
	return CapacityClaim{}
}
