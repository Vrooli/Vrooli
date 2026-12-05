package capacity

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/testenv"
)

func TestDecayedPeak(t *testing.T) {
	t0 := time.Date(2026, 6, 23, 12, 0, 0, 0, time.UTC)
	hl := 10 * time.Minute

	// First sample (no prior): peak == observed.
	if got := DecayedPeak(0, 4*gib, time.Time{}, t0, hl); got != 4*gib {
		t.Errorf("first sample peak = %d, want %d", got, 4*gib)
	}
	// A new, larger observed sample always wins (working-set peak).
	if got := DecayedPeak(2*gib, 5*gib, t0, t0.Add(time.Minute), hl); got != 5*gib {
		t.Errorf("larger observed must win, got %d want %d", got, 5*gib)
	}
	// After exactly one half-life with a smaller observed, the prior peak halves
	// (and the decayed value still dominates the small observed).
	got := DecayedPeak(4*gib, 1*gib, t0, t0.Add(hl), hl)
	want := int64(2 * gib)
	if diff := got - want; diff > gib/100 || diff < -gib/100 {
		t.Errorf("one half-life decay = %d, want ~%d", got, want)
	}
	// The decayed peak never drops below the latest observed sample.
	if got := DecayedPeak(8*gib, 3*gib, t0, t0.Add(100*hl), hl); got != 3*gib {
		t.Errorf("fully decayed peak must floor at observed, got %d want %d", got, 3*gib)
	}
}

// TestSampleObservedUsagePersistsNativeResourceWorker verifies the periodic
// claim sampler carries an exact native systemd-scope attribution through to
// the persisted observation. This guards against a mapped worker being
// recorded as an idle zero-byte sample.
func TestSampleObservedUsagePersistsNativeResourceWorker(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 4, 21, 30, 0, 0, time.UTC)
	clk := testenv.NewClock(now)
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: clk})
	})
	claim := sampleClaim()
	claim.OwnerID = "nemotron-stt"
	created, err := store.CreateClaim(ctx, claim, time.Hour)
	if err != nil {
		t.Fatalf("create claim: %v", err)
	}

	const pid = 4104407
	procRoot := t.TempDir()
	pidDir := filepath.Join(procRoot, strconv.Itoa(pid))
	if err := os.MkdirAll(pidDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cgroup := "0::/user.slice/user-1000.slice/user@1000.service/vrooli.slice/vrooli-services.slice/vrooli-service-resource-nemotron-stt-service-80c6be1d20ef43e6.scope\n"
	if err := os.WriteFile(filepath.Join(pidDir, "cgroup"), []byte(cgroup), 0o644); err != nil {
		t.Fatal(err)
	}
	attr := DockerAttributor{
		Cgroup:         procCgroupSource{procRoot: procRoot},
		NativeResource: procSystemdResourceSource{procRoot: procRoot},
	}
	const usedBytes = uint64(998244352)
	snapshot := snapshotWithProcs(hostinventory.GPUProcess{
		GPUIndex: 0, PID: pid, ProcessName: "nemo-speech", UsedBytes: usedBytes,
	})

	if sampled := SampleObservedUsage(ctx, store, []CapacityClaim{created}, snapshot, attr, DefaultPolicy(), now); sampled != 1 {
		t.Fatalf("sampled %d claims, want 1", sampled)
	}
	got, err := store.GetClaim(ctx, created.ClaimID)
	if err != nil {
		t.Fatalf("read sampled claim: %v", err)
	}
	if got.ObservedBytes != int64(usedBytes) || got.ObservedPeakBytes != int64(usedBytes) {
		t.Fatalf("persisted observed=%d peak=%d, want %d/%d", got.ObservedBytes, got.ObservedPeakBytes, usedBytes, usedBytes)
	}
}

