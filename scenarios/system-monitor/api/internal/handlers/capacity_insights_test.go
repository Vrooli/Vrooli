package handlers

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"connectrpc.com/connect"
	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	engine "github.com/vrooli/vrooli/internal/capacity"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	capacitypb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
)

const gib = int64(1) << 30

// emptyWeek is the engine's marker for a pool with no history: every hour -1.
func emptyWeek() [7][24]int {
	var week [7][24]int
	for day := range week {
		for hour := range week[day] {
			week[day][hour] = -1
		}
	}
	return week
}

func unknownAhead(start time.Time) []capacityapp.ForecastHour {
	out := make([]capacityapp.ForecastHour, 24)
	for i := range out {
		out[i] = capacityapp.ForecastHour{Hour: start.Add(time.Duration(i) * time.Hour).Format(time.RFC3339)}
	}
	return out
}

func callUsage(t *testing.T, fake *fakeCapacityProvider, req *capacitypb.GetCapacityUsageRequest) *capacitypb.GetCapacityUsageResponse {
	t.Helper()
	resp, err := NewCapacityHandler(fake, slog.Default()).GetCapacityUsage(context.Background(), connect.NewRequest(req))
	if err != nil {
		t.Fatalf("GetCapacityUsage: %v", err)
	}
	return resp.Msg
}

// A pool the broker can read now but has no history for: the present reading
// is carried, every week cell stays "no history" (-1, never 0) and no forecast
// hour claims to be known.
func TestCapacityUsage_NoHistoryKeepsTheMarkers(t *testing.T) {
	measured := int64(16 * gib)
	start := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	fake := &fakeCapacityProvider{usage: capacityapp.UsageOutput{
		ObservedAt: start.Format(time.RFC3339), Since: start.Add(-30 * 24 * time.Hour).Format(time.RFC3339), QuietHours: "01:00-06:00",
		Pools: []capacityapp.PoolUsage{{
			Pool: "ram", ResourceKind: engine.ResourceKindRAM, Total: 64 * gib,
			Now:  &capacityapp.PoolNow{Measured: &measured, Used: 20 * gib, Firm: 12 * gib, Held: 8 * gib, Free: 44 * gib},
			Week: emptyWeek(), Ahead: unknownAhead(start),
		}},
	}}

	msg := callUsage(t, fake, &capacitypb.GetCapacityUsageRequest{})

	if msg.GetQuietHours() != "01:00-06:00" {
		t.Fatalf("quiet hours = %q, want the configured hours for the empty state", msg.GetQuietHours())
	}
	if len(msg.GetPools()) != 1 {
		t.Fatalf("pools = %d, want 1", len(msg.GetPools()))
	}
	pool := msg.GetPools()[0]
	if pool.GetHours() != 0 || pool.GetLastHour() != nil {
		t.Fatalf("a pool with no history must say so: hours=%d last_hour=%v", pool.GetHours(), pool.GetLastHour())
	}
	now := pool.GetNow()
	if now == nil || now.GetMeasured() != measured || now.GetUsed() != 20*gib || now.GetFirm() != 12*gib || now.GetHeld() != 8*gib || now.GetFree() != 44*gib {
		t.Fatalf("present reading not carried: %+v", now)
	}
	if len(pool.GetWeek()) != 7 {
		t.Fatalf("week rows = %d, want 7", len(pool.GetWeek()))
	}
	for _, day := range pool.GetWeek() {
		if len(day.GetFirmPct()) != 24 {
			t.Fatalf("weekday %d has %d hours, want 24", day.GetWeekday(), len(day.GetFirmPct()))
		}
		for hour, pct := range day.GetFirmPct() {
			if pct != -1 {
				t.Fatalf("weekday %d hour %d = %d, want -1 (no history)", day.GetWeekday(), hour, pct)
			}
		}
	}
	if len(pool.GetAhead()) != 24 {
		t.Fatalf("ahead = %d hours, want 24", len(pool.GetAhead()))
	}
	for _, hour := range pool.GetAhead() {
		if hour.GetKnown() {
			t.Fatalf("forecast hour %s claims history that does not exist", hour.GetHour())
		}
	}
}

