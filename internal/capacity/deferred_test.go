package capacity

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/hostpressure"
	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

// trainingJob is a two-hour GPU job that fits an idle 16 GiB device.
func trainingJob() DeferredWork {
	return DeferredWork{
		Work: Work{OwnerID: "forge:job", Priority: PriorityBatch, Parts: []Part{
			{ResourceKind: ResourceKindVRAM, GPUIndex: gpu(0), Amount: 9 * gib},
			{ResourceKind: ResourceKindRAM, Amount: 16 * gib},
		}},
		Run: 2 * time.Hour,
	}
}

type startFixture struct {
	store AdmitStore
	now   time.Time
	opts  StartOptions
}

// newStartFixture opens a ledger at noon local time, outside the default quiet
// hours, on a host with room for the training job and no planned downtime.
func newStartFixture(t *testing.T) *startFixture {
	t.Helper()
	ctx := context.Background()
	noon := time.Date(2026, 12, 10, 12, 0, 0, 0, time.Local)
	store, err := NewSQLiteStore(ctx, Config{DBPath: t.TempDir() + "/capacity.db", Clock: clockAdapter(func() time.Time { return noon })})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	clk := func() time.Time { return noon }
	return &startFixture{store: store, now: noon, opts: StartOptions{
		Admission: admitWorkOptions(workHost(2), clk, EnforceOn), Admit: true,
		Downtime: func(time.Time) string { return "" },
	}}
}