// TestSampleObservedUsagePersistsAndDecays proves a sweep sample records the
// observed footprint + peak, and that a later idle reading decays (not erases)
// the peak — the idle-snapshot trap.
func TestSampleObservedUsagePersistsAndDecays(t *testing.T) {
	ctx := context.Background()
	t0 := time.Date(2026, 6, 23, 12, 0, 0, 0, time.UTC)
	clk := testenv.NewClock(t0)
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: clk})
	})

	c := sampleClaim() // owner whisper, gpu 0
	created, err := store.CreateClaim(ctx, c, time.Hour)
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	attr := fakeAttributor{1000: {ContainerName: "/vrooli-whisper-1", OwnerID: "whisper"}}
	snap := snapshotWithProcs(hostinventory.GPUProcess{GPUIndex: 0, PID: 1000, ProcessName: "whisper", UsedBytes: 4 * uint64(gib)})
	policy := DefaultPolicy()

	// First sample at a real working footprint.
	if n := SampleObservedUsage(ctx, store, []CapacityClaim{created}, snap, attr, policy, t0); n != 1 {
		t.Fatalf("sampled %d claims, want 1", n)
	}
	got, _ := store.GetClaim(ctx, created.ClaimID)
	if got.ObservedBytes != 4*gib || got.ObservedPeakBytes != 4*gib {
		t.Fatalf("after sample observed=%d peak=%d, want 4GiB/4GiB", got.ObservedBytes, got.ObservedPeakBytes)
	}
	if got.Generation != created.Generation {
		t.Errorf("RecordObserved must NOT bump generation: %d -> %d", created.Generation, got.Generation)
	}

	// Later: whisper idle (no GPU process attributes to it). Observed drops to 0
	// but the peak only decays — it must not be erased by the idle reading.
	idleSnap := snapshotWithProcs()
	later := t0.Add(policy.ObservedPeakHalflife) // one half-life on
	clk.Advance(policy.ObservedPeakHalflife)
	idleSnap.FieldProvenance = map[string]hostinventory.Provenance{"gpu_processes": {ObservedAt: later}}
	SampleObservedUsage(ctx, store, []CapacityClaim{got}, idleSnap, attr, policy, later)
	got2, _ := store.GetClaim(ctx, created.ClaimID)
	if got2.ObservedBytes != 0 {
		t.Errorf("idle observed = %d, want 0", got2.ObservedBytes)
	}
	if got2.ObservedPeakBytes == 0 {
		t.Error("peak must not be erased by a lone idle reading")
	}
	if want := int64(2 * gib); abs(got2.ObservedPeakBytes-want) > gib/50 {
		t.Errorf("decayed peak = %d, want ~%d (half of 4GiB)", got2.ObservedPeakBytes, want)
	}
}

func abs(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}

func TestSamplingDoesNotInventOperationBindingOrDuplicateMeasurements(t *testing.T) {
	ctx := context.Background()
	clk := testenv.NewClock(time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC))
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) { return NewSQLiteStore(ctx, Config{DBPath: path, Clock: clk}) })
	c := residentClaim("model")
	resource, err := store.CreateClaim(ctx, c, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	c.OwnerKind = OwnerKindOp
	c.OwnerID = "model:job1"
	op, err := store.CreateClaim(ctx, c, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	snap := snapshotWithProcs(hostinventory.GPUProcess{GPUIndex: 0, PID: 1, UsedBytes: uint64(2 * gib)})
	SampleObservedUsage(ctx, store, []CapacityClaim{resource, op}, snap, fakeAttributor{1: {OwnerID: "model"}}, DefaultPolicy(), clk.Now())
	a, _ := store.GetClaim(ctx, resource.ClaimID)
	b, _ := store.GetClaim(ctx, op.ClaimID)
	if a.ObservedBytes != 2*gib || b.ObservedAt != nil {
		t.Fatalf("same worker duplicated or unknown job zero-sampled: resource=%+v operation=%+v", a, b)
	}
	duplicate, err := store.CreateClaim(ctx, residentClaim("model"), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	SampleObservedUsage(ctx, store, []CapacityClaim{a, duplicate}, snap, fakeAttributor{1: {OwnerID: "model"}}, DefaultPolicy(), clk.Now().Add(time.Minute))
	a2, _ := store.GetClaim(ctx, a.ClaimID)
	d, _ := store.GetClaim(ctx, duplicate.ClaimID)
	if !a2.ObservedAt.Equal(*a.ObservedAt) || d.ObservedAt != nil {
		t.Fatalf("ambiguous claims were assigned measurements: %+v / %+v", a2, d)
	}
}
