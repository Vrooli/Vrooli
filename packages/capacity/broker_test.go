package capacity

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	internalcapacity "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/hostpressure"
	"github.com/vrooli/vrooli/internal/setpoint"
)

func TestOwnerIdentityHelpersRejectColonComponents(t *testing.T) {
	if got := OwnerIDFor("test-genie", "run-1", "unit"); got != "test-genie:run-1:unit" {
		t.Fatalf("OwnerIDFor = %q", got)
	}
	if got := RunOwnerPrefix("test-genie", "run-1"); got != "test-genie:run-1:" {
		t.Fatalf("RunOwnerPrefix = %q", got)
	}
	if got := OwnerIDFor("test:genie", "run-1", "unit"); got != "" {
		t.Fatalf("OwnerIDFor accepted colon component: %q", got)
	}
	if got := RunOwnerPrefix("test-genie", "run:1"); got != "" {
		t.Fatalf("RunOwnerPrefix accepted colon component: %q", got)
	}
}

func TestRAMLeaseShrinkPreservesOwnershipAndHeartbeat(t *testing.T) {
	ctx := context.Background()
	store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: filepath.Join(t.TempDir(), "capacity.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	broker := NewBrokerWithSource(store, &countingSource{cores: 8, memory: hostinventory.Memory{TotalBytes: 16 << 30, AvailableBytes: 16 << 30}})
	lease, verdict, err := broker.Admit(ctx, Work{OwnerID: "image-tools:shrink-test", Demand: Demand{RAMBytes: 8 << 30}, NoReclaim: true})
	if err != nil || lease == nil || verdict.Kind != "grant" {
		t.Fatalf("acquire: %+v %v", verdict, err)
	}
	shrinker, ok := lease.(RAMShrinker)
	if !ok {
		t.Fatal("RAM lease cannot shrink")
	}
	if err := shrinker.ShrinkRAM(ctx, 2<<30); err != nil {
		t.Fatal(err)
	}
	if err := shrinker.ShrinkRAM(ctx, 3<<30); err == nil {
		t.Fatal("shrink accepted an increase")
	}
	if err := shrinker.ShrinkRAM(ctx, 0); err == nil {
		t.Fatal("shrink accepted zero")
	}
	if err := lease.(RenewableLease).Heartbeat(ctx); err != nil {
		t.Fatalf("heartbeat after shrink: %v", err)
	}
	if err := lease.(ActivityReporter).ReportActivity(ctx, true); err != nil {
		t.Fatalf("activity after shrink: %v", err)
	}
	claims, err := store.ListClaims(ctx, internalcapacity.ClaimFilter{OwnerID: "image-tools:shrink-test", Statuses: internalcapacity.ActiveClaimStatuses()})
	if err != nil || len(claims) != 1 || claims[0].AmountBytes != 2<<30 || claims[0].FloorBytes != 2<<30 || claims[0].PreferredBytes != 2<<30 {
		t.Fatalf("claims=%+v err=%v", claims, err)
	}
	if err := lease.Release(ctx); err != nil {
		t.Fatal(err)
	}
	if err := shrinker.ShrinkRAM(ctx, 1<<30); err == nil {
		t.Fatal("shrink accepted released lease")
	}
}

func TestRAMLeaseShrinkRejectsMixedResources(t *testing.T) {
	ctx := context.Background()
	store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: filepath.Join(t.TempDir(), "capacity.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	broker := NewBrokerWithSource(store, &countingSource{cores: 8, memory: hostinventory.Memory{TotalBytes: 16 << 30, AvailableBytes: 16 << 30}})
	lease, verdict, err := broker.Admit(ctx, Work{OwnerID: "image-tools:mixed-test", Demand: Demand{RAMBytes: 4 << 30, CPUMilli: 1000}, NoReclaim: true})
	if err != nil || lease == nil || verdict.Kind != "grant" {
		t.Fatalf("acquire: %+v %v", verdict, err)
	}
	defer func() { _ = lease.Release(ctx) }()
	if err := lease.(RAMShrinker).ShrinkRAM(ctx, 2<<30); err == nil {
		t.Fatal("mixed lease was shrunk")
	}
}

func TestRAMLeaseShrinkDoesNotOverwriteExternalGeneration(t *testing.T) {
	ctx := context.Background()
	store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: filepath.Join(t.TempDir(), "capacity.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	broker := NewBrokerWithSource(store, &countingSource{cores: 8, memory: hostinventory.Memory{TotalBytes: 16 << 30, AvailableBytes: 16 << 30}})
	lease, verdict, err := broker.Admit(ctx, Work{OwnerID: "image-tools:stale-test", Demand: Demand{RAMBytes: 4 << 30}, NoReclaim: true})
	if err != nil || lease == nil || verdict.Kind != "grant" {
		t.Fatalf("acquire: %+v %v", verdict, err)
	}
	defer func() { _ = lease.Release(ctx) }()
	claims, err := store.ListClaims(ctx, internalcapacity.ClaimFilter{OwnerID: "image-tools:stale-test", Statuses: internalcapacity.ActiveClaimStatuses()})
	if err != nil || len(claims) != 1 {
		t.Fatalf("claims=%+v err=%v", claims, err)
	}
	if _, err := store.ReportActivity(ctx, claims[0].ClaimID, claims[0].Generation, internalcapacity.ActivityActive); err != nil {
		t.Fatal(err)
	}
	if err := lease.(RAMShrinker).ShrinkRAM(ctx, 2<<30); err == nil {
		t.Fatal("stale owner overwrote newer claim generation")
	}
	claims, err = store.ListClaims(ctx, internalcapacity.ClaimFilter{OwnerID: "image-tools:stale-test", Statuses: internalcapacity.ActiveClaimStatuses()})
	if err != nil || len(claims) != 1 || claims[0].AmountBytes != 4<<30 {
		t.Fatalf("claims=%+v err=%v", claims, err)
	}
}

func TestDiskJobBrokerIntegratesAliasContentionExtensionAndGrowthReceipt(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	target := filepath.Join(root, "output")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "output-alias")
	if err := os.Symlink(target, alias); err != nil {
		t.Fatal(err)
	}
	free := freeDiskBytesForTest(t, root)
	firstPeak := free * 3 / 5
	zeroFloor := int64(0)
	store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: filepath.Join(root, "capacity.db"), MinimumDiskFloorBytes: &zeroFloor})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	broker := NewBrokerWithSource(store, nil)
	lease, err := broker.ReserveDiskJob(ctx, DiskJobRequest{OwnerID: "image-tools", JobID: "integrated-output", FloorBytes: 0, Paths: []DiskJobPath{{Path: target, Role: "output", PeakBytes: firstPeak / 2}, {Path: alias, Role: "output-alias", PeakBytes: firstPeak}}})
	if err != nil {
		t.Fatalf("first job admission: %v", err)
	}
	reservation := lease.Reservation()
	if len(reservation.Paths) != 1 || len(reservation.Filesystems) != 1 || reservation.Filesystems[0].PeakBytes != firstPeak {
		t.Fatalf("alias-deduplicated receipt=%+v", reservation)
	}
	if _, err := broker.ReserveDiskJob(ctx, DiskJobRequest{OwnerID: "book", JobID: "contending-output", FloorBytes: 0, Paths: []DiskJobPath{{Path: root, Role: "second-output", PeakBytes: firstPeak}}}); !errors.Is(err, internalcapacity.ErrDiskAdmissionDenied) {
		t.Fatalf("contending same-filesystem job error=%v", err)
	}
	headroom, err := lease.Observe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(headroom.Filesystems) != 1 || headroom.Filesystems[0].SafeAdditionalPeakBytes <= 0 {
		t.Fatalf("observed lease headroom=%+v", headroom)
	}
	newPeak := free * 2 / 3
	if _, err := lease.Extend(ctx, []DiskJobPath{{Path: target, Role: "output", PeakBytes: newPeak}}); err != nil {
		t.Fatalf("safe extension failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(target, "showcase-proof.bin"), []byte("verified local growth"), 0o600); err != nil {
		t.Fatal(err)
	}
	completed, err := lease.Complete(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if completed.Status != "completed" || !completed.CleanupVerified || len(completed.Filesystems) != 1 || completed.Filesystems[0].ActualDeltaBytes == nil || completed.Filesystems[0].ActualDeltaBasis != "filesystem_available_bytes_decrease" {
		t.Fatalf("completed growth receipt=%+v", completed)
	}
	second, err := broker.ReserveDiskJob(ctx, DiskJobRequest{OwnerID: "book", JobID: "after-release", FloorBytes: 0, Paths: []DiskJobPath{{Path: root, Role: "second-output", PeakBytes: firstPeak}}})
	if err != nil {
		t.Fatalf("released capacity was not reusable: %v", err)
	}
	if _, err := second.Complete(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestDiskJobBrokerExposesOwnerScopedReceiptsAndGuardedRecovery(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	zeroFloor := int64(0)
	store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: filepath.Join(root, "capacity.db"), MinimumDiskFloorBytes: &zeroFloor})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	broker := NewBrokerWithSource(store, nil)
	lease, err := broker.ReserveDiskJob(ctx, DiskJobRequest{OwnerID: "image-tools", JobID: "receipt-owner-test", Paths: []DiskJobPath{{Path: root, Role: "output", PeakBytes: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	id := lease.Reservation().ID
	got, err := broker.GetDiskJob(ctx, "image-tools", id)
	if err != nil || got.ID != id || got.OwnerID != "image-tools" {
		t.Fatalf("owner receipt = %+v, err %v", got, err)
	}
	if _, err := broker.GetDiskJob(ctx, "device-studio", id); err == nil {
		t.Fatal("cross-owner receipt read succeeded")
	}
	rows, err := broker.ListDiskJobs(ctx, "image-tools", true)
	if err != nil || len(rows) != 1 || rows[0].ID != id {
		t.Fatalf("scoped active receipts = %+v, err %v", rows, err)
	}
	if rows, err := broker.ListDiskJobs(ctx, "device-studio", true); err != nil || len(rows) != 0 {
		t.Fatalf("other-owner receipts = %+v, err %v", rows, err)
	}
	if _, err := broker.ListDiskJobs(ctx, "", true); err == nil {
		t.Fatal("unscoped receipt listing succeeded")
	}
	if _, err := broker.ReconcileDiskJob(ctx, id, DiskJobRecoveryEvidence{OwnerID: "image-tools", ProcessStoppedVerified: true}); err == nil {
		t.Fatal("reconciliation succeeded without cleanup evidence")
	}
	if _, err := broker.ReconcileDiskJob(ctx, id, DiskJobRecoveryEvidence{OwnerID: "device-studio", ProcessStoppedVerified: true, CleanupVerified: true}); err == nil {
		t.Fatal("cross-owner reconciliation succeeded")
	}
	if receipt, err := broker.GetDiskJob(ctx, "image-tools", id); err != nil || receipt.Status != "active" {
		t.Fatalf("failed recovery attempt changed receipt: %+v, err %v", receipt, err)
	}
	if _, err := lease.Complete(ctx); err != nil {
		t.Fatal(err)
	}
}

type gpuSnapshotSource struct{ snapshot hostinventory.Snapshot }

func (s *gpuSnapshotSource) Snapshot(context.Context) (hostinventory.Snapshot, error) {
	return s.snapshot, nil
}

func TestReleaseRunReleasesOnlyThatRun(t *testing.T) {
	ctx := context.Background()
	store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: filepath.Join(t.TempDir(), "capacity.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	for _, owner := range []string{OwnerIDFor("test-genie", "run-1", "unit"), OwnerIDFor("test-genie", "run-1", "contracts"), OwnerIDFor("test-genie", "run-2", "unit")} {
		if _, err := store.CreateClaim(ctx, internalcapacity.CapacityClaim{OwnerKind: internalcapacity.OwnerKindOp, OwnerID: owner, ResourceKind: internalcapacity.ResourceKindCPU, AmountBytes: 1, PreferredBytes: 1, FloorBytes: 1, Priority: internalcapacity.PriorityBatch}, 0); err != nil {
			t.Fatal(err)
		}
	}
	broker := NewBrokerWithSource(store, &countingSource{cores: 4, memory: hostinventory.Memory{TotalBytes: 1 << 30, AvailableBytes: 1 << 30}})
	if err := broker.ReleaseRun(ctx, "test-genie", "run-1"); err != nil {
		t.Fatal(err)
	}
	claims, err := store.ListClaims(ctx, internalcapacity.ClaimFilter{OwnerKind: internalcapacity.OwnerKindOp, Statuses: internalcapacity.ActiveClaimStatuses()})
	if err != nil {
		t.Fatal(err)
	}
	if len(claims) != 1 || claims[0].OwnerID != OwnerIDFor("test-genie", "run-2", "unit") {
		t.Fatalf("active claims after release = %#v, want only run-2", claims)
	}
}

// countingSource records how many host collections a run actually performed.
// The count is the whole point: on 2026-08-08 Test Genie made roughly 49 of
// these per suite, and each one shelled out to a probe set that a single wedged
// daemon had pushed to 8.2 seconds.
type countingSource struct {
	calls  int
	err    error
	cores  int
	memory hostinventory.Memory
	load   hostinventory.Load
	swap   hostinventory.Swap
}

func (s *countingSource) Snapshot(context.Context) (hostinventory.Snapshot, error) {
	s.calls++
	if s.err != nil {
		return hostinventory.Snapshot{}, s.err
	}
	return hostinventory.Snapshot{CPU: hostinventory.CPU{Cores: s.cores}, Memory: s.memory, Load: s.load, Swap: s.swap}, nil
}

// fakeClock advances only when a test says so, so the TTL is exercised without
// sleeping.
type fakeClock struct{ at time.Time }

func (c *fakeClock) now() time.Time          { return c.at }
func (c *fakeClock) Now() time.Time          { return c.at }
func (c *fakeClock) advance(d time.Duration) { c.at = c.at.Add(d) }

func newTestBroker(source *countingSource, clock *fakeClock) *Broker {
	return &Broker{source: source, now: clock.now}
}

func TestSnapshotReusedInsideTTL(t *testing.T) {
	source := &countingSource{cores: 32}
	clock := &fakeClock{at: time.Unix(1000, 0)}
	broker := newTestBroker(source, clock)

	for i := 0; i < 20; i++ {
		clock.advance(snapshotTTL / 10)
		if _, err := broker.snapshot(context.Background()); err != nil {
			t.Fatalf("snapshot: %v", err)
		}
	}
	// 20 admissions spanning two TTL windows must not cost 20 collections.
	if source.calls > 3 {
		t.Fatalf("collected the host %d times for 20 admissions; the cache is not holding", source.calls)
	}
}

func TestSnapshotRefreshedAfterTTL(t *testing.T) {
	source := &countingSource{cores: 32}
	clock := &fakeClock{at: time.Unix(1000, 0)}
	broker := newTestBroker(source, clock)

	if _, err := broker.snapshot(context.Background()); err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	clock.advance(snapshotTTL + time.Millisecond)
	if _, err := broker.snapshot(context.Background()); err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if source.calls != 2 {
		t.Fatalf("calls = %d, want 2 — a reading older than the TTL must be recollected", source.calls)
	}
}

func TestObserveHostStateUsesCachedReadingAndReportsSwap(t *testing.T) {
	source := &countingSource{
		cores:  4,
		memory: hostinventory.Memory{AvailableBytes: 8 << 30},
		load:   hostinventory.Load{Load1: 1.5},
		swap:   hostinventory.Swap{TotalBytes: 100, FreeBytes: 25},
	}
	clock := &fakeClock{at: time.Unix(1000, 0)}
	broker := newTestBroker(source, clock)
	observation, err := broker.ObserveHostState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if observation.AvailableRAMBytes != 8<<30 || observation.Load1 != 1.5 || observation.SwapUsedPercent != 75 {
		t.Fatalf("observation = %#v, want available RAM 8GiB, load 1.5, swap 75%%", observation)
	}
	if source.calls != 1 {
		t.Fatalf("host collections = %d, want cached single collection", source.calls)
	}
}

// pinMemoryPSISetpoint makes a test independent of the host's live
// reliability setpoint, which operators retune (substrate/SB20 moved from 10%
// to 20% on 2026-11-02).
func pinMemoryPSISetpoint(t *testing.T, maxPercent float64) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "setpoint.json")
	body := fmt.Sprintf(`{"schema_version":"1.0.0","bars":[{"id":"memory-pressure","cell_ref":%q,"decision_ref":"test","unit":"percent","max":%g,"gradeable":true}]}`, setpoint.CellMemoryPSI, maxPercent)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(setpoint.PathEnv, path)
}

func TestBrokerUsesFreshMemoryPSIToClassifySwapOccupancy(t *testing.T) {
	const threshold = 10.0
	pinMemoryPSISetpoint(t, threshold)
	tests := []struct {
		name       string
		swapFree   uint64
		pressure   hostpressure.Reading
		wantKind   string
		wantReason string
	}{
		{
			name:     "high swap with measured low PSI and sufficient RAM is admitted",
			swapFree: 20,
			pressure: hostpressure.NewRead(threshold-1, "fixture"),
			wantKind: internalcapacity.VerdictGrant,
		},
		{
			name:       "high PSI denies even when swap occupancy is low",
			swapFree:   90,
			pressure:   hostpressure.NewRead(threshold, "fixture"),
			wantKind:   internalcapacity.VerdictDeny,
			wantReason: "memory PSI",
		},
		{
			name:       "unknown PSI retains the high swap fallback denial",
			swapFree:   20,
			pressure:   hostpressure.NewUnread("fixture", "sensor unavailable"),
			wantKind:   internalcapacity.VerdictDeny,
			wantReason: "swap pressure",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			broker := newMemoryPressureTestBroker(t, hostinventory.Memory{TotalBytes: 100, AvailableBytes: 90}, hostinventory.Swap{TotalBytes: 100, FreeBytes: tt.swapFree})
			broker.memoryPressure = func() hostpressure.Reading { return tt.pressure }
			lease, verdict, err := broker.Admit(context.Background(), Work{OwnerID: "test:psi-no-reclaim", Demand: Demand{RAMBytes: 10}, NoReclaim: true})
			if err != nil {
				t.Fatal(err)
			}
			if verdict.Kind != tt.wantKind {
				t.Fatalf("verdict = %+v, want kind %s", verdict, tt.wantKind)
			}
			if tt.wantReason != "" && !strings.Contains(verdict.Reason, tt.wantReason) {
				t.Fatalf("reason = %q, want substring %q", verdict.Reason, tt.wantReason)
			}
			if lease != nil {
				if err := lease.Release(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestAcquireNoReclaimDoesNotYieldAnIdleRAMClaim(t *testing.T) {
	ctx := context.Background()
	store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: filepath.Join(t.TempDir(), "capacity.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.SetPolicyKey(ctx, "idle_grace", "0s"); err != nil {
		t.Fatal(err)
	}
	claim, err := store.CreateClaim(ctx, internalcapacity.CapacityClaim{
		OwnerKind: internalcapacity.OwnerKindResource, OwnerID: "idle-ram-service",
		ResourceKind: internalcapacity.ResourceKindRAM, AmountBytes: 90,
		PreferredBytes: 90, FloorBytes: 90, Priority: internalcapacity.PriorityService,
		YieldWhenIdle: true, Status: internalcapacity.StatusGranted,
		ActivityState: internalcapacity.ActivityIdle,
	}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	broker := NewBrokerWithSource(store, &countingSource{cores: 4, memory: hostinventory.Memory{TotalBytes: 100, AvailableBytes: 100}})

	lease, verdict, err := broker.Admit(ctx, Work{OwnerID: "test:no-reclaim", Demand: Demand{RAMBytes: 90}, NoReclaim: true})
	if err != nil {
		t.Fatal(err)
	}
	if lease != nil || verdict.Kind != internalcapacity.VerdictDeny {
		t.Fatalf("no-reclaim admission must refuse a claim that only fits by yielding another owner's RAM: lease=%v verdict=%+v", lease != nil, verdict)
	}
	updated, err := store.GetClaim(ctx, claim.ClaimID)
	if err != nil || updated.Status != internalcapacity.StatusGranted {
		t.Fatalf("other owner's claim changed after no-reclaim refusal: claim=%+v err=%v", updated, err)
	}
}

func TestBrokerLowPSIDoesNotOverrideInsufficientRAM(t *testing.T) {
	broker := newMemoryPressureTestBroker(t, hostinventory.Memory{TotalBytes: 100, AvailableBytes: 5}, hostinventory.Swap{TotalBytes: 100, FreeBytes: 10})
	broker.memoryPressure = func() hostpressure.Reading { return hostpressure.NewRead(1, "fixture") }
	lease, verdict, err := broker.Admit(context.Background(), Work{OwnerID: "test:psi-capacity", Demand: Demand{RAMBytes: 10}})
	if err != nil {
		t.Fatal(err)
	}
	if lease != nil || verdict.Kind != internalcapacity.VerdictDeny || !strings.Contains(verdict.Reason, "available") {
		t.Fatalf("low PSI overrode insufficient RAM: lease=%v verdict=%+v", lease != nil, verdict)
	}
}

func TestBrokerUsesActiveMemoryPSISetpointAndFailsClosedOnInvalidBar(t *testing.T) {
	pinMemoryPSISetpoint(t, 5)
	setpointPath := os.Getenv(setpoint.PathEnv)
	broker := newMemoryPressureTestBroker(t, hostinventory.Memory{TotalBytes: 100, AvailableBytes: 90}, hostinventory.Swap{TotalBytes: 100, FreeBytes: 90})
	broker.memoryPressure = func() hostpressure.Reading { return hostpressure.NewRead(7, "fixture") }
	lease, verdict, err := broker.Admit(context.Background(), Work{OwnerID: "test:custom-bar", Demand: Demand{RAMBytes: 10}})
	if err != nil {
		t.Fatal(err)
	}
	if lease != nil || verdict.Kind != internalcapacity.VerdictDeny || !strings.Contains(verdict.Reason, "5.00%") {
		t.Fatalf("active setpoint threshold was not applied: lease=%v verdict=%+v", lease != nil, verdict)
	}

	if err := os.WriteFile(setpointPath, []byte(`{"bad":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	lease, verdict, err = broker.Admit(context.Background(), Work{OwnerID: "test:invalid-bar", Demand: Demand{RAMBytes: 10}})
	if err != nil {
		t.Fatal(err)
	}
	if lease != nil || verdict.Kind != internalcapacity.VerdictDeny || !strings.Contains(verdict.Reason, "threshold unavailable") {
		t.Fatalf("invalid active setpoint did not fail closed: lease=%v verdict=%+v", lease != nil, verdict)
	}
}

func newMemoryPressureTestBroker(t *testing.T, memory hostinventory.Memory, swap hostinventory.Swap) *Broker {
	t.Helper()
	store, err := internalcapacity.NewSQLiteStore(context.Background(), internalcapacity.Config{DBPath: filepath.Join(t.TempDir(), "capacity.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return NewBrokerWithSource(store, &countingSource{cores: 4, memory: memory, swap: swap})
}

// A cached reading must never outlive its window just because collection later
// failed. Granting capacity from a stale number on a host whose sensing has
// broken is worse than denying.
func TestSnapshotFailureAfterExpiryIsNotServedFromCache(t *testing.T) {
	source := &countingSource{cores: 32}
	clock := &fakeClock{at: time.Unix(1000, 0)}
	broker := newTestBroker(source, clock)

	if _, err := broker.snapshot(context.Background()); err != nil {
		t.Fatalf("seed snapshot: %v", err)
	}
	clock.advance(snapshotTTL + time.Millisecond)
	source.err = errors.New("sensing unavailable")

	if _, err := broker.snapshot(context.Background()); err == nil {
		t.Fatal("an expired cache served a reading after collection failed")
	}
}

// A failure must not evict a reading that is still inside its window either;
// the valid cached value is returned and no error surfaces.
func TestSnapshotFailureInsideTTLKeepsValidReading(t *testing.T) {
	source := &countingSource{cores: 32}
	clock := &fakeClock{at: time.Unix(1000, 0)}
	broker := newTestBroker(source, clock)

	if _, err := broker.snapshot(context.Background()); err != nil {
		t.Fatalf("seed snapshot: %v", err)
	}
	source.err = errors.New("sensing unavailable")
	clock.advance(snapshotTTL / 2)

	snapshot, err := broker.snapshot(context.Background())
	if err != nil {
		t.Fatalf("a valid cached reading was discarded on a failure that was never attempted: %v", err)
	}
	if snapshot.CPU.Cores != 32 {
		t.Fatalf("cached snapshot lost its content: %+v", snapshot)
	}
}

// The first call must always collect; an empty cache is not a valid reading.
func TestSnapshotCollectsOnFirstCall(t *testing.T) {
	source := &countingSource{cores: 8}
	clock := &fakeClock{at: time.Unix(1000, 0)}
	broker := newTestBroker(source, clock)

	snapshot, err := broker.snapshot(context.Background())
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if source.calls != 1 {
		t.Fatalf("calls = %d, want 1", source.calls)
	}
	if snapshot.CPU.Cores != 8 {
		t.Fatalf("cores = %d, want 8", snapshot.CPU.Cores)
	}
}

func TestAcquireExpiresStaleOperationClaimsBeforeAdmission(t *testing.T) {
	ctx := context.Background()
	clock := &fakeClock{at: time.Date(2026, 8, 12, 20, 0, 0, 0, time.UTC)}
	store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{
		DBPath: filepath.Join(t.TempDir(), "capacity.db"),
		Clock:  clock,
	})
	if err != nil {
		t.Fatalf("open capacity store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	stale, err := store.CreateClaim(ctx, internalcapacity.CapacityClaim{
		OwnerKind:      internalcapacity.OwnerKindOp,
		OwnerID:        "test-genie:crashed-run:phase",
		ResourceKind:   internalcapacity.ResourceKindCPU,
		AmountBytes:    4_000,
		PreferredBytes: 4_000,
		FloorBytes:     4_000,
		Priority:       internalcapacity.PriorityBatch,
	}, time.Second)
	if err != nil {
		t.Fatalf("create stale claim: %v", err)
	}
	clock.advance(2 * time.Second)
	broker := &Broker{
		store:  store,
		source: &countingSource{cores: 4, memory: hostinventory.Memory{TotalBytes: 1 << 30, AvailableBytes: 1 << 30}},
		now:    clock.now,
	}
	lease, verdict, err := broker.Admit(ctx, Work{OwnerID: "test-genie:new-run:phase", Demand: Demand{RAMBytes: 1, CPUMilli: 1_000}})
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	if lease == nil || verdict.Kind != internalcapacity.VerdictGrant {
		t.Fatalf("acquire verdict = %#v, lease=%v; stale claim should not block admission", verdict, lease != nil)
	}
	if err := lease.Release(ctx); err != nil {
		t.Fatalf("release new lease: %v", err)
	}
	got, err := store.GetClaim(ctx, stale.ClaimID)
	if err != nil {
		t.Fatalf("read stale claim: %v", err)
	}
	if got.Status != internalcapacity.StatusExpired {
		t.Fatalf("stale claim status = %q, want expired", got.Status)
	}
}

func TestAcquirePreservesUnverifiedGPUResidentAndExpiresOperation(t *testing.T) {
	ctx := context.Background()
	clock := &fakeClock{at: time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)}
	store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: filepath.Join(t.TempDir(), "capacity.db"), Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	resident, err := store.CreateClaim(ctx, internalcapacity.CapacityClaim{OwnerID: "whisper", OwnerKind: internalcapacity.OwnerKindResource, ResourceKind: internalcapacity.ResourceKindVRAM, AmountBytes: 3 << 30}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	operation, err := store.CreateClaim(ctx, internalcapacity.CapacityClaim{OwnerID: "old-op", OwnerKind: internalcapacity.OwnerKindOp, ResourceKind: internalcapacity.ResourceKindVRAM, AmountBytes: 3 << 30}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	clock.advance(2 * time.Second)
	broker := &Broker{store: store, source: &countingSource{cores: 4, memory: hostinventory.Memory{TotalBytes: 1 << 30, AvailableBytes: 1 << 30}}, now: clock.now}
	lease, verdict, err := broker.Admit(ctx, Work{OwnerID: "new-op", Demand: Demand{RAMBytes: 1, CPUMilli: 1000}})
	if err != nil || lease == nil {
		t.Fatalf("Acquire=%+v/%v", verdict, err)
	}
	defer lease.Release(ctx)
	got, err := store.GetClaim(ctx, resident.ClaimID)
	if err != nil || got.Status != internalcapacity.StatusGranted {
		t.Fatalf("resident was expired without GPU evidence: %+v/%v", got, err)
	}
	old, err := store.GetClaim(ctx, operation.ClaimID)
	if err != nil || old.Status != internalcapacity.StatusExpired {
		t.Fatalf("operation TTL was coupled to GPU presence: %+v/%v", old, err)
	}
}

func TestCapacityAdmissionLockIsLedgerSpecific(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "capacity.db")
	store, err := internalcapacity.NewSQLiteStore(context.Background(), internalcapacity.Config{DBPath: dbPath})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	aliasPath := filepath.Join(dir, "capacity-alias.db")
	if err := os.Symlink(dbPath, aliasPath); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	first := admissionLockPath(t, dbPath)
	alias := admissionLockPath(t, aliasPath)
	if first != alias {
		t.Fatalf("ledger path alias got a different lock key: %q != %q", first, alias)
	}
	second := admissionLockPath(t, filepath.Join(t.TempDir(), "two", "capacity.db"))
	if first == "" || second == "" || first == second {
		t.Fatalf("ledger lock keys must be nonempty and distinct: first=%q second=%q", first, second)
	}
	if admissionLockPath(t, ":memory:") != "" {
		t.Fatal("separate in-memory stores must not share a cross-process lock")
	}

	// Before a ledger exists, alternate paths through a symlinked parent must
	// still select the same constructor lock.
	canonicalParent := filepath.Join(t.TempDir(), "state")
	if err := os.Mkdir(canonicalParent, 0o700); err != nil {
		t.Fatal(err)
	}
	linkedParent := filepath.Join(t.TempDir(), "state-link")
	if err := os.Symlink(canonicalParent, linkedParent); err != nil {
		t.Skipf("parent symlink unavailable: %v", err)
	}
	canonicalNewLedger := filepath.Join(canonicalParent, "new.db")
	linkedNewLedger := filepath.Join(linkedParent, "new.db")
	if _, err := os.Stat(canonicalNewLedger); !os.IsNotExist(err) {
		t.Fatalf("fixture ledger unexpectedly exists: %v", err)
	}
	if got, want := admissionLockPath(t, canonicalNewLedger), admissionLockPath(t, linkedNewLedger); got != want {
		t.Fatalf("new ledger through parent symlink got different lock keys: %q != %q", got, want)
	}
}

// A caller that cancels while its admission is in flight is never left holding
// a claim it does not know about: it either gets the error with the ledger
// clean, or gets the lease and can release it.
func TestAdmitCallerCancellationNeverStrandsAClaim(t *testing.T) {
	newBroker := func(t *testing.T) (*Broker, *internalcapacity.SQLiteStore) {
		store, err := internalcapacity.NewSQLiteStore(context.Background(), internalcapacity.Config{DBPath: filepath.Join(t.TempDir(), "capacity.db")})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = store.Close() })
		return NewBrokerWithSource(store, &countingSource{cores: 4, memory: hostinventory.Memory{TotalBytes: 1 << 30, AvailableBytes: 1 << 30}}), store
	}
	activeFor := func(t *testing.T, store *internalcapacity.SQLiteStore) []internalcapacity.CapacityClaim {
		claims, err := store.ListClaims(context.Background(), internalcapacity.ClaimFilter{OwnerKind: internalcapacity.OwnerKindOp, OwnerID: "test:cancelled", Statuses: internalcapacity.ActiveClaimStatuses()})
		if err != nil {
			t.Fatal(err)
		}
		return claims
	}
	work := Work{OwnerID: "test:cancelled", Demand: Demand{RAMBytes: 1024, CPUMilli: 1}}

	t.Run("cancelled before admission", func(t *testing.T) {
		broker, store := newBroker(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		lease, _, err := broker.Admit(ctx, work)
		if lease != nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("Admit on a cancelled context = (%v, %v), want context.Canceled and no lease", lease != nil, err)
		}
		if claims := activeFor(t, store); len(claims) != 0 {
			t.Fatalf("cancelled admission left claims active: %+v", claims)
		}
	})

	t.Run("cancelled as the claims are recorded", func(t *testing.T) {
		broker, store := newBroker(t)
		ctx, cancel := context.WithCancel(context.Background())
		broker.afterClaimCreated = func(internalcapacity.CapacityClaim) { cancel() }
		lease, _, err := broker.Admit(ctx, work)
		if lease == nil {
			if err == nil {
				t.Fatal("Admit returned neither a lease nor an error")
			}
			if claims := activeFor(t, store); len(claims) != 0 {
				t.Fatalf("admission that reported %v left claims active: %+v", err, claims)
			}
			return
		}
		if err := lease.Release(context.Background()); err != nil {
			t.Fatalf("the returned lease must be releasable: %v", err)
		}
		if claims := activeFor(t, store); len(claims) != 0 {
			t.Fatalf("releasing the lease left claims active: %+v", claims)
		}
	})
}

// When recording a later pool fails, the claims already recorded are rolled
// back; a rollback that also fails is reported, never swallowed.
func TestAdmitReportsClaimRollbackErrors(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "capacity.db")
	store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: dbPath})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	triggerDB, err := sql.Open("sqlite", "file:"+url.PathEscape(dbPath)+"?_pragma=busy_timeout(1000)")
	if err != nil {
		t.Fatal(err)
	}
	defer triggerDB.Close()
	_, err = triggerDB.ExecContext(ctx, `CREATE TRIGGER reject_capacity_release
BEFORE UPDATE OF status ON capacity_claims
WHEN NEW.status = 'released'
BEGIN SELECT RAISE(ABORT, 'forced release failure'); END`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = triggerDB.ExecContext(ctx, `CREATE TRIGGER reject_cpu_claim
BEFORE INSERT ON capacity_claims
WHEN NEW.resource_kind = 'cpu'
BEGIN SELECT RAISE(ABORT, 'forced record failure'); END`)
	if err != nil {
		t.Fatal(err)
	}
	broker := NewBrokerWithSource(store, &countingSource{cores: 4, memory: hostinventory.Memory{TotalBytes: 100, AvailableBytes: 100}})
	lease, verdict, err := broker.Admit(ctx, Work{OwnerID: "test:rollback-error", Demand: Demand{RAMBytes: 60, CPUMilli: 1_000}})
	if lease != nil || verdict.Kind == internalcapacity.VerdictGrant {
		t.Fatalf("Admit = (%v, %+v), want no grant after the CPU claim could not be recorded", lease != nil, verdict)
	}
	if err == nil || !strings.Contains(err.Error(), "forced record failure") || !strings.Contains(err.Error(), "forced release failure") {
		t.Fatalf("rollback failure was not returned: %v", err)
	}
	claims, err := store.ListClaims(ctx, internalcapacity.ClaimFilter{OwnerKind: internalcapacity.OwnerKindOp, OwnerID: "test:rollback-error", Statuses: internalcapacity.ActiveClaimStatuses()})
	if err != nil || len(claims) != 1 {
		t.Fatalf("claim state after forced rollback error = %+v, %v; want retained active claim and surfaced error", claims, err)
	}
}

func TestBrokerAdmissionSerializesAcrossProcesses(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "capacity.db")
	ctx := context.Background()
	store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: dbPath})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	startPath := filepath.Join(dir, "start")
	finishPath := filepath.Join(dir, "finish")
	cmds := make([]*exec.Cmd, 2)
	waited := make([]bool, len(cmds))
	for i := range cmds {
		cmd := exec.Command(os.Args[0], "-test.run=^TestBrokerAdmissionSubprocessHelper$")
		cmd.Env = append(os.Environ(),
			"CAPACITY_ADMISSION_HELPER=1",
			"CAPACITY_ADMISSION_DB="+dbPath,
			"CAPACITY_ADMISSION_DIR="+dir,
			fmt.Sprintf("CAPACITY_ADMISSION_ID=%d", i),
			"CAPACITY_ADMISSION_START="+startPath,
			"CAPACITY_ADMISSION_FINISH="+finishPath,
		)
		if err := cmd.Start(); err != nil {
			t.Fatalf("start helper %d: %v", i, err)
		}
		cmds[i] = cmd
	}
	defer func() {
		_ = os.WriteFile(finishPath, []byte("done"), 0o600)
		for i, cmd := range cmds {
			if cmd.Process != nil && !waited[i] {
				_ = cmd.Process.Kill()
				_, _ = cmd.Process.Wait()
			}
		}
	}()
	for i := range cmds {
		waitForFile(t, filepath.Join(dir, fmt.Sprintf("ready-%d", i)))
	}
	if err := os.WriteFile(startPath, []byte("go"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := range cmds {
		waitForFile(t, filepath.Join(dir, fmt.Sprintf("result-%d", i)))
	}
	results := []string{}
	for i := range cmds {
		result, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("result-%d", i)))
		if err != nil {
			t.Fatal(err)
		}
		results = append(results, strings.TrimSpace(string(result)))
	}
	grants, denies := 0, 0
	for _, result := range results {
		switch result {
		case "grant":
			grants++
		case "deny":
			denies++
		default:
			t.Fatalf("unexpected child admission result %q", result)
		}
	}
	if grants != 1 || denies != 1 {
		t.Fatalf("independent brokers admitted overlapping claims: results=%v", results)
	}
	if err := os.WriteFile(finishPath, []byte("done"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i, cmd := range cmds {
		err := cmd.Wait()
		waited[i] = true
		if err != nil {
			t.Fatalf("helper %d: %v", i, err)
		}
	}
}

// Work admitted while the control plane holds the ledger lock waits for it,
// whether or not the work may reclaim idle capacity.
func TestBrokerAdmissionWaitsForControlPlaneCrossProcessLedgerLock(t *testing.T) {
	for name, noReclaim := range map[string]string{"may reclaim": "0", "no reclaim": "1"} {
		t.Run(name, func(t *testing.T) { admissionWaitsForControlPlaneLedgerLock(t, noReclaim) })
	}
}

func admissionWaitsForControlPlaneLedgerLock(t *testing.T, noReclaim string) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "capacity.db")
	store, err := internalcapacity.NewSQLiteStore(context.Background(), internalcapacity.Config{DBPath: dbPath})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	unlock, err := internalcapacity.LockAdmissionPath(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	startPath := filepath.Join(dir, "start")
	cmd := exec.Command(os.Args[0], "-test.run=^TestBrokerAdmissionSubprocessHelper$")
	cmd.Env = append(os.Environ(),
		"CAPACITY_ADMISSION_HELPER=1",
		"CAPACITY_ADMISSION_DB="+dbPath,
		"CAPACITY_ADMISSION_DIR="+dir,
		"CAPACITY_ADMISSION_ID=lock-held",
		"CAPACITY_ADMISSION_START="+startPath,
		"CAPACITY_ADMISSION_FINISH="+filepath.Join(dir, "finish"),
		"CAPACITY_ADMISSION_TIMEOUT=250ms",
		"CAPACITY_ADMISSION_NORECLAIM="+noReclaim,
	)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		if cmd.Process != nil && !waited {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
	}()
	waitForFile(t, filepath.Join(dir, "ready-lock-held"))
	if err := os.WriteFile(startPath, []byte("go"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitForFile(t, filepath.Join(dir, "result-lock-held"))
	result, err := os.ReadFile(filepath.Join(dir, "result-lock-held"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "finish"), []byte("done"), 0o600); err != nil {
		t.Fatal(err)
	}
	err = cmd.Wait()
	waited = true
	if err != nil {
		t.Fatalf("helper process: %v", err)
	}
	if got := strings.TrimSpace(string(result)); got != "lock-timeout" {
		t.Fatalf("admission while control plane holds the ledger lock = %q, want lock-timeout", got)
	}
}

func TestBrokerConstructorWaitsForLedgerLockBeforeOpeningSQLite(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "capacity.db")
	unlock, err := internalcapacity.LockAdmissionPath(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	readyPath := filepath.Join(dir, "ready")
	resultPath := filepath.Join(dir, "result")
	cmd := exec.Command(os.Args[0], "-test.run=^TestBrokerConstructorSubprocessHelper$")
	cmd.Env = append(os.Environ(),
		"CAPACITY_CONSTRUCTOR_HELPER=1",
		"CAPACITY_CONSTRUCTOR_MODE=held-lock",
		"CAPACITY_CONSTRUCTOR_DB="+dbPath,
		"CAPACITY_CONSTRUCTOR_READY="+readyPath,
		"CAPACITY_CONSTRUCTOR_START="+filepath.Join(dir, "start"),
		"CAPACITY_CONSTRUCTOR_RESULT="+resultPath,
	)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		if cmd.Process != nil && !waited {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
	}()
	waitForFile(t, readyPath)
	if err := os.WriteFile(filepath.Join(dir, "start"), []byte("go"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitForFile(t, resultPath)
	result, err := os.ReadFile(resultPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("constructor helper: %v", err)
	}
	waited = true
	if got := strings.TrimSpace(string(result)); got != "lock-timeout" {
		t.Fatalf("constructor under held ledger lock = %q, want lock-timeout before SQLite open", got)
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatalf("constructor touched ledger before admission lock; stat error = %v", err)
	}
}

func TestBrokerConstructorsSerializeEmptyLedgerAcrossProcesses(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "capacity.db")
	startPath := filepath.Join(dir, "start")
	cmds := make([]*exec.Cmd, 2)
	waited := make([]bool, len(cmds))
	for i := range cmds {
		cmd := exec.Command(os.Args[0], "-test.run=^TestBrokerConstructorSubprocessHelper$")
		cmd.Env = append(os.Environ(),
			"CAPACITY_CONSTRUCTOR_HELPER=1",
			"CAPACITY_CONSTRUCTOR_MODE=parallel",
			"CAPACITY_CONSTRUCTOR_DB="+dbPath,
			"CAPACITY_CONSTRUCTOR_READY="+filepath.Join(dir, fmt.Sprintf("ready-%d", i)),
			"CAPACITY_CONSTRUCTOR_START="+startPath,
			"CAPACITY_CONSTRUCTOR_RESULT="+filepath.Join(dir, fmt.Sprintf("result-%d", i)),
			fmt.Sprintf("CAPACITY_CONSTRUCTOR_ID=%d", i),
		)
		if err := cmd.Start(); err != nil {
			t.Fatalf("start constructor helper %d: %v", i, err)
		}
		cmds[i] = cmd
	}
	defer func() {
		for i, cmd := range cmds {
			if cmd.Process != nil && !waited[i] {
				_ = cmd.Process.Kill()
				_, _ = cmd.Process.Wait()
			}
		}
	}()
	for i := range cmds {
		waitForFile(t, filepath.Join(dir, fmt.Sprintf("ready-%d", i)))
	}
	if err := os.WriteFile(startPath, []byte("go"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := range cmds {
		waitForFile(t, filepath.Join(dir, fmt.Sprintf("result-%d", i)))
	}
	for i, cmd := range cmds {
		result, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("result-%d", i)))
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(string(result)); got != "opened" {
			t.Errorf("constructor %d result = %q, want opened", i, got)
		}
		if err := cmd.Wait(); err != nil {
			t.Errorf("constructor helper %d: %v", i, err)
		}
		waited[i] = true
	}
}

func TestBrokerConstructorSubprocessHelper(t *testing.T) {
	if os.Getenv("CAPACITY_CONSTRUCTOR_HELPER") != "1" {
		return
	}
	ready := os.Getenv("CAPACITY_CONSTRUCTOR_READY")
	start := os.Getenv("CAPACITY_CONSTRUCTOR_START")
	result := os.Getenv("CAPACITY_CONSTRUCTOR_RESULT")
	if err := os.WriteFile(ready, []byte("ready"), 0o600); err != nil {
		t.Fatalf("write constructor readiness: %v", err)
	}
	waitForFile(t, start)
	var ctx context.Context
	var cancel context.CancelFunc
	if os.Getenv("CAPACITY_CONSTRUCTOR_MODE") == "held-lock" {
		ctx, cancel = context.WithTimeout(context.Background(), 300*time.Millisecond)
	} else {
		ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
	}
	defer cancel()
	broker, err := NewBroker(ctx, os.Getenv("CAPACITY_CONSTRUCTOR_DB"))
	if err != nil {
		status := "error"
		if strings.Contains(err.Error(), "initialization lock unavailable") {
			status = "lock-timeout"
		}
		if writeErr := os.WriteFile(result, []byte(status), 0o600); writeErr != nil {
			t.Fatalf("write constructor result: %v", writeErr)
		}
		return
	}
	if closeErr := broker.Close(); closeErr != nil {
		t.Fatalf("close constructed broker: %v", closeErr)
	}
	if err := os.WriteFile(result, []byte("opened"), 0o600); err != nil {
		t.Fatalf("write constructor result: %v", err)
	}
}

// TestBrokerAdmissionSubprocessHelper is the child entry point for the
// cross-process admission test above. Both processes use the same ledger path
// and deterministic host reading, while holding the first successful lease
// until the parent has observed both verdicts.
func TestBrokerAdmissionSubprocessHelper(t *testing.T) {
	if os.Getenv("CAPACITY_ADMISSION_HELPER") != "1" {
		return
	}
	dir := os.Getenv("CAPACITY_ADMISSION_DIR")
	id := os.Getenv("CAPACITY_ADMISSION_ID")
	dbPath := os.Getenv("CAPACITY_ADMISSION_DB")
	write := func(name, value string) {
		// Rename into place so a waiting parent never reads a half-written file.
		tmp := filepath.Join(dir, "."+name+".tmp")
		if err := os.WriteFile(tmp, []byte(value), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
			t.Fatalf("publish %s: %v", name, err)
		}
	}
	write("ready-"+id, "ready")
	waitForFile(t, os.Getenv("CAPACITY_ADMISSION_START"))
	timeout := 10 * time.Second
	if raw := os.Getenv("CAPACITY_ADMISSION_TIMEOUT"); raw != "" {
		parsed, parseErr := time.ParseDuration(raw)
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		timeout = parsed
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: dbPath})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	broker := NewBrokerWithSource(store, &countingSource{cores: 4, memory: hostinventory.Memory{TotalBytes: 100, AvailableBytes: 100}})
	lease, verdict, err := broker.Admit(ctx, Work{OwnerID: "child-" + id, Demand: Demand{RAMBytes: 60}, NoReclaim: os.Getenv("CAPACITY_ADMISSION_NORECLAIM") == "1"})
	if errors.Is(err, context.DeadlineExceeded) {
		write("result-"+id, "lock-timeout")
		waitForFile(t, os.Getenv("CAPACITY_ADMISSION_FINISH"))
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if lease != nil && verdict.Kind == internalcapacity.VerdictGrant {
		write("result-"+id, "grant")
		waitForFile(t, os.Getenv("CAPACITY_ADMISSION_FINISH"))
		if err := lease.Release(ctx); err != nil {
			t.Fatal(err)
		}
		return
	}
	if verdict.Kind != internalcapacity.VerdictDeny {
		t.Fatalf("unexpected verdict: %+v", verdict)
	}
	write("result-"+id, "deny")
}

func TestBrokerLeaseHeartbeatRenewalAndFences(t *testing.T) {
	ctx := context.Background()
	clock := &fakeClock{at: time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)}
	store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: filepath.Join(t.TempDir(), "capacity.db"), Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	broker := NewBrokerWithSource(store, &countingSource{cores: 4, memory: hostinventory.Memory{TotalBytes: 1 << 30, AvailableBytes: 1 << 30}})
	base, verdict, err := broker.Admit(ctx, Work{OwnerID: "test:renew", Demand: Demand{RAMBytes: 1024}})
	if err != nil || base == nil || verdict.Kind != internalcapacity.VerdictGrant {
		t.Fatalf("Acquire = (%v, %+v, %v)", base != nil, verdict, err)
	}
	renewable, ok := base.(RenewableLease)
	if !ok {
		t.Fatal("broker lease does not expose optional renewal")
	}
	claims, err := store.ListClaims(ctx, internalcapacity.ClaimFilter{OwnerKind: internalcapacity.OwnerKindOp, OwnerID: "test:renew", Statuses: internalcapacity.ActiveClaimStatuses()})
	if err != nil || len(claims) != 1 {
		t.Fatalf("claims before renewal = %d, %v", len(claims), err)
	}
	oldDeadline := *claims[0].HeartbeatDeadlineAt
	clock.advance(10 * time.Minute)
	if err := renewable.Heartbeat(ctx); err != nil {
		t.Fatalf("Heartbeat: %v", err)
	}
	renewed, err := store.GetClaim(ctx, claims[0].ClaimID)
	if err != nil {
		t.Fatal(err)
	}
	if renewed.Generation != claims[0].Generation || renewed.HeartbeatDeadlineAt == nil || !renewed.HeartbeatDeadlineAt.After(oldDeadline) {
		t.Fatalf("renewal changed generation or failed to move deadline: before=%+v after=%+v", claims[0], renewed)
	}
	if _, err := store.ReportActivity(ctx, renewed.ClaimID, renewed.Generation, internalcapacity.ActivityActive); err != nil {
		t.Fatal(err)
	}
	if err := renewable.Heartbeat(ctx); !errors.Is(err, internalcapacity.ErrStaleGeneration) {
		t.Fatalf("heartbeat after generation change = %v, want ErrStaleGeneration", err)
	}
	if err := base.Release(ctx); err != nil {
		t.Fatalf("Release: %v", err)
	}
	if err := renewable.Heartbeat(ctx); err == nil {
		t.Fatal("released lease was renewed")
	}
}

func TestBrokerLeaseHeartbeatCannotResurrectExpiredClaim(t *testing.T) {
	ctx := context.Background()
	clock := &fakeClock{at: time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)}
	store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: filepath.Join(t.TempDir(), "capacity.db"), Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	broker := NewBrokerWithSource(store, &countingSource{cores: 4, memory: hostinventory.Memory{TotalBytes: 1 << 30, AvailableBytes: 1 << 30}})
	base, verdict, err := broker.Admit(ctx, Work{OwnerID: "test:expired", Demand: Demand{RAMBytes: 1024}})
	if err != nil || base == nil || verdict.Kind != internalcapacity.VerdictGrant {
		t.Fatalf("Acquire = (%v, %+v, %v)", base != nil, verdict, err)
	}
	renewable := base.(RenewableLease)
	clock.advance(OperationLeaseTTL + time.Second)
	if err := renewable.Heartbeat(ctx); !errors.Is(err, internalcapacity.ErrStaleGeneration) {
		t.Fatalf("heartbeat after deadline without sweep = %v, want ErrStaleGeneration", err)
	}
	beforeSweep, err := store.ListClaims(ctx, internalcapacity.ClaimFilter{OwnerKind: internalcapacity.OwnerKindOp, OwnerID: "test:expired"})
	if err != nil || len(beforeSweep) != 1 || beforeSweep[0].HeartbeatDeadlineAt == nil || !beforeSweep[0].HeartbeatDeadlineAt.Before(clock.Now()) {
		t.Fatalf("unswept expired claim changed after refused renewal: %+v, %v", beforeSweep, err)
	}
	if _, err := store.ExpireStaleClaims(ctx, clock.Now(), nil); err != nil {
		t.Fatal(err)
	}
	if err := renewable.Heartbeat(ctx); !errors.Is(err, internalcapacity.ErrStaleGeneration) {
		t.Fatalf("heartbeat after expiry sweep = %v, want ErrStaleGeneration", err)
	}
	claims, err := store.ListClaims(ctx, internalcapacity.ClaimFilter{OwnerKind: internalcapacity.OwnerKindOp, OwnerID: "test:expired"})
	if err != nil || len(claims) != 1 || claims[0].Status != internalcapacity.StatusExpired {
		t.Fatalf("expired claim after failed heartbeat = %+v, %v", claims, err)
	}
}

// A builder that is killed (a health sweep's context deadline sends SIGKILL, so
// no deferred release runs) must stop holding capacity: its claim carries a
// deadline of three heartbeat intervals, renewed while it lives, and the stale
// sweep expires it once heartbeats stop.
func TestKilledOwnerClaimExpiresThreeHeartbeatIntervalsAfterItsLastRenewal(t *testing.T) {
	ctx := context.Background()
	clock := &fakeClock{at: time.Date(2026, 11, 20, 20, 46, 0, 0, time.UTC)}
	store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: filepath.Join(t.TempDir(), "capacity.db"), Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	broker := NewBrokerWithSource(store, &countingSource{cores: 4, memory: hostinventory.Memory{TotalBytes: 1 << 30, AvailableBytes: 1 << 30}})
	lease, verdict, err := broker.Admit(ctx, Work{OwnerID: "cli-install:resource-demo:run", Demand: Demand{RAMBytes: 394 << 20}})
	if err != nil || lease == nil || verdict.Kind != internalcapacity.VerdictGrant {
		t.Fatalf("Acquire = (%v, %+v, %v)", lease != nil, verdict, err)
	}
	interval := RecommendedLeaseHeartbeatInterval()
	status := func() internalcapacity.CapacityClaim {
		claims, err := store.ListClaims(ctx, internalcapacity.ClaimFilter{OwnerKind: internalcapacity.OwnerKindOp, OwnerID: "cli-install:resource-demo:run"})
		if err != nil || len(claims) != 1 {
			t.Fatalf("claims = %+v, %v", claims, err)
		}
		return claims[0]
	}
	if holder := status().Holder; holder.IsZero() || holder != internalcapacity.CurrentHolder() || holder.PID != os.Getpid() {
		t.Fatalf("operation claim holder = %+v, want this process %+v", holder, internalcapacity.CurrentHolder())
	}
	if deadline := status().HeartbeatDeadlineAt; deadline == nil || deadline.Sub(clock.Now()) != 3*interval {
		t.Fatalf("deadline = %v, want 3 heartbeat intervals (%s) after acquisition", deadline, 3*interval)
	}

	// While heartbeats arrive each interval, sweeping never expires it.
	for i := 0; i < 4; i++ {
		clock.advance(interval)
		if err := lease.(RenewableLease).Heartbeat(ctx); err != nil {
			t.Fatalf("heartbeat %d: %v", i, err)
		}
		if _, err := store.ExpireStaleClaims(ctx, clock.Now(), nil); err != nil {
			t.Fatal(err)
		}
		if got := status().Status; got != internalcapacity.StatusGranted {
			t.Fatalf("live builder's claim is %s after heartbeat %d", got, i)
		}
	}

	// The builder is killed: heartbeats stop, and the sweep expires the claim.
	clock.advance(3*interval + time.Second)
	if _, err := store.ExpireStaleClaims(ctx, clock.Now(), nil); err != nil {
		t.Fatal(err)
	}
	if got := status().Status; got != internalcapacity.StatusExpired {
		t.Fatalf("killed builder's claim is %s, want expired", got)
	}
}

func TestAcquireRollsBackFirstClaimWhenSecondResourceIsDenied(t *testing.T) {
	ctx := context.Background()
	store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: filepath.Join(t.TempDir(), "capacity.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	broker := NewBrokerWithSource(store, &countingSource{cores: 4, memory: hostinventory.Memory{TotalBytes: 100, AvailableBytes: 100}})
	lease, verdict, err := broker.Admit(ctx, Work{OwnerID: "test:rollback", Demand: Demand{RAMBytes: 60, CPUMilli: 5_000}})
	if err != nil {
		t.Fatal(err)
	}
	if lease != nil || verdict.Kind != internalcapacity.VerdictDeny {
		t.Fatalf("Acquire = (%v, %+v), want denial after RAM claim", lease != nil, verdict)
	}
	claims, err := store.ListClaims(ctx, internalcapacity.ClaimFilter{OwnerKind: internalcapacity.OwnerKindOp, OwnerID: "test:rollback", Statuses: internalcapacity.ActiveClaimStatuses()})
	if err != nil {
		t.Fatal(err)
	}
	if len(claims) != 0 {
		t.Fatalf("partial admission left active claims: %+v", claims)
	}
}

func waitForFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		} else if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("stat %s: %v", path, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", path)
}

func admissionLockPath(t *testing.T, path string) string {
	t.Helper()
	lock, err := internalcapacity.AdmissionLockPath(path)
	if err != nil {
		t.Fatal(err)
	}
	return lock
}

// TestBrokerChargesConcurrentOperationBudgetsAboveObservedHostLoad replays the
// 2026-11-12 image-tools burst: four CPU Stable Diffusion jobs, each declaring
// 4 cores and 8 GiB, arrived within seconds on a 32-core host already at load
// 22 with 26 of 61 GiB available. Host sensing (load average, MemAvailable) had
// not yet observed any job's use, so each admission must still be charged for
// the operation budgets granted before it. The burst may run only what fits;
// the rest must be refused without error so the owner queues and retries.
func TestBrokerChargesConcurrentOperationBudgetsAboveObservedHostLoad(t *testing.T) {
	ctx := context.Background()
	store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: filepath.Join(t.TempDir(), "capacity.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	const gib = int64(1) << 30
	host := &countingSource{
		cores:  32,
		load:   hostinventory.Load{Load1: 22},
		memory: hostinventory.Memory{TotalBytes: uint64(61 * gib), AvailableBytes: uint64(26 * gib)},
	}
	broker := NewBrokerWithSource(store, host)
	request := func(job int) Work {
		return Work{OwnerID: fmt.Sprintf("image-tools:job-%d:sd", job), Tier: "batch", Demand: Demand{RAMBytes: 8 * gib, CPUMilli: 4_000}, NoReclaim: true}
	}

	var leases []RenewableLease
	for job := 1; job <= 4; job++ {
		lease, verdict, err := broker.Admit(ctx, request(job))
		if err != nil {
			t.Fatalf("job %d: refusal must be a verdict, not an error: %v", job, err)
		}
		if lease != nil {
			leases = append(leases, lease)
			continue
		}
		if verdict.Kind == internalcapacity.VerdictGrant {
			t.Fatalf("job %d: grant verdict without a lease", job)
		}
	}
	// 22 observed cores + 2 x 4 claimed = 30 of 32; a third job needs 34.
	if len(leases) != 2 {
		t.Fatalf("burst admitted %d CPU diffusion jobs, want 2 (observed load 22/32 leaves room for two 4-core budgets)", len(leases))
	}

	// Releasing one admitted job makes room for exactly one queued job.
	if err := leases[0].Release(ctx); err != nil {
		t.Fatal(err)
	}
	if lease, verdict, err := broker.Admit(ctx, request(5)); err != nil || lease == nil {
		t.Fatalf("queued job was not admitted after a release: verdict=%+v err=%v", verdict, err)
	}
	if lease, verdict, err := broker.Admit(ctx, request(6)); err != nil || lease != nil {
		t.Fatalf("second queued job admitted beyond capacity: verdict=%+v err=%v", verdict, err)
	}
}

// An admitted claim reads active, its work-owner reports idle and active as the
// work stops and starts, and every report advances the generation, so the lease must adopt it or its next heartbeat is
// refused as stale.
func TestBrokerLeaseReportsActivityOnEveryClaimAndKeepsHeartbeating(t *testing.T) {
	ctx := context.Background()
	clock := &fakeClock{at: time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)}
	store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: filepath.Join(t.TempDir(), "capacity.db"), Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	broker := NewBrokerWithSource(store, &countingSource{cores: 4, memory: hostinventory.Memory{TotalBytes: 1 << 30, AvailableBytes: 1 << 30}})
	base, verdict, err := broker.Admit(ctx, Work{OwnerID: "test:activity", Demand: Demand{RAMBytes: 1024, CPUMilli: 1000}})
	if err != nil || base == nil || verdict.Kind != internalcapacity.VerdictGrant {
		t.Fatalf("Acquire = (%v, %+v, %v)", base != nil, verdict, err)
	}
	reporter, ok := base.(ActivityReporter)
	if !ok {
		t.Fatal("broker lease does not expose activity reporting")
	}
	states := func() []string {
		claims, err := store.ListClaims(ctx, internalcapacity.ClaimFilter{OwnerKind: internalcapacity.OwnerKindOp, OwnerID: "test:activity", Statuses: internalcapacity.ActiveClaimStatuses()})
		if err != nil || len(claims) != 2 {
			t.Fatalf("claims = %d, %v", len(claims), err)
		}
		return []string{claims[0].ActivityState, claims[1].ActivityState}
	}
	if got := states(); got[0] != internalcapacity.ActivityActive || got[1] != internalcapacity.ActivityActive {
		t.Fatalf("work holds its claims while it runs, so they must be admitted active: %v", got)
	}
	for _, active := range []bool{false, true, true, false, true} {
		if err := reporter.ReportActivity(ctx, active); err != nil {
			t.Fatalf("ReportActivity(%v): %v", active, err)
		}
		want := internalcapacity.ActivityIdle
		if active {
			want = internalcapacity.ActivityActive
		}
		if got := states(); got[0] != want || got[1] != want {
			t.Fatalf("after reporting active=%v: %v", active, got)
		}
		if err := base.(RenewableLease).Heartbeat(ctx); err != nil {
			t.Fatalf("heartbeat after an activity report: %v", err)
		}
	}
	if err := base.Release(ctx); err != nil {
		t.Fatal(err)
	}
	if err := reporter.ReportActivity(ctx, true); err == nil {
		t.Fatal("a released lease accepted an activity report")
	}
}