// A pool with history: the week cells land on the right weekday and hour, the
// forecast and last hour are carried, and admission denials keep their reasons.
func TestCapacityUsage_PoolWithHistoryAndAdmissions(t *testing.T) {
	start := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	week := emptyWeek()
	week[3][14] = 100 // Wednesday 14:00 at the pool's ceiling
	week[0][2] = 5
	ahead := unknownAhead(start)
	ahead[0] = capacityapp.ForecastHour{Hour: ahead[0].Hour, Known: true, Firm: 10 * gib, Room: 14 * gib}
	gpu := 0
	fake := &fakeCapacityProvider{usage: capacityapp.UsageOutput{
		QuietHours: "01:00-06:00", Zone: "EST", UTCOffsetSeconds: -5 * 3600,
		Pools: []capacityapp.PoolUsage{{
			Pool: "vram:index-0", ResourceKind: engine.ResourceKindVRAM, GPUIndex: &gpu, Total: 24 * gib, Hours: 168,
			RecentHours: []capacityapp.HourUsage{{Samples: 2, Total: 8 * gib, UsedMean: 3 * gib}},
			LastHour:    &capacityapp.HourUsage{Hour: start.Add(-time.Hour).Format(time.RFC3339), Samples: 60, UsedPeak: 20 * gib, UsedMean: 15 * gib, FirmPeak: 18 * gib, HeldPeak: 9 * gib},
			Week:        week, Ahead: ahead, PeakUsedPct: 100, MeanUsedPct: 41,
		}},
		Admissions: []capacityapp.AdmissionUsage{{
			Owner: "model-forge", Pool: "vram:index-0", Tier: "batch", Granted: 4, Queued: 2, Denied: 3,
			DeniedBy: map[string]int64{"pressured": 1, "insufficient": 2}, AmountSum: 90 * gib,
		}},
	}}

	msg := callUsage(t, fake, &capacitypb.GetCapacityUsageRequest{Pool: "vram", Days: 14})
	if len(msg.Pools[0].RecentHours) != 0 {
		t.Fatal("history sent without request")
	}
	recent := callUsage(t, fake, &capacitypb.GetCapacityUsageRequest{Pool: "vram", Days: 14, IncludeRecent: true}).Pools[0].RecentHours
	if len(recent) != 1 || recent[0].Total != 8*gib || recent[0].UsedMean != 3*gib {
		t.Fatal("lost hourly evidence")
	}

	if fake.gotPool != "vram" || fake.gotDays != 14 {
		t.Fatalf("request forwarded as pool=%q days=%d, want vram/14", fake.gotPool, fake.gotDays)
	}
	if msg.GetZone() != "EST" || msg.GetUtcOffsetSeconds() != -5*3600 {
		t.Fatalf("host zone = %q %+d s, want EST -18000 s", msg.GetZone(), msg.GetUtcOffsetSeconds())
	}
	pool := msg.GetPools()[0]
	if pool.GetGpuIndex() != 0 || pool.GpuIndex == nil {
		t.Fatalf("gpu index lost for a vram pool")
	}
	if pool.GetNow() != nil {
		t.Fatalf("an unsensed present reading must stay unset, got %+v", pool.GetNow())
	}
	if got := pool.GetWeek()[3]; got.GetWeekday() != 3 || got.GetFirmPct()[14] != 100 {
		t.Fatalf("Wednesday 14:00 = %v, want 100 on weekday 3", got)
	}
	if got := pool.GetWeek()[0].GetFirmPct()[2]; got != 5 {
		t.Fatalf("Sunday 02:00 = %d, want 5", got)
	}
	if got := pool.GetAhead()[0]; !got.GetKnown() || got.GetFirm() != 10*gib || got.GetRoom() != 14*gib {
		t.Fatalf("forecast hour not carried: %+v", got)
	}
	if lh := pool.GetLastHour(); lh.GetSamples() != 60 || lh.GetFirmPeak() != 18*gib {
		t.Fatalf("last hour not carried: %+v", lh)
	}
	if pool.GetPeakUsedPct() != 100 || pool.GetMeanUsedPct() != 41 || pool.GetHours() != 168 {
		t.Fatalf("summary not carried: peak=%d mean=%d hours=%d", pool.GetPeakUsedPct(), pool.GetMeanUsedPct(), pool.GetHours())
	}
	adm := msg.GetAdmissions()[0]
	if adm.GetGranted() != 4 || adm.GetQueued() != 2 || adm.GetDenied() != 3 {
		t.Fatalf("admission counts = %d/%d/%d, want 4/2/3", adm.GetGranted(), adm.GetQueued(), adm.GetDenied())
	}
	if adm.GetDeniedBy()["pressured"] != 1 || adm.GetDeniedBy()["insufficient"] != 2 {
		t.Fatalf("denial reasons lost: %v", adm.GetDeniedBy())
	}
}

