package services

import (
	"context"
	"errors"
	"strings"
	"testing"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	engine "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/hostinventory"
)

// fakeCapacityApp is an injectable stand-in for the platform capacity service.
type fakeCapacityApp struct {
	listOut      capacityapp.ListOutput
	listErr      error
	reconcileOut capacityapp.ReconcileOutput
	reconcileErr error
	policyOut    capacityapp.PolicyOutput
	setKey       string
	setValue     string
	setErr       error
	usageOut     capacityapp.UsageOutput
	usageErr     error
	gotUsage     capacityapp.UsageRequest
	queueOut     capacityapp.QueueOutput
	gotQueueHome *string
	footprintOut capacityapp.FootprintOutput
	gotFootprint capacityapp.FootprintRequest
	consumersOut capacityapp.ConsumersOutput
	consumersErr error
	gotConsumers capacityapp.ConsumersRequest
}

func (f *fakeCapacityApp) List(context.Context, capacityapp.ListRequest) (capacityapp.ListOutput, error) {
	return f.listOut, f.listErr
}

func (f *fakeCapacityApp) Reconcile(context.Context) (capacityapp.ReconcileOutput, error) {
	return f.reconcileOut, f.reconcileErr
}

func (f *fakeCapacityApp) PolicyGet(context.Context, string) (capacityapp.PolicyOutput, error) {
	return f.policyOut, nil
}

func (f *fakeCapacityApp) PolicySet(_ context.Context, key, value string) (capacityapp.PolicyOutput, error) {
	f.setKey, f.setValue = key, value
	if f.setErr != nil {
		return capacityapp.PolicyOutput{}, f.setErr
	}
	return f.policyOut, nil
}

func intPtr(v int) *int { return &v }

func gb(n int64) int64 { return n * 1024 * 1024 * 1024 }

func (f *fakeCapacityApp) Usage(_ context.Context, req capacityapp.UsageRequest) (capacityapp.UsageOutput, error) {
	f.gotUsage = req
	return f.usageOut, f.usageErr
}

func (f *fakeCapacityApp) Queue(_ context.Context, home string) (capacityapp.QueueOutput, error) {
	f.gotQueueHome = &home
	return f.queueOut, nil
}

func (f *fakeCapacityApp) Footprint(_ context.Context, req capacityapp.FootprintRequest) (capacityapp.FootprintOutput, error) {
	f.gotFootprint = req
	return f.footprintOut, nil
}

func (f *fakeCapacityApp) Consumers(_ context.Context, req capacityapp.ConsumersRequest) (capacityapp.ConsumersOutput, error) {
	f.gotConsumers = req
	return f.consumersOut, f.consumersErr
}

