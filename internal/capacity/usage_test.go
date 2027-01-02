package capacity

import (
	"context"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

func usageByPool(samples []UsageSample) map[kernel.Pool]UsageSample {
	out := map[kernel.Pool]UsageSample{}
	for _, sample := range samples {
		out[sample.Pool] = sample
	}
	return out
}

// Deferred work is part of what is used and no part of what is firm: the
// forecast it reads must not be raised by its own runs.
func TestSampleUsageSeparatesDeferredWorkFromFirmUse(t *testing.T) {
	now := time.Date(2026, 12, 10, 3, 20, 0, 0, time.UTC)
	resident := seenLoaded(CapacityClaim{ClaimID: "resident", OwnerKind: OwnerKindResource, OwnerID: "ollama", ResourceKind: ResourceKindVRAM, GPUIndex: gpu(0), AmountBytes: 4 * gib, Status: StatusGranted}, now)
	training := seenLoaded(CapacityClaim{ClaimID: "training", OwnerKind: OwnerKindOp, OwnerID: "forge:job", ResourceKind: ResourceKindVRAM, GPUIndex: gpu(0), AmountBytes: 9 * gib, Status: StatusGranted, Deferred: true}, now)
	unloaded := CapacityClaim{ClaimID: "unloaded", OwnerKind: OwnerKindResource, OwnerID: "whisper", ResourceKind: ResourceKindVRAM, GPUIndex: gpu(0), AmountBytes: 1 * gib, Status: StatusGranted}
	released := CapacityClaim{ClaimID: "gone", OwnerKind: OwnerKindOp, OwnerID: "old", ResourceKind: ResourceKindVRAM, GPUIndex: gpu(0), AmountBytes: 8 * gib, Status: StatusReleased}

	samples := usageByPool(SampleUsage(workHost(13), []CapacityClaim{resident, training, unloaded, released}, DefaultPolicy(), now))
	vram := samples[poolOf(ResourceKindVRAM, gpu(0))]
	if vram.Total != 16*gib || vram.Used != 14*gib || vram.Firm != 5*gib || vram.Held != 14*gib {
		t.Fatalf("vram sample = %+v, want total 16, used 14 (13 seen + 1 unloaded), firm 5 (4 resident + 1 unloaded), held 14 GiB", vram)
	}
	ram := samples[kernel.RAM]
	if ram.Total != 64*gib || ram.Used != 24*gib || ram.Firm != 24*gib {
		t.Fatalf("ram sample = %+v, want 24 of 64 GiB used and firm", ram)
	}
	if cpu := samples[kernel.CPU]; cpu.Total != 16000 || cpu.Used != 4000 {
		t.Fatalf("cpu sample = %+v, want 4000 of 16000 millicores", cpu)
	}
}

func TestSampleUsageLeavesOutUnsensedPools(t *testing.T) {
	snapshot := workHost(0)
	snapshot.GPUs = nil
	snapshot.Memory.TotalBytes = 0
	samples := usageByPool(SampleUsage(snapshot, nil, DefaultPolicy(), time.Now()))
	if len(samples) != 1 || samples[kernel.CPU].Total == 0 {
		t.Fatalf("samples = %+v, want only the CPU pool: an unsensed pool is not recorded as empty", samples)
	}
}

func TestUsageRecordFoldsSamplesIntoHoursAndPrunes(t *testing.T) {
	ctx := context.Background()
	open, _ := admitTestStore(t)
	opened, err := open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	store := opened.(UsageRepository)
	hour := time.Date(2026, 12, 10, 3, 0, 0, 0, time.UTC)
	pool := kernel.VRAM("index-0")
	for i, sample := range []UsageSample{
		{Pool: pool, At: hour.Add(5 * time.Minute), Total: 16, Used: 6, Firm: 6, Held: 4},
		{Pool: pool, At: hour.Add(30 * time.Minute), Total: 16, Used: 14, Firm: 5, Held: 14},
		{Pool: pool, At: hour.Add(59 * time.Minute), Total: 16, Used: 4, Firm: 4, Held: 4},
		{Pool: pool, At: hour.Add(61 * time.Minute), Total: 16, Used: 2, Firm: 2, Held: 2},
		{Pool: kernel.RAM, At: hour.Add(-8 * 24 * time.Hour), Total: 64, Used: 30, Firm: 30, Held: 0},
	} {
		if err := store.RecordUsage(ctx, []UsageSample{sample}); err != nil {
			t.Fatalf("sample %d: %v", i, err)
		}
	}
	hours, err := store.ListUsage(ctx, hour)
	if err != nil || len(hours) != 2 {
		t.Fatalf("hours since %s = %+v, %v; want two", hour, hours, err)
	}
	first := hours[0]
	if !first.Hour.Equal(hour) || first.Samples != 3 || first.UsedPeak != 14 || first.UsedMean != 8 || first.FirmPeak != 6 || first.HeldPeak != 14 || first.Total != 16 {
		t.Fatalf("first hour = %+v, want 3 samples, used peak 14, mean 8, firm peak 6, held peak 14", first)
	}
	if err := store.PruneUsage(ctx, hour.Add(-7*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	all, err := store.ListUsage(ctx, hour.Add(-30*24*time.Hour))
	if err != nil || len(all) != 2 {
		t.Fatalf("after pruning a week back = %+v, %v; want the old RAM hour gone", all, err)
	}
}

func TestAdmissionAnswersAreCountedByOwnerFamily(t *testing.T) {
	ctx := context.Background()
	open, clk := admitTestStore(t)
	store, err := open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	opts := admitWorkOptions(workHost(2), clk, EnforceOn)
	fits := Work{OwnerID: "forge:job-1", Priority: PriorityBatch, NoReclaim: true, Parts: []Part{{ResourceKind: ResourceKindVRAM, GPUIndex: gpu(0), Amount: 9 * gib}}}
	if got, err := AdmitWork(ctx, store, fits, opts); err != nil || !got.Verdict.Granted() {
		t.Fatalf("first job: %+v %v", got, err)
	}
	second := fits
	second.OwnerID = "forge:job-2"
	if got, err := AdmitWork(ctx, store, second, opts); err != nil || got.Verdict.Granted() {
		t.Fatalf("second job should not fit: %+v %v", got, err)
	}
	counts, err := store.(UsageRepository).ListAdmissions(ctx, clk().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int64{}
	for _, count := range counts {
		if count.Owner != "forge" || count.Tier != "batch" || count.Pool != kernel.VRAM("index-0") {
			t.Fatalf("unexpected admission count %+v", count)
		}
		seen[count.Verdict] += count.Count
	}
	if seen[VerdictGrant] != 1 || seen[VerdictDeny+":"+string(kernel.Insufficient)] != 1 {
		t.Fatalf("admission counts = %v, want one grant and one deny (insufficient) for the forge family", seen)
	}
}

func TestForecastNeedsHistoryForEveryHourOfTheRun(t *testing.T) {
	monday := time.Date(2026, 12, 7, 2, 0, 0, 0, time.UTC)
	pool := kernel.VRAM("index-0")
	hours := []UsageHour{
		{Pool: pool, Hour: monday, FirmPeak: 3},
		{Pool: pool, Hour: monday.Add(time.Hour), FirmPeak: 9},
		{Pool: pool, Hour: monday.Add(-7 * 24 * time.Hour), FirmPeak: 5},
		{Pool: kernel.RAM, Hour: monday, FirmPeak: 20},
	}
	nextWeek := monday.Add(7 * 24 * time.Hour)
	if got := Forecast(hours, nextWeek, 90*time.Minute); got[pool] != 9 {
		t.Fatalf("forecast over two known hours = %v, want the higher peak 9", got)
	}
	if got := Forecast(hours, nextWeek, 30*time.Minute); got[pool] != 5 || got[kernel.RAM] != 20 {
		t.Fatalf("forecast inside one hour = %v, want the highest of both weeks (5) and RAM 20", got)
	}
	got := Forecast(hours, nextWeek, 3*time.Hour)
	if _, known := got[pool]; known {
		t.Fatalf("forecast = %v; a run reaching an hour with no history has no forecast", got)
	}
}

func TestQuietHours(t *testing.T) {
	overnight, err := ParseQuietHours(" 23:00-07:00 ")
	if err != nil || overnight.String() != "23:00-07:00" {
		t.Fatalf("parse = %v %v", overnight, err)
	}
	at := func(hour, minute int) time.Time { return time.Date(2026, 12, 10, hour, minute, 0, 0, time.Local) }
	for when, open := range map[time.Time]bool{at(23, 0): true, at(2, 30): true, at(6, 59): true, at(7, 0): false, at(12, 0): false, at(22, 59): false} {
		if overnight.Open(when) != open {
			t.Errorf("overnight window at %s = %t, want %t", when.Format("15:04"), !open, open)
		}
	}
	day, _ := ParseQuietHours("09:00-17:00")
	if !day.Open(at(12, 0)) || day.Open(at(8, 59)) || day.Open(at(17, 0)) {
		t.Error("a same-day window includes its start and excludes its end")
	}
	for _, bad := range []string{"", "23:00", "25:00-07:00", "07:00-07:00", "a-b"} {
		if _, err := ParseQuietHours(bad); err == nil {
			t.Errorf("ParseQuietHours(%q) accepted a malformed window", bad)
		}
	}
	if DefaultPolicy().QuietHours != "23:00-07:00" {
		t.Errorf("default quiet hours = %q", DefaultPolicy().QuietHours)
	}
}

// A resident that has reported idle for its full grace and can unload is not
// firm use: deferred work would reclaim it. The same resident while working is.
func TestSampleUsageDoesNotCountIdleYieldingResidentsAsFirm(t *testing.T) {
	now := time.Date(2026, 12, 10, 3, 20, 0, 0, time.UTC)
	idleSince := now.Add(-time.Hour)
	resident := unloadable(seenLoaded(CapacityClaim{
		ClaimID: "resident", OwnerKind: OwnerKindResource, OwnerID: "ollama", ResourceKind: ResourceKindVRAM, GPUIndex: gpu(0),
		AmountBytes: 8 * gib, Status: StatusGranted, Priority: PriorityService, YieldWhenIdle: true,
		ActivityState: ActivityIdle, LastActiveAt: &idleSince,
	}, now))
	pool := poolOf(ResourceKindVRAM, gpu(0))

	idle := usageByPool(SampleUsage(workHost(9), []CapacityClaim{resident}, DefaultPolicy(), now))[pool]
	if idle.Used != 9*gib || idle.Firm != 1*gib {
		t.Fatalf("idle resident: %+v, want 9 GiB used and 1 GiB firm (the unclaimed use)", idle)
	}
	resident.ActivityState = ActivityActive
	working := usageByPool(SampleUsage(workHost(9), []CapacityClaim{resident}, DefaultPolicy(), now))[pool]
	if working.Used != 9*gib || working.Firm != 9*gib {
		t.Fatalf("working resident: %+v, want 9 GiB used and firm", working)
	}
}

// CPU is shared in time: a burst to full every hour is normal and must not
// read as a full machine. The forecast uses the hour's mean for CPU and the
// hour's peak for memory.
func TestForecastUsesTheMeanForCPUAndThePeakForMemory(t *testing.T) {
	ctx := context.Background()
	open, _ := admitTestStore(t)
	opened, err := open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	store := opened.(UsageRepository)
	hour := time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC)
	for i, firm := range []int64{2000, 32000, 2000, 4000} {
		at := hour.Add(time.Duration(i) * 10 * time.Minute)
		if err := store.RecordUsage(ctx, []UsageSample{
			{Pool: kernel.CPU, At: at, Total: 32000, Used: firm, Firm: firm},
			{Pool: kernel.RAM, At: at, Total: 64 * gib, Used: firm * gib / 1000, Firm: firm * gib / 1000},
		}); err != nil {
			t.Fatal(err)
		}
	}
	hours, err := store.ListUsage(ctx, hour)
	if err != nil || len(hours) != 2 {
		t.Fatalf("hours = %+v, %v", hours, err)
	}
	expected := Forecast(hours, hour.Add(7*24*time.Hour), 30*time.Minute)
	if expected[kernel.CPU] != 10000 {
		t.Errorf("cpu forecast = %d millicores, want the hourly mean 10000, not the 32000 burst", expected[kernel.CPU])
	}
	if expected[kernel.RAM] != 32*gib {
		t.Errorf("ram forecast = %d, want the hourly peak 32 GiB", expected[kernel.RAM])
	}
}

// Sensing cannot attribute RAM or CPU to a claim, so deferred work is taken to
// use its grant there: its own run must not make the hour look busy to the
// next deferred job.
func TestSampleUsageTakesDeferredWorkOutOfFirmRAM(t *testing.T) {
	now := time.Date(2026, 12, 10, 3, 20, 0, 0, time.UTC)
	training := CapacityClaim{ClaimID: "training", OwnerKind: OwnerKindOp, OwnerID: "forge:job", ResourceKind: ResourceKindRAM, AmountBytes: 16 * gib, Status: StatusGranted, Deferred: true}
	build := CapacityClaim{ClaimID: "build", OwnerKind: OwnerKindOp, OwnerID: "cli-install:x", ResourceKind: ResourceKindRAM, AmountBytes: 1 * gib, Status: StatusGranted}
	ram := usageByPool(SampleUsage(workHost(0), []CapacityClaim{training, build}, DefaultPolicy(), now))[kernel.RAM]
	// 24 GiB observed includes the training run. Occupied counts both grants on
	// top (41). Firm takes the training's 16 out of the observation: 8 + 1.
	if ram.Used != 41*gib || ram.Firm != 9*gib {
		t.Fatalf("ram sample = %+v, want 41 GiB occupied and 9 GiB firm", ram)
	}
}

func TestUsageMeasurementExcludesInvisibleGrantsAndCPUProxies(t *testing.T) {
	now := time.Now()
	visible := seenLoaded(CapacityClaim{ClaimID: "visible", ResourceKind: ResourceKindVRAM, GPUIndex: gpu(0), AmountBytes: 6 * gib, Status: StatusGranted}, now)
	pending := CapacityClaim{ClaimID: "pending", ResourceKind: ResourceKindVRAM, GPUIndex: gpu(0), AmountBytes: 4 * gib, Status: StatusGranted}
	host := workHost(12)
	host.CPU.Cores = 8
	host.CPU.Utilization = nil
	host.Load.NormalizedLoad1 = 0.5
	samples := usageByPool(SampleUsage(host, []CapacityClaim{visible, pending}, DefaultPolicy(), now))
	v := samples[poolOf(ResourceKindVRAM, gpu(0))]
	if v.Measured == nil || *v.Measured != 12*gib || v.Used != 16*gib || v.Held != 10*gib {
		t.Fatalf("want measured 12, accounted 16, reserved 10 GiB, got %+v", v)
	}
	if cpu := samples[kernel.CPU]; cpu.Measured != nil || cpu.Used != 4000 {
		t.Fatalf("CPU proxy must only affect admission: %+v", cpu)
	}
}