func TestCapacityUsage_RejectsAnUnknownPool(t *testing.T) {
	fake := &fakeCapacityProvider{}
	_, err := NewCapacityHandler(fake, slog.Default()).GetCapacityUsage(context.Background(), connect.NewRequest(&capacitypb.GetCapacityUsageRequest{Pool: "disk"}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("pool=disk: code %v, want invalid argument", connect.CodeOf(err))
	}
	if fake.gotPool != "" {
		t.Fatalf("an invalid request reached the engine")
	}
}

func TestCapacityUsage_EngineFailureIsInternal(t *testing.T) {
	fake := &fakeCapacityProvider{usageErr: errors.New("capacity store does not keep a usage record")}
	_, err := NewCapacityHandler(fake, slog.Default()).GetCapacityUsage(context.Background(), connect.NewRequest(&capacitypb.GetCapacityUsageRequest{}))
	if connect.CodeOf(err) != connect.CodeInternal {
		t.Fatalf("code %v, want internal", connect.CodeOf(err))
	}
}

// A queue holding one job back for a busy forecast and one finished job: the
// hold and its words survive, a job without a deadline says so with an empty
// deadline, and the finished job keeps estimated against actual.
func TestCapacityQueue_HeldAndFinishedJobs(t *testing.T) {
	due := time.Date(2026, 12, 10, 22, 0, 0, 0, time.FixedZone("local", -5*3600))
	finishedAt := time.Date(2026, 12, 9, 3, 12, 0, 0, time.UTC)
	fake := &fakeCapacityProvider{queue: capacityapp.QueueOutput{
		At: time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC),
		Waiting: []capacityapp.QueueJob{{
			ID: "deferred-abc", Owner: "model-forge", Series: "lora-nightly", Kind: "command", Tier: "batch", State: "deferred",
			Hold: "busyAhead", Reason: "the next 2h are forecast busy", Due: due,
			Attempts: 1, MaxAttempts: 3, Demand: sharedcapacity.Demand{VRAMBytes: 9 * gib, RAMBytes: 16 * gib, CPUMilli: 2000},
			RunSeconds: 5400, Measured: true, Command: []string{"model-forge", "jobs", "run"},
		}},
		Finished: []capacityapp.FinishedJob{{
			ID: "deferred-old", Owner: "model-forge", State: "completed", FinishedAt: &finishedAt,
			Attempts: 1, Ran: true, EstimatedSeconds: 3600, ActualSeconds: 4980.5,
		}},
	}}

	resp, err := NewCapacityHandler(fake, slog.Default()).GetCapacityQueue(context.Background(), connect.NewRequest(&capacitypb.GetCapacityQueueRequest{}))
	if err != nil {
		t.Fatalf("GetCapacityQueue: %v", err)
	}
	msg := resp.Msg
	if msg.GetObservedAt() != "2026-12-10T15:00:00Z" {
		t.Fatalf("observed_at = %q", msg.GetObservedAt())
	}
	if len(msg.GetWaiting()) != 1 || len(msg.GetRunning()) != 0 || len(msg.GetFinished()) != 1 {
		t.Fatalf("queue shape = %d waiting, %d running, %d finished", len(msg.GetWaiting()), len(msg.GetRunning()), len(msg.GetFinished()))
	}
	job := msg.GetWaiting()[0]
	if job.GetHold() != "busyAhead" || job.GetReason() != "the next 2h are forecast busy" {
		t.Fatalf("hold lost: %q %q", job.GetHold(), job.GetReason())
	}
	if job.GetDue() != "2026-12-11T03:00:00Z" {
		t.Fatalf("due = %q, want the instant in RFC3339 UTC", job.GetDue())
	}
	if job.GetDeadline() != "" || job.GetStartedAt() != "" {
		t.Fatalf("absent deadline/start must be empty, got %q / %q", job.GetDeadline(), job.GetStartedAt())
	}
	if d := job.GetDemand(); d.GetVramBytes() != 9*gib || d.GetRamBytes() != 16*gib || d.GetCpuMilli() != 2000 {
		t.Fatalf("demand = %+v", d)
	}
	if !job.GetMeasured() || job.GetRunSeconds() != 5400 || job.GetSeries() != "lora-nightly" {
		t.Fatalf("run estimate lost: %+v", job)
	}
	done := msg.GetFinished()[0]
	if !done.GetRan() || done.GetEstimatedSeconds() != 3600 || done.GetActualSeconds() != 4980.5 {
		t.Fatalf("estimated vs actual lost: %+v", done)
	}
	if done.GetCompletedAt() != "2026-12-09T03:12:00Z" {
		t.Fatalf("completed_at = %q", done.GetCompletedAt())
	}
}