// The card shows the device's own total and used, and the broker's free and
// claimed. It never derives free or claimed itself.
func TestOverview_ProjectsTheBrokersOccupancy(t *testing.T) {
	app := &fakeCapacityApp{
		listOut: capacityapp.ListOutput{Claims: []capacityapp.ClaimView{
			{ClaimID: "a", OwnerID: "whisper", ResourceKind: engine.ResourceKindVRAM, GPUIndex: intPtr(0), AmountBytes: gb(7)},
			{ClaimID: "c", OwnerID: "ram-user", ResourceKind: engine.ResourceKindRAM, AmountBytes: gb(4)},
		}},
		usageOut: capacityapp.UsageOutput{Pools: []capacityapp.PoolUsage{
			// 13 GiB shows on the device and a 1 GiB grant has not loaded yet:
			// the broker counts 14 occupied, so 2 free, with 8 held by claims.
			{Pool: "vram:index-0", ResourceKind: engine.ResourceKindVRAM, GPUIndex: intPtr(0), Total: gb(16),
				Now: &capacityapp.PoolNow{Measured: new(gb(13)), Used: gb(14), Firm: gb(14), Held: gb(8), Free: gb(2)}},
		}},
	}
	collect := func(context.Context) (hostinventory.Snapshot, error) {
		return hostinventory.Snapshot{
			GPUs: []hostinventory.GPU{
				{Index: 0, Name: "NVIDIA RTX", VRAMTotalStatus: "measured", VRAMUsedStatus: "measured", MemoryUtilizationStatus: "measured", VRAMBytes: uint64(gb(16)), VRAMUsedBytes: uint64(gb(5)), MemoryUtilizationPercent: 81.0},
				{Index: 1, Name: "second", VRAMTotalStatus: "measured", VRAMUsedStatus: "unsupported", VRAMBytes: uint64(gb(8)), VRAMUsedBytes: uint64(gb(1))},
			},
			RuntimeTools: map[string]hostinventory.Tool{"nvidia-smi": {Present: true}},
		}, nil
	}

	out, err := NewCapacityServiceWith(app, collect).Overview(context.Background())
	if err != nil {
		t.Fatalf("Overview: %v", err)
	}
	if !out.SensingAvailable || len(out.GPUs) != 2 || len(out.Claims) != 2 {
		t.Fatalf("overview = %+v", out)
	}
	g := out.GPUs[0]
	if g.TotalBytes == nil || *g.TotalBytes != gb(16) || g.UsedBytes == nil || *g.UsedBytes != gb(13) || g.FreeBytes == nil || *g.FreeBytes != gb(2) || g.ClaimedBytes == nil || *g.ClaimedBytes != gb(8) {
		t.Errorf("gpu 0 = %+v, want broker sample total 16 and measured 13, broker free 2 and claimed 8", g)
	}
	// A device the broker has no reading for shows no invented free or claimed.
	if other := out.GPUs[1]; other.TotalBytes == nil || other.UsedBytes != nil || other.MemoryUtilizationPercent != nil || other.FreeBytes != nil || other.ClaimedBytes != nil {
		t.Errorf("gpu 1 = %+v, want no free or claimed without a broker reading", other)
	}
	warned := false
	for _, warning := range out.Warnings {
		if strings.Contains(warning, "gpu 1") {
			warned = true
		}
	}
	if !warned {
		t.Errorf("warnings = %v, want one naming gpu 1", out.Warnings)
	}
}

func TestOverview_SensingFailureIsWarnedNotFatal(t *testing.T) {
	app := &fakeCapacityApp{listOut: capacityapp.ListOutput{Claims: []capacityapp.ClaimView{{ClaimID: "a"}}}}
	collect := func(context.Context) (hostinventory.Snapshot, error) {
		return hostinventory.Snapshot{}, errors.New("nvidia-smi not found")
	}
	svc := NewCapacityServiceWith(app, collect)
	out, err := svc.Overview(context.Background())
	if err != nil {
		t.Fatalf("Overview should not fail on sensing error: %v", err)
	}
	if out.SensingAvailable {
		t.Errorf("expected sensing unavailable")
	}
	if len(out.Warnings) == 0 {
		t.Errorf("expected a sensing warning, got none")
	}
	if len(out.Claims) != 1 {
		t.Errorf("claim table should still render, got %d claims", len(out.Claims))
	}
}

func TestSetPolicy_PassesThroughKeyAndValue(t *testing.T) {
	app := &fakeCapacityApp{policyOut: capacityapp.PolicyOutput{Entries: []capacityapp.PolicyEntry{{Key: "enforce", Value: "advisory"}}}}
	svc := NewCapacityServiceWith(app, nil)
	entries, err := svc.SetPolicy(context.Background(), "enforce", "advisory")
	if err != nil {
		t.Fatalf("SetPolicy: %v", err)
	}
	if app.setKey != "enforce" || app.setValue != "advisory" {
		t.Errorf("key/value not forwarded: got %q=%q", app.setKey, app.setValue)
	}
	if len(entries) != 1 {
		t.Errorf("expected 1 lever, got %d", len(entries))
	}
}

func TestReconcile_PassesThroughFindings(t *testing.T) {
	app := &fakeCapacityApp{reconcileOut: capacityapp.ReconcileOutput{Findings: []engine.Finding{
		{Class: engine.FindingUnclaimed, OwnerID: "whisper", Severity: "warn"},
	}}}
	svc := NewCapacityServiceWith(app, nil)
	findings, err := svc.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if len(findings) != 1 || findings[0].Class != engine.FindingUnclaimed {
		t.Errorf("unexpected findings: %+v", findings)
	}
}

