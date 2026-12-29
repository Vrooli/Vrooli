package capacity

import (
	"context"
	"errors"
	"strings"
	"testing"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"

	"image-tools/internal/backends"
	"image-tools/internal/capabilities"
	"image-tools/internal/jobs"
)

type fakeProvider struct {
	name    string
	uuidCap bool
}

func (p *fakeProvider) Name() string                   { return p.name }
func (p *fakeProvider) Operations() []string           { return []string{"text_to_image"} }
func (p *fakeProvider) Standalone() bool               { return true }
func (p *fakeProvider) IsCloud() bool                  { return false }
func (p *fakeProvider) Available(context.Context) bool { return true }
func (p *fakeProvider) Execute(context.Context, backends.Request) (backends.Result, error) {
	return backends.Result{}, nil
}
func (p *fakeProvider) SupportsGPUUUID() bool { return p.uuidCap }

func TestGPUForPrefersMostFreeCompatibleDevice(t *testing.T) {
	host := capabilities.Host{GPUs: []capabilities.GPU{
		{Index: 0, UUID: "gpu-0", VRAMBytes: 16 << 30, VRAMUsedBytes: 12 << 30},
		{Index: 1, UUID: "gpu-1", VRAMBytes: 16 << 30, VRAMUsedBytes: 4 << 30},
	}}
	got, err := GPUFor(host, 6<<30, &fakeProvider{name: "diffusers", uuidCap: true})
	if err != nil {
		t.Fatalf("GPUFor: %v", err)
	}
	if got.UUID != "gpu-1" {
		t.Fatalf("selected %q, want the device with the most free VRAM", got.UUID)
	}
}

func TestGPUForRequiresKnownCapacity(t *testing.T) {
	// VRAMBytes == 0 means the probe could not measure the device. Admitting a
	// claim against an unknown device is how two owners end up on one GPU.
	host := capabilities.Host{GPUs: []capabilities.GPU{{Index: 0, UUID: "gpu-0"}}}
	if _, err := GPUFor(host, 1<<30, &fakeProvider{name: "diffusers", uuidCap: true}); err == nil {
		t.Fatal("unmeasured GPU admitted")
	}
}

func TestGPUForWithoutUUIDBindingRequiresSingleDevice(t *testing.T) {
	two := capabilities.Host{GPUs: []capabilities.GPU{
		{Index: 0, UUID: "gpu-0", VRAMBytes: 16 << 30},
		{Index: 1, UUID: "gpu-1", VRAMBytes: 16 << 30},
	}}
	if _, err := GPUFor(two, 6<<30, &fakeProvider{name: "stable-diffusion.cpp"}); err == nil {
		t.Fatal("multi-GPU host admitted a backend that cannot select a device")
	}

	one := capabilities.Host{GPUs: []capabilities.GPU{{Index: 0, UUID: "gpu-0", VRAMBytes: 16 << 30}}}
	got, err := GPUFor(one, 6<<30, &fakeProvider{name: "stable-diffusion.cpp"})
	if err != nil || got.UUID != "gpu-0" {
		t.Fatalf("single-GPU selection = (%q, %v)", got.UUID, err)
	}
}

func TestPriorityContextRoundTrip(t *testing.T) {
	ctx := WithPriority(context.Background(), "interactive")
	if got := capacityPriority(ctx); got != "interactive" {
		t.Fatalf("priority = %q, want interactive", got)
	}
	if got := capacityPriority(context.Background()); got != "service" {
		t.Fatalf("default priority = %q, want service", got)
	}
	for input, want := range map[string]string{"batch": "batch", "": "service", "bogus": "service"} {
		if got := normalizeCapacityPriority(input); got != want {
			t.Errorf("normalize(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestResourceFloorsComposeWithoutLoweringAdmission(t *testing.T) {
	ctx := WithResourceFloor(context.Background(), 3<<30, 6000)
	ctx = WithResourceFloor(ctx, 1<<30, 8000)
	ram, cpu := ApplyResourceFloor(ctx, 4<<30, 1000)
	if ram != 4<<30 || cpu != 8000 {
		t.Fatalf("RAM=%d CPU=%d", ram, cpu)
	}
}

type fakeBroker struct {
	heartbeats int
	releases   int
}

func (b *fakeBroker) Claim(context.Context, string, int64, ClaimOptions) (Lease, error) {
	return Lease{ClaimID: "claim"}, nil
}
func (b *fakeBroker) Heartbeat(_ context.Context, lease Lease) (Lease, error) {
	b.heartbeats++
	return lease, nil
}
func (b *fakeBroker) Release(_ context.Context, _ Lease) error {
	b.releases++
	return nil
}

func TestMemoryLeaseRenewsAndReleasesThroughTheBroker(t *testing.T) {
	broker := &fakeBroker{}
	lease := NewMemoryLease(broker, Lease{ClaimID: "claim"})
	if err := lease.Heartbeat(context.Background()); err != nil {
		t.Fatalf("heartbeat: %v", err)
	}
	if err := lease.Release(context.Background()); err != nil {
		t.Fatalf("release: %v", err)
	}
	if broker.heartbeats != 1 || broker.releases != 1 {
		t.Fatalf("broker calls = heartbeat %d release %d, want 1/1", broker.heartbeats, broker.releases)
	}
}

type activityTestBroker struct {
	fakeBroker
	reported []bool
}

func (b *activityTestBroker) Activity(_ context.Context, _ Lease, active bool) error {
	b.reported = append(b.reported, active)
	return nil
}

func TestAResidentGPUClaimReportsActivityThroughTheBrokerAndPlainBrokersAreSkipped(t *testing.T) {
	broker := &activityTestBroker{}
	lease, ok := NewMemoryLease(broker, Lease{ClaimID: "claim"}).(ActivityLease)
	if !ok {
		t.Fatal("a resident GPU claim cannot report activity")
	}
	for _, active := range []bool{true, false} {
		if err := lease.ReportActivity(context.Background(), active); err != nil {
			t.Fatal(err)
		}
	}
	if len(broker.reported) != 2 || !broker.reported[0] || broker.reported[1] {
		t.Fatalf("broker saw %v", broker.reported)
	}
	if err := ReportActivity(context.Background(), &fakeBroker{}, Lease{ClaimID: "claim"}, true); err != nil {
		t.Fatalf("a broker without activity support is not an error: %v", err)
	}
	if err := ReportActivity(context.Background(), broker, Lease{}, true); err != nil || len(broker.reported) != 2 {
		t.Fatalf("a denied (claimless) lease has nothing to report: %v %v", err, broker.reported)
	}
}

func TestCapacityWaitOnlyDescribesTheMeasuredShortage(t *testing.T) {
	for _, tc := range []struct {
		pool            string
		requested, free int64
		want            string
	}{
		{"cpu", 4000, 3700, "4.00 CPU cores. 3.70 available"},
		{"ram", 11 << 30, 324 << 20, "11.00 GiB of system memory. 324 MiB available"},
	} {
		v := sharedcapacity.Verdict{Kind: "deny", Refusal: "insufficient", Reason: "pressure detail",
			Budgets: []sharedcapacity.PoolBudget{{Pool: tc.pool, Requested: tc.requested, Free: tc.free}}}
		err := localCapacityRefusal(v)
		var measured jobs.CapacityWait
		if !errors.Is(err, jobs.ErrCapacityBusy) || !errors.As(err, &measured) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("wrong wait: %v", err)
		}
		v.Refusal = "pressured"
		if err := localCapacityRefusal(v); errors.As(err, &measured) || !strings.Contains(err.Error(), v.Reason) {
			t.Errorf("masked pressure: %v", err)
		}
	}
}