func TestCapacityQueue_EmptyQueueIsEmptyNotMissing(t *testing.T) {
	fake := &fakeCapacityProvider{queue: capacityapp.QueueOutput{Waiting: []capacityapp.QueueJob{}, Running: []capacityapp.QueueJob{}, Finished: []capacityapp.FinishedJob{}}}
	resp, err := NewCapacityHandler(fake, slog.Default()).GetCapacityQueue(context.Background(), connect.NewRequest(&capacitypb.GetCapacityQueueRequest{}))
	if err != nil {
		t.Fatalf("GetCapacityQueue: %v", err)
	}
	if !resp.Msg.GetSuccess() || resp.Msg.GetObservedAt() != "" {
		t.Fatalf("empty queue: success=%v observed_at=%q", resp.Msg.GetSuccess(), resp.Msg.GetObservedAt())
	}
}

// A claim whose amount a settled measurement set, above what its owner
// declared, reaches the claims payload with its basis and both amounts, so an
// under-declared model is visible. A claim the broker does not size carries
// no sizing fields at all.
func TestCapacityClaims_CarrySizingBasis(t *testing.T) {
	declared, sized := 6*gib, 9*gib
	fake := &fakeCapacityProvider{claims: []capacityapp.ClaimView{
		{ClaimID: "a", OwnerKind: "resource", OwnerID: "ollama", ResourceKind: "vram", AmountBytes: sized,
			Rung: "full", Basis: "measured", DeclaredBytes: &declared, SizedBytes: &sized,
			ObservedBytes: 8 * gib, ObservedPeakBytes: 8*gib + gib/2, YieldWhenIdle: true, IdleReclaimState: "warm_idle"},
		{ClaimID: "b", OwnerKind: "scenario", OwnerID: "image-tools", ResourceKind: "vram", AmountBytes: 2 * gib},
		{ClaimID: "c", OwnerKind: "op", OwnerID: "model-forge:job-1", ResourceKind: "ram", AmountBytes: 12 * gib,
			Rung: "operation", Basis: "measured", BasisPartial: true, DeclaredBytes: &declared, SizedBytes: &sized},
	}}
	resp, err := NewCapacityHandler(fake, slog.Default()).ListCapacityClaims(context.Background(), connect.NewRequest(&capacitypb.ListCapacityClaimsRequest{ActiveOnly: true}))
	if err != nil {
		t.Fatalf("ListCapacityClaims: %v", err)
	}
	measured := resp.Msg.GetClaims()[0]
	if measured.GetBasis() != "measured" || measured.GetRung() != "full" {
		t.Fatalf("basis/rung = %q/%q", measured.GetBasis(), measured.GetRung())
	}
	if measured.DeclaredBytes == nil || measured.GetDeclaredBytes() != declared || measured.GetSizedBytes() != sized {
		t.Fatalf("declared/sized = %v/%v, want %d/%d", measured.DeclaredBytes, measured.SizedBytes, declared, sized)
	}
	if measured.GetObservedPeakBytes() != 8*gib+gib/2 || !measured.GetYieldWhenIdle() || measured.GetIdleReclaimState() != "warm_idle" {
		t.Fatalf("observation/idle fields lost: %+v", measured)
	}
	if resp.Msg.GetClaims()[0].GetBasisPartial() {
		t.Fatalf("a whole-lease measurement must not read as partial")
	}
	if partial := resp.Msg.GetClaims()[2]; !partial.GetBasisPartial() || partial.GetBasis() != "measured" || partial.GetRung() != "operation" {
		t.Fatalf("partial measurement lost: %+v", partial)
	}
	unsized := resp.Msg.GetClaims()[1]
	if unsized.DeclaredBytes != nil || unsized.SizedBytes != nil || unsized.GetBasis() != "" {
		t.Fatalf("an unsized claim must carry no sizing: %+v", unsized)
	}
}