// The usage and queue reads forward the request to the engine unchanged and
// return its view untouched: this adapter recomputes nothing.
func TestUsageAndQueue_ForwardToTheEngine(t *testing.T) {
	week := [7][24]int{}
	week[2][14] = 73
	app := &fakeCapacityApp{
		usageOut: capacityapp.UsageOutput{QuietHours: "01:00-06:00", Pools: []capacityapp.PoolUsage{{Pool: "ram", Week: week, Hours: 12}}},
		queueOut: capacityapp.QueueOutput{Waiting: []capacityapp.QueueJob{{ID: "deferred-1", Hold: "busyAhead"}}},
	}
	svc := NewCapacityServiceWith(app, nil)

	usage, err := svc.Usage(context.Background(), "ram", 7)
	if err != nil {
		t.Fatalf("Usage: %v", err)
	}
	if app.gotUsage.Pool != "ram" || app.gotUsage.Days != 7 {
		t.Fatalf("usage request = %+v, want pool ram over 7 days", app.gotUsage)
	}
	if usage.QuietHours != "01:00-06:00" || usage.Pools[0].Week[2][14] != 73 || usage.Pools[0].Hours != 12 {
		t.Fatalf("usage view altered: %+v", usage)
	}

	queue, err := svc.Queue(context.Background())
	if err != nil {
		t.Fatalf("Queue: %v", err)
	}
	if app.gotQueueHome == nil || *app.gotQueueHome != "" {
		t.Fatalf("queue must read the invoking user's runtime home, got %v", app.gotQueueHome)
	}
	if len(queue.Waiting) != 1 || queue.Waiting[0].Hold != "busyAhead" {
		t.Fatalf("queue view altered: %+v", queue)
	}
}

// The page may only read evidence: whatever it asks, the engine sees a list.
func TestFootprints_OnlyEverListsEvidence(t *testing.T) {
	app := &fakeCapacityApp{footprintOut: capacityapp.FootprintOutput{Action: "list", Footprints: []capacityapp.FootprintView{
		{Footprint: engine.Footprint{Resource: "model-forge", Rung: engine.FootprintRungOperation, PeakBytes: gb(9), Samples: 40}, Partial: true},
	}}}
	svc := NewCapacityServiceWith(app, nil)

	views, err := svc.Footprints(context.Background(), "model-forge")
	if err != nil {
		t.Fatalf("Footprints: %v", err)
	}
	if app.gotFootprint.Action != "list" || app.gotFootprint.Resource != "model-forge" {
		t.Fatalf("footprint request = %+v, want a list of model-forge", app.gotFootprint)
	}
	if len(views) != 1 || !views[0].Partial || views[0].PeakBytes != gb(9) {
		t.Fatalf("footprint view altered: %+v", views)
	}
}

// The page picks the ordering and how many units it shows; the window and every
// figure are the engine's.
func TestConsumers_ForwardToTheEngine(t *testing.T) {
	busy := engine.Consumer{Name: "service-a", Tasks: 12, MemoryBytes: gb(2), SwapBytes: engine.Unread}
	app := &fakeCapacityApp{consumersOut: capacityapp.ConsumersOutput{Units: 5, Sort: "cpu", MostCPU: &busy, Consumers: []engine.Consumer{busy}}}

	out, err := NewCapacityServiceWith(app, nil).Consumers(context.Background(), capacityapp.ConsumersRequest{Sort: "cpu", Limit: 8})
	if err != nil {
		t.Fatalf("Consumers: %v", err)
	}
	if app.gotConsumers.Sort != "cpu" || app.gotConsumers.Limit != 8 || app.gotConsumers.Window != 0 {
		t.Fatalf("consumers request = %+v, want cpu order, 8 units and the engine's own window", app.gotConsumers)
	}
	if out.Units != 5 || out.MostCPU == nil || out.MostCPU.Name != "service-a" || out.Consumers[0].SwapBytes != engine.Unread {
		t.Fatalf("consumers view altered: %+v", out)
	}
}

func TestConsumers_ReadFailureIsReturned(t *testing.T) {
	app := &fakeCapacityApp{consumersErr: errors.New("cannot read the host's units")}
	if _, err := NewCapacityServiceWith(app, nil).Consumers(context.Background(), capacityapp.ConsumersRequest{}); err == nil {
		t.Fatal("want the engine's failure returned, not an empty view")
	}
}

func (f *fakeCapacityApp) CheckJobFit(_ context.Context, demand capacityapp.JobDemand) (capacityapp.JobFit, error) {
	return capacityapp.JobFit{Fits: demand.CPUMillis == 1500 && demand.MemoryMiB == 8192}, nil
}
