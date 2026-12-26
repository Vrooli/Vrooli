package capacity

import (
	"context"
	"testing"
	"time"

	engine "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

func measuredGPUSnapshot(totalGiB, usedGiB int64) hostinventory.Snapshot {
	snapshot := gpuSnapshot(totalGiB, usedGiB)
	snapshot.GPUs[0].VRAMTotalStatus, snapshot.GPUs[0].VRAMUsedStatus = "measured", "measured"
	return snapshot
}

func poolNamed(t *testing.T, out UsageOutput, name string) PoolUsage {
	t.Helper()
	for _, pool := range out.Pools {
		if pool.Pool == name {
			return pool
		}
	}
	t.Fatalf("no pool %q in %+v", name, out.Pools)
	return PoolUsage{}
}

// The usage view is a projection of the record: a week grid of firm use by
// local hour, the forecast for the day ahead, and the present reading taken
// with the same sampler the record is written with.
func TestUsageProjectsTheRecord(t *testing.T) {
	ctx := context.Background()
	svc := testService(t, measuredGPUSnapshot(16, 6), nil)
	now := svc.now()
	store, err := svc.openStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	usage := store.(engine.UsageRepository)
	gpu := kernel.VRAM("index-0")
	sameHourLastWeek := now.Add(-7 * 24 * time.Hour)
	for _, sample := range []engine.UsageSample{
		{Pool: gpu, At: sameHourLastWeek, Total: gib(16), Used: gib(12), Firm: gib(8), Held: gib(10)},
		{Pool: gpu, At: sameHourLastWeek.Add(10 * time.Minute), Total: gib(16), Used: gib(4), Firm: gib(4), Held: gib(4)},
		{Pool: gpu, At: sameHourLastWeek.Add(2 * time.Hour), Total: gib(16), Used: gib(2), Firm: gib(2), Held: 0},
	} {
		if err := usage.RecordUsage(ctx, []engine.UsageSample{sample}); err != nil {
			t.Fatal(err)
		}
	}
	held, err := store.CreateClaim(ctx, engine.CapacityClaim{OwnerKind: engine.OwnerKindResource, OwnerID: "whisper", ResourceKind: engine.ResourceKindVRAM, AmountBytes: gib(2), Status: engine.StatusGranted}, time.Hour)
	if err != nil || held.ClaimID == "" {
		t.Fatal(err)
	}
	_ = store.Close()

	out, err := svc.Usage(ctx, UsageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	pool := poolNamed(t, out, "vram:index-0")
	if pool.ResourceKind != engine.ResourceKindVRAM || pool.GPUIndex == nil || *pool.GPUIndex != 0 || pool.Total != gib(16) || pool.Hours != 2 {
		t.Fatalf("pool identity or history = %+v", pool)
	}
	local := sameHourLastWeek.Local()
	if got := pool.Week[int(local.Weekday())][local.Hour()]; got != 50 {
		t.Errorf("week cell for the recorded hour = %d%%, want 50%% (firm peak 8 of 16 GiB)", got)
	}
	empty := local.Add(5 * time.Hour)
	if got := pool.Week[int(empty.Weekday())][empty.Hour()]; got != -1 {
		t.Errorf("week cell with no history = %d, want -1", got)
	}
	if pool.PeakUsedPct != 75 {
		t.Errorf("peak occupied = %d%%, want 75%% (12 of 16 GiB)", pool.PeakUsedPct)
	}
	if len(pool.Ahead) != 24 || !pool.Ahead[0].Known || pool.Ahead[0].Firm != gib(8) || pool.Ahead[0].Room != gib(8) {
		t.Fatalf("forecast for this hour = %+v, want known, 8 GiB firm, 8 GiB room", pool.Ahead[0])
	}
	if pool.Ahead[1].Known || !pool.Ahead[2].Known || pool.Ahead[2].Room != gib(14) {
		t.Errorf("forecast ahead = %+v / %+v, want hour +1 unknown and hour +2 with 14 GiB room", pool.Ahead[1], pool.Ahead[2])
	}
	// Now: 6 GiB shows on the device and the 2 GiB claim was never attributed,
	// so admission counts 8 occupied and 8 free, with 2 held.
	if pool.Now == nil || pool.Now.Measured == nil || *pool.Now.Measured != gib(6) || pool.Now.Used != gib(8) || pool.Now.Free != gib(8) || pool.Now.Held != gib(2) {
		t.Fatalf("present reading = %+v, want 8 occupied, 8 free, 2 held", pool.Now)
	}

	if only := (UsageRequest{Pool: "ram"}); true {
		filtered, err := svc.Usage(ctx, only)
		if err != nil {
			t.Fatal(err)
		}
		for _, pool := range filtered.Pools {
			if pool.ResourceKind != engine.ResourceKindRAM {
				t.Errorf("pool filter let %s through", pool.Pool)
			}
		}
	}
}

func TestUsageAdmissionsGroupAnswersByOwnerFamily(t *testing.T) {
	hour := time.Date(2026, 12, 10, 3, 0, 0, 0, time.UTC)
	gpu, ram := kernel.VRAM("index-0"), kernel.RAM
	rows := admissionUsage([]engine.AdmissionCount{
		{Hour: hour, Pool: ram, Owner: "cli-install", Tier: "batch", Verdict: engine.VerdictGrant, Count: 40, AmountSum: 40 * 394},
		{Hour: hour.Add(time.Hour), Pool: ram, Owner: "cli-install", Tier: "batch", Verdict: engine.VerdictGrant, Count: 2, AmountSum: 2 * 394},
		{Hour: hour, Pool: ram, Owner: "cli-install", Tier: "batch", Verdict: engine.VerdictDeny, Count: 1, AmountSum: 394},
		{Hour: hour, Pool: gpu, Owner: "forge", Tier: "batch", Verdict: engine.VerdictQueue, Count: 3, AmountSum: 27},
		{Hour: hour, Pool: gpu, Owner: "forge", Tier: "batch", Verdict: engine.VerdictDegrade, Count: 1, AmountSum: 9},
	}, "")
	if len(rows) != 2 {
		t.Fatalf("rows = %+v, want one per owner family, pool and tier", rows)
	}
	if first := rows[0]; first.Owner != "cli-install" || first.Granted != 42 || first.Denied != 1 || first.Queued != 0 || first.AmountSum != 43*394 {
		t.Errorf("busiest family first = %+v, want cli-install with 42 granted and 1 denied", first)
	}
	if second := rows[1]; second.Owner != "forge" || second.Granted != 1 || second.Queued != 3 || second.Denied != 0 {
		t.Errorf("second = %+v, want forge with 1 granted (a degrade is a grant) and 3 queued", second)
	}
	if only := admissionUsage([]engine.AdmissionCount{{Pool: ram, Owner: "a", Count: 1}, {Pool: gpu, Owner: "b", Count: 1}}, "vram"); len(only) != 1 || only[0].Owner != "b" {
		t.Errorf("pool filter = %+v, want only the vram row", only)
	}
}

func TestRecentUsageKeepsElapsedHoursAndCapacityAcrossFallBack(t *testing.T) {
	now := time.Date(2026, 11, 1, 6, 45, 0, 0, time.UTC)
	var rows []engine.UsageHour
	for _, offset := range []int{-24, -23, -1, 0} {
		rows = append(rows, engine.UsageHour{Pool: "ram", Hour: now.Truncate(time.Hour).Add(time.Duration(offset) * time.Hour), Samples: 3, Total: int64(32 + offset), UsedMean: 4, UsedPeak: 7})
	}
	pool := poolUsage(rows, "", now)[0]
	h := pool.RecentHours
	if len(h) != 3 || pool.Hours != 4 || h[1].Hour != "2026-11-01T05:00:00Z" || h[2].Hour != "2026-11-01T06:00:00Z" || h[1].Total != 31 || h[2].Total != 32 {
		t.Fatalf("hours: %+v", h)
	}
}

func TestUsageNormalizesEachRecordedHour(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Hour)
	const gib = 1 << 30
	hours := []engine.UsageHour{
		{Pool: "ram", Hour: now.Add(-2 * time.Hour), Samples: 4, Total: 8 * gib, UsedPeak: 7 * gib, UsedMean: 6 * gib},
		{Pool: "ram", Hour: now.Add(-time.Hour), Samples: 1},
		{Pool: "ram", Hour: now, Samples: 1, Total: 16 * gib, UsedPeak: 8 * gib, UsedMean: 4 * gib},
	}
	got := poolUsage(hours, "", now)[0]
	if got.PeakUsedPct != 87 || got.MeanUsedPct != 50 {
		t.Fatalf("peak %d%%, mean %d%%, want 87%% and 50%% across hours with known capacity", got.PeakUsedPct, got.MeanUsedPct)
	}
}