func TestCapacityUsage_RejectsDaysOutsideAYear(t *testing.T) {
	for _, days := range []int32{-1, 367} {
		fake := &fakeCapacityProvider{}
		_, err := NewCapacityHandler(fake, slog.Default()).GetCapacityUsage(context.Background(), connect.NewRequest(&capacitypb.GetCapacityUsageRequest{Days: days}))
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("days=%d: code %v, want invalid argument", days, connect.CodeOf(err))
		}
	}
}

// Sizing evidence keeps the engine's markers: a seed is not a measurement and
// an operation's process-tree measurement is partial.
func TestCapacityFootprints_KeepTheEnginesMarkers(t *testing.T) {
	seen := time.Date(2026, 12, 9, 22, 0, 0, 0, time.UTC)
	fake := &fakeCapacityProvider{footprints: []capacityapp.FootprintView{
		{Footprint: engine.Footprint{Resource: "ollama", Rung: "preferred", GPUIndex: 0, PeakBytes: 7 * gib, Samples: 500, FirstSeenAt: seen.Add(-48 * time.Hour), LastSeenAt: seen, Source: "gpu-attribution"}},
		{Footprint: engine.Footprint{Resource: "whisper", Rung: "preferred", PeakBytes: 4 * gib, Samples: 1, Source: "seed"}, SeedEqual: true},
		{Footprint: engine.Footprint{Resource: "model-forge", Rung: engine.FootprintRungOperation, PeakBytes: 12 * gib, Samples: 30, LastSeenAt: seen}, Partial: true},
	}}
	resp, err := NewCapacityHandler(fake, slog.Default()).GetCapacityFootprints(context.Background(), connect.NewRequest(&capacitypb.GetCapacityFootprintsRequest{Resource: "ollama"}))
	if err != nil {
		t.Fatalf("GetCapacityFootprints: %v", err)
	}
	if fake.gotResource != "ollama" {
		t.Fatalf("resource forwarded as %q", fake.gotResource)
	}
	rows := resp.Msg.GetFootprints()
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	measured, seed, partial := rows[0], rows[1], rows[2]
	if measured.GetSeedEqual() || measured.GetPartial() || measured.GetPeakBytes() != 7*gib || measured.GetSamples() != 500 || measured.GetLastSeenAt() != "2026-12-09T22:00:00Z" {
		t.Fatalf("measured row altered: %+v", measured)
	}
	if !seed.GetSeedEqual() || seed.GetFirstSeenAt() != "" {
		t.Fatalf("seed row: %+v (zero times must stay empty)", seed)
	}
	if !partial.GetPartial() || partial.GetRung() != "operation" {
		t.Fatalf("partial row: %+v", partial)
	}
}