// history records a firm VRAM and RAM peak for every hour the run touches.
func (f *startFixture) history(t *testing.T, run time.Duration, vramGiB, ramGiB int64) {
	t.Helper()
	usage := f.store.(UsageRepository)
	lastWeek := f.now.Add(-7 * 24 * time.Hour)
	for at := lastWeek; at.Before(lastWeek.Add(run + time.Hour)); at = at.Add(time.Hour) {
		if err := usage.RecordUsage(context.Background(), []UsageSample{
			{Pool: poolOf(ResourceKindVRAM, gpu(0)), At: at, Total: 16 * gib, Used: vramGiB * gib, Firm: vramGiB * gib},
			{Pool: kernel.RAM, At: at, Total: 64 * gib, Used: ramGiB * gib, Firm: ramGiB * gib},
		}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDeferredWorkWaitsForQuietHoursUntilThereIsHistory(t *testing.T) {
	f := newStartFixture(t)
	got, err := StartDeferred(context.Background(), f.store, trainingJob(), f.opts)
	if err != nil || got.Run || got.Hold != kernel.BusyAhead || !strings.Contains(got.Reason, "no usage history") {
		t.Fatalf("at noon with no history = %+v, %v; want a hold for quiet hours", got, err)
	}
	if left := activeClaims(t, f.store, "forge:job"); len(left) != 0 {
		t.Fatalf("a held job recorded claims: %+v", left)
	}
}

func TestDeferredWorkStartsWhenTheForecastLeavesRoom(t *testing.T) {
	f := newStartFixture(t)
	f.history(t, 2*time.Hour, 4, 20)
	got, err := StartDeferred(context.Background(), f.store, trainingJob(), f.opts)
	if err != nil || !got.Run || len(got.Claims) != 2 {
		t.Fatalf("quiet forecast at noon = %+v, %v; want a start with two claims", got, err)
	}
	for _, claim := range got.Claims {
		if !claim.Deferred || claim.Priority != PriorityBatch {
			t.Fatalf("claim of deferred work is not marked deferred batch work: %+v", claim)
		}
	}
}

func TestDeferredWorkHoldsWhenOtherWorkIsExpected(t *testing.T) {
	f := newStartFixture(t)
	f.history(t, 2*time.Hour, 10, 20)
	job := trainingJob()
	got, err := StartDeferred(context.Background(), f.store, job, f.opts)
	if err != nil || got.Run || got.Hold != kernel.BusyAhead || !strings.Contains(got.Reason, "expected to need vram") {
		t.Fatalf("busy forecast = %+v, %v; want a busy-ahead hold naming vram", got, err)
	}
	// Near its deadline the forecast no longer holds it back.
	job.Deadline = f.now.Add(job.Run)
	got, err = StartDeferred(context.Background(), f.store, job, f.opts)
	if err != nil || !got.Run || !got.Urgent {
		t.Fatalf("urgent job against a busy forecast = %+v, %v; want a start", got, err)
	}
}

func TestDeferredWorkNeverStartsEarlyOrInDowntime(t *testing.T) {
	f := newStartFixture(t)
	f.history(t, 2*time.Hour, 4, 20)
	early := trainingJob()
	early.NotBefore = f.now.Add(time.Minute)
	if got, err := StartDeferred(context.Background(), f.store, early, f.opts); err != nil || got.Run || got.Hold != kernel.NotDue {
		t.Fatalf("job not yet due = %+v, %v", got, err)
	}
	urgent := trainingJob()
	urgent.Deadline = f.now.Add(time.Minute)
	f.opts.Downtime = func(time.Time) string { return "planned downtime until 05:00" }
	if got, err := StartDeferred(context.Background(), f.store, urgent, f.opts); err != nil || got.Run || got.Hold != kernel.Downtime || got.Reason != "planned downtime until 05:00" {
		t.Fatalf("urgent job in downtime = %+v, %v; want a downtime hold", got, err)
	}
}

func TestDeferredWorkHoldsWhenTheHostHasNoRoomNow(t *testing.T) {
	f := newStartFixture(t)
	f.history(t, 2*time.Hour, 4, 20)
	f.opts.Admission = admitWorkOptions(workHost(12), func() time.Time { return f.now }, EnforceOn)
	got, err := StartDeferred(context.Background(), f.store, trainingJob(), f.opts)
	if err != nil || got.Run || got.Hold != kernel.NoRoom || !strings.Contains(got.Reason, "insufficient vram") {
		t.Fatalf("job on a full GPU = %+v, %v; want a no-room hold worded like any refusal", got, err)
	}
}

// Work that admits itself asks only whether it may start.
func TestDeferredDecisionWithoutAdmissionRecordsNothing(t *testing.T) {
	f := newStartFixture(t)
	f.history(t, 2*time.Hour, 4, 20)
	f.opts.Admit = false
	got, err := StartDeferred(context.Background(), f.store, trainingJob(), f.opts)
	if err != nil || !got.Run || len(got.Claims) != 0 {
		t.Fatalf("decision only = %+v, %v", got, err)
	}
	if left := activeClaims(t, f.store, "forge:job"); len(left) != 0 {
		t.Fatalf("a decision without admission recorded claims: %+v", left)
	}
}

// Deferred work is forecast and admitted at the sized demand admission asks
// for: a family whose partial evidence is above its literal is held by a
// forecast that leaves room only for the literal, and starts at the raised
// amount.
func TestDeferredWorkIsForecastAndAdmittedAtItsSizedAmount(t *testing.T) {
	f := newStartFixture(t)
	samples := int(sizingSettleSamples(DefaultPolicy())) + 40
	recordOperationFootprint(t, f.store.(*SQLiteStore), "lama-build", 24*gib, samples)
	literal, raised := 16*gib, kernel.WithHeadroom(DefaultSizingHeadroomPct, 24*gib)
	_, ram, _, problem := sensePool(ResourceKindRAM, nil, workHost(2))
	if problem != "" {
		t.Fatal(problem)
	}
	usable := ram.Total - ram.Reserve
	firmGiB := (usable - literal) / gib // the literal fits beside it; the raised amount does not
	if firmGiB*gib+raised <= usable {
		t.Fatalf("fixture: forecast %d GiB leaves room for the raised %d of %d usable", firmGiB, raised, usable)
	}
	f.history(t, 2*time.Hour, 0, firmGiB)
	job := DeferredWork{Work: Work{OwnerID: "lama-build:job", Priority: PriorityBatch, Parts: []Part{{ResourceKind: ResourceKindRAM, Amount: literal}}}, Run: 2 * time.Hour}

	got, err := StartDeferred(context.Background(), f.store, job, f.opts)
	if err != nil || got.Run || got.Hold != kernel.BusyAhead || !strings.Contains(got.Reason, "this job "+amountText(ResourceKindRAM, raised)) {
		t.Fatalf("forecast of the sized job = %+v, %v; want a busy-ahead hold naming the raised %s", got, err, amountText(ResourceKindRAM, raised))
	}
	job.Deadline = f.now.Add(job.Run)
	got, err = StartDeferred(context.Background(), f.store, job, f.opts)
	if err != nil || !got.Run || len(got.Claims) != 1 || got.Claims[0].AmountBytes != raised || got.Claims[0].PreferredBytes != literal {
		t.Fatalf("urgent sized job = %+v, %v; want one claim at the raised %d declaring %d", got, err, raised, literal)
	}
}

func TestDeferredCompetingPreviewsRecheckLastSlot(t *testing.T) {
	f := newStartFixture(t)
	ctx := context.Background()
	f.history(t, 2*time.Hour, 1, 2)
	preview := f.opts
	preview.Admit = false
	jobs := [2]DeferredWork{trainingJob(), trainingJob()}
	jobs[1].OwnerID = "forge:other"
	for _, job := range jobs {
		if got, err := StartDeferred(ctx, f.store, job, preview); err != nil || !got.Run || len(got.Claims) > 0 {
			t.Fatalf("preview %+v %v", got, err)
		}
	}
	changed := trainingJob()
	changed.Parts[0].Amount = 20 * gib
	if got, err := StartDeferred(ctx, f.store, changed, f.opts); err != nil || got.Run || got.Reason == "" || len(activeClaims(t, f.store, changed.OwnerID)) != 0 {
		t.Fatalf("changed demand %+v %v", got, err)
	}
	type answer struct {
		job    DeferredWork
		result StartResult
		err    error
	}
	results := make(chan answer, 2)
	start := make(chan struct{})
	for _, job := range jobs {
		go func() {
			<-start
			got, err := StartDeferred(ctx, f.store, job, f.opts)
			results <- answer{job, got, err}
		}()
	}
	close(start)
	winner, waiting := <-results, <-results
	if !winner.result.Run {
		winner, waiting = waiting, winner
	}
	if winner.err != nil || waiting.err != nil || !winner.result.Run || waiting.result.Run || waiting.result.Hold != kernel.NoRoom || waiting.result.Reason == "" {
		t.Fatalf("winner %+v %v waiting %+v %v", winner.result, winner.err, waiting.result, waiting.err)
	}
	if len(activeClaims(t, f.store, winner.job.OwnerID)) != 2 || len(activeClaims(t, f.store, waiting.job.OwnerID)) != 0 {
		t.Fatal("partial or duplicate admission")
	}
	t.Logf("waiting for local room: %s", waiting.result.Reason)
	for _, claim := range winner.result.Claims {
		if _, err := f.store.ReleaseClaim(ctx, claim.ClaimID); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := StartDeferred(ctx, f.store, waiting.job, f.opts); err != nil || !got.Run || len(got.Claims) != 2 {
		t.Fatalf("retry %+v %v", got, err)
	}
}

func TestDeferredProbeMatchesAdmissionUnderMemoryPressure(t *testing.T) {
	for _, tc := range []struct {
		name string
		psi  float64
		swap bool
		want bool
	}{
		{"current PSI over policy", 100, false, false},
		{"cold swap with current PSI clear", 0, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newStartFixture(t)
			job := trainingJob()
			job.Prompt = true
			snap := workHost(2)
			if tc.swap {
				snap.Swap.TotalBytes = uint64(gib)
			}
			f.opts.Admission.Source = StaticSource{Inventory: snap}
			f.opts.Admission.MemoryPressure = func() hostpressure.Reading { return hostpressure.NewRead(tc.psi, "test") }
			f.opts.Admit = false
			probe, err := StartDeferred(context.Background(), f.store, job, f.opts)
			if err != nil || probe.Run != tc.want {
				t.Fatalf("probe: %+v %v", probe, err)
			}
			f.opts.Admit = true
			actual, err := StartDeferred(context.Background(), f.store, job, f.opts)
			if err != nil || actual.Run != probe.Run || actual.Reason != probe.Reason {
				t.Fatalf("actual: %+v %v", actual, err)
			}
		})
	}
}

func TestDeferredHonorsDriverReserveEvenForPrompt(t *testing.T) {
	f := newStartFixture(t)
	job := trainingJob()
	job.Prompt = true
	snap := workHost(7)
	snap.GPUs[0].VRAMReservedBytes = 1
	f.opts.Admission.Source = StaticSource{Inventory: snap}
	f.opts.Admit = false
	v, err := StartDeferred(context.Background(), f.store, job, f.opts)
	if err != nil || v.Run || v.Hold != kernel.NoRoom || !strings.Contains(v.Reason, "driver") {
		t.Fatalf("probe: %+v %v", v, err)
	}
}