func TestCapacityFootprints_StoreFailureIsInternal(t *testing.T) {
	fake := &fakeCapacityProvider{footprintErr: errors.New("store locked")}
	_, err := NewCapacityHandler(fake, slog.Default()).GetCapacityFootprints(context.Background(), connect.NewRequest(&capacitypb.GetCapacityFootprintsRequest{}))
	if connect.CodeOf(err) != connect.CodeInternal {
		t.Fatalf("code %v, want internal", connect.CodeOf(err))
	}
}

func TestCapacityConsumers_ForwardsOrderAndLimitAndProjectsTheView(t *testing.T) {
	top := engine.Consumer{Scope: "/s/a", Kind: "scenario", Name: "service-a", Tasks: 30, MemoryBytes: 2 * gib, CPUMillis: 2500, SwapBytes: engine.Unread}
	fake := &fakeCapacityProvider{consumers: capacityapp.ConsumersOutput{
		Rankings: []capacityapp.ConsumerRanking{{Sort: "memory", Consumers: []engine.Consumer{top}}}, Units: 12, Claiming: 1, Sort: "cpu", MostCPU: &top, MostTasks: &top,
		TotalMemory: 2 * gib, TotalCPU: 2500, TotalTasks: 30, Consumers: []engine.Consumer{top},
	}}
	resp, err := NewCapacityHandler(fake, slog.Default()).GetCapacityConsumers(context.Background(), connect.NewRequest(&capacitypb.GetCapacityConsumersRequest{Sort: "cpu", Limit: 8, IncludeRankings: true}))
	if err != nil {
		t.Fatalf("GetCapacityConsumers: %v", err)
	}
	if fake.gotOrder != "cpu" || fake.gotLimit != 8 {
		t.Fatalf("forwarded %q/%d, want cpu/8", fake.gotOrder, fake.gotLimit)
	}
	msg := resp.Msg
	if !msg.GetSuccess() || msg.GetUnits() != 12 || msg.GetClaiming() != 1 || msg.GetTotalMemoryBytes() != 2*gib || msg.GetMostCpu().GetName() != "service-a" {
		t.Fatalf("view altered: %v", msg)
	}
	if len(msg.Rankings) != 1 || msg.Rankings[0].Sort != "memory" || msg.Rankings[0].Consumers[0].Name != "service-a" {
		t.Fatal("missing alternate ranking")
	}
	if rows := msg.GetConsumers(); len(rows) != 1 || rows[0].GetSwapBytes() != -1 || rows[0].GetCpuMillis() != 2500 {
		t.Fatalf("rows altered: %v", rows)
	}
}

func TestCapacityConsumers_RejectsUnknownOrderAndBadLimit(t *testing.T) {
	for _, req := range []*capacitypb.GetCapacityConsumersRequest{
		{Sort: "name"},
		{IncludeRankings: true},
		{Limit: -1},
		{Limit: 1001},
	} {
		_, err := NewCapacityHandler(&fakeCapacityProvider{}, slog.Default()).GetCapacityConsumers(context.Background(), connect.NewRequest(req))
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("%v: code %v, want invalid argument", req, connect.CodeOf(err))
		}
	}
}

func TestCapacityConsumers_ReadFailureIsInternal(t *testing.T) {
	fake := &fakeCapacityProvider{consumersErr: errors.New("cannot read the host's units")}
	_, err := NewCapacityHandler(fake, slog.Default()).GetCapacityConsumers(context.Background(), connect.NewRequest(&capacitypb.GetCapacityConsumersRequest{}))
	if connect.CodeOf(err) != connect.CodeInternal {
		t.Fatalf("code %v, want internal", connect.CodeOf(err))
	}
}
