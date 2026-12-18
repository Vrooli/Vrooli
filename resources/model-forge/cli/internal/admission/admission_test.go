package admission

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/capacity"
	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/resources/model-forge/cli/internal/admission/admissiontest"
)

const testOwner = "model-forge:job-1"

func TestAcquireHoldsClaimsUntilSettled(t *testing.T) {
	root := t.TempDir()
	artifactDir := filepath.Join(root, "artifacts")
	if err := os.MkdirAll(artifactDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artifactDir, "adapter.safetensors"), []byte("weights"), 0o600); err != nil {
		t.Fatal(err)
	}
	host := admissiontest.NewHost(t, 0)
	lease, err := Acquire(context.Background(), testPlan(artifactDir), Options{Broker: host.Broker})
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}

	held := map[string]int64{}
	for _, claim := range host.Live(testOwner) {
		held[claim.ResourceKind] = claim.AmountBytes
	}
	if want := map[string]int64{"vram": 2 << 30, "ram": 1 << 30, "cpu": 4000}; len(held) != 3 || held["vram"] != want["vram"] || held["ram"] != want["ram"] || held["cpu"] != want["cpu"] {
		t.Fatalf("held claims = %v, want %v", held, want)
	}
	receipt := lease.Receipt()
	if receipt.Schema != "model-forge.admission-receipt/v1" || receipt.Priority != "batch" || len(receipt.Claims) != 3 {
		t.Fatalf("receipt = %+v", receipt)
	}
	for _, pin := range receipt.Claims {
		if amount, ok := held[pin.ResourceKind]; !ok || amount != pin.AmountBytes || pin.ClaimID == "" || pin.Generation <= 0 || pin.OwnerID != testOwner || pin.Status != "granted" {
			t.Fatalf("receipt claim %+v does not match the ledger's %v", pin, held)
		}
	}
	if receipt.Disk == nil || receipt.Disk.ID == "" || receipt.Disk.Status != "active" || receipt.Disk.OwnerID != testOwner {
		t.Fatalf("disk = %+v", receipt.Disk)
	}
	if err := lease.WriteReceipt(filepath.Join(root, "admission.json")); err != nil {
		t.Fatal(err)
	}

	if err := lease.Settle(context.Background()); err != nil {
		t.Fatalf("Settle: %v", err)
	}
	if live := host.Live(testOwner); len(live) != 0 {
		t.Fatalf("claims still held after Settle: %+v", live)
	}
	disk, err := host.Broker.GetDiskJob(context.Background(), testOwner, receipt.Disk.ID)
	if err != nil || disk.Status != "completed" || !disk.CleanupVerified {
		t.Fatalf("disk job after Settle = %+v, %v; want completed with cleanup verified", disk, err)
	}
	if status := lease.Receipt().Disk.Status; status != "completed" {
		t.Fatalf("settled receipt disk status = %q", status)
	}
	if err := lease.Settle(context.Background()); err != nil {
		t.Fatalf("second Settle: %v", err)
	}
}

func TestWorkAsksForReclaimOnlyWhenAllowed(t *testing.T) {
	plan := testPlan(t.TempDir())
	for _, allow := range []bool{false, true} {
		want := capacity.Work{
			OwnerID: testOwner, Tier: "batch", NoReclaim: !allow,
			Demand: capacity.Demand{VRAMBytes: 2 << 30, RAMBytes: 1 << 30, CPUMilli: 4000},
		}
		if got := Work(plan, allow); got != want {
			t.Errorf("allowReclaim=%t work = %+v, want %+v", allow, got, want)
		}
	}
}

func TestDemandDefaultsCPUWhenPlanNamesRAM(t *testing.T) {
	cases := []struct {
		name     string
		capacity modelvariant.Capacity
		want     capacity.Demand
	}{
		{"cpu declared", modelvariant.Capacity{RAMPeakBytes: 4, CPUMilli: 6000}, capacity.Demand{RAMBytes: 4, CPUMilli: 6000}},
		{"ram without cpu", modelvariant.Capacity{RAMPeakBytes: 4, VRAMPeakBytes: 8}, capacity.Demand{RAMBytes: 4, VRAMBytes: 8, CPUMilli: 2000}},
		{"neither", modelvariant.Capacity{VRAMPeakBytes: 8}, capacity.Demand{VRAMBytes: 8}},
	}
	for _, c := range cases {
		if got := Demand(modelvariant.Plan{Capacity: c.capacity}); got != c.want {
			t.Errorf("%s: demand = %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestAcquireOnABusyHostIsUnavailableAndHoldsNothing(t *testing.T) {
	host := admissiontest.NewHost(t, admissiontest.GiB(23)) // 1 GiB of the GPU is free; the plan needs 2
	_, err := Acquire(context.Background(), testPlan(t.TempDir()), Options{Broker: host.Broker})
	var unavailable *UnavailableError
	if !errors.As(err, &unavailable) || unavailable.Reason == "" {
		t.Fatalf("error = %v, want an UnavailableError that says why", err)
	}
	if live := host.Live(testOwner); len(live) != 0 {
		t.Fatalf("a refused admission holds claims: %+v", live)
	}
	disks, err := host.Broker.ListDiskJobs(context.Background(), testOwner, false)
	if err != nil || len(disks) != 0 {
		t.Fatalf("a refused admission reserved disk: %+v, %v", disks, err)
	}
}

func TestAcquireDiskRefusalReleasesTheClaims(t *testing.T) {
	host := admissiontest.NewHost(t, 0)
	plan := testPlan(t.TempDir())
	plan.Capacity.DiskPaths[0].PeakBytes = 1 << 60 // more than any disk has
	_, err := Acquire(context.Background(), plan, Options{Broker: host.Broker})
	var unavailable *UnavailableError
	if !errors.As(err, &unavailable) || !errors.Is(err, capacity.ErrDiskAdmissionDenied) {
		t.Fatalf("error = %v, want UnavailableError wrapping the disk refusal", err)
	}
	if live := host.Live(testOwner); len(live) != 0 {
		t.Fatalf("claims still held after the disk refusal: %+v", live)
	}
}

func TestMaintainKeepsAHealthyLeaseAndLosingAClaimCancelsTheRun(t *testing.T) {
	host := admissiontest.NewHost(t, 0)
	lease, err := Acquire(context.Background(), testPlan(t.TempDir()), Options{Broker: host.Broker, HeartbeatInterval: 5 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	runCtx, cancelRun := context.WithCancel(context.Background())
	defer cancelRun()
	lost := make(chan error, 1)
	stop := lease.Maintain(runCtx, func(err error) {
		lost <- err
		cancelRun()
	})
	defer stop()

	// Renewals succeed while the claims are held.
	select {
	case err := <-lost:
		t.Fatalf("a healthy lease reported loss: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if runCtx.Err() != nil {
		t.Fatal("a healthy lease cancelled the run")
	}

	// Another writer ends one claim: the next renewal is refused.
	host.Release(lease.Receipt().Claims[0].ClaimID)
	select {
	case err := <-lost:
		if err == nil {
			t.Fatal("loss reported without an error")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a released claim was not reported lost")
	}
	if runCtx.Err() == nil {
		t.Fatal("the run was not cancelled when the lease was lost")
	}
	stop()
	if err := lease.Settle(context.Background()); err != nil {
		t.Logf("Settle after loss reported: %v", err) // the lost claim is already released; the rest must still go
	}
	if live := host.Live(testOwner); len(live) != 0 {
		t.Fatalf("claims held after settling a lost lease: %+v", live)
	}
}

func TestAcquireScopesDiskJobByAttempt(t *testing.T) {
	host := admissiontest.NewHost(t, 0)
	lease, err := Acquire(context.Background(), testPlan(t.TempDir()), Options{Broker: host.Broker, DiskJobID: "job-1-attempt-2"})
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	disks, err := host.Broker.ListDiskJobs(context.Background(), testOwner, true)
	if err != nil || len(disks) != 1 || disks[0].JobID != "job-1-attempt-2" {
		t.Fatalf("disk jobs = %+v, %v", disks, err)
	}
	if disk := lease.Receipt().Disk; disk == nil || disk.JobID != "job-1-attempt-2" {
		t.Fatalf("disk pin = %+v", disk)
	}
	if err := lease.Settle(context.Background()); err != nil {
		t.Fatalf("Settle: %v", err)
	}
}

func TestCheckSaysWhatTheHostWouldDo(t *testing.T) {
	plan := testPlan(t.TempDir())

	// Without a run time there is no decision, and nothing is opened.
	unknown, err := Check(context.Background(), plan, 0, nil)
	if err != nil || unknown.Decided() || unknown.Owner != testOwner || unknown.Demand.VRAMBytes != 2<<30 || len(unknown.Disk) != 1 {
		t.Fatalf("unknown run: %+v, %v", unknown, err)
	}

	run := 45 * time.Minute
	cases := []struct {
		name     string
		occupied int64
		at       time.Time
		wantRun  bool
		wantHold string
	}{
		{"quiet hours, room: starts", 0, admissiontest.QuietAt, true, ""},
		{"busy hours, room: waits for quiet", 0, admissiontest.BusyAt, false, "busyAhead"},
		{"quiet hours, GPU taken: no room", admissiontest.GiB(23), admissiontest.QuietAt, false, "noRoom"},
	}
	for _, c := range cases {
		host := admissiontest.NewHostAt(t, c.occupied, c.at)
		forecast, err := Check(context.Background(), plan, run, host.Broker)
		if err != nil || !forecast.Decided() {
			t.Fatalf("%s: %+v, %v", c.name, forecast, err)
		}
		if forecast.Start.Run != c.wantRun || forecast.Start.Hold != c.wantHold || (!c.wantRun && forecast.Start.Reason == "") {
			t.Errorf("%s: start = %+v, want run=%t hold=%q with the host's reason", c.name, forecast.Start, c.wantRun, c.wantHold)
		}
		if live := host.Live(testOwner); len(live) != 0 {
			t.Errorf("%s: Check claimed capacity: %+v", c.name, live)
		}
	}
}

func TestPathBytes(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "one"), []byte("1234"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "nested", "two"), []byte("123456"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := pathBytes(dir)
	if err != nil || got != 10 {
		t.Fatalf("pathBytes = %d, %v; want 10", got, err)
	}
	missing, err := pathBytes(filepath.Join(dir, "absent"))
	if err != nil || missing != 0 {
		t.Fatalf("missing pathBytes = %d, %v; want 0", missing, err)
	}
}

func testPlan(artifactDir string) modelvariant.Plan {
	return modelvariant.Plan{
		JobID: "job-1",
		Capacity: modelvariant.Capacity{
			RAMPeakBytes: 1 << 30, VRAMPeakBytes: 2 << 30, CPUMilli: 4000,
			DiskPaths: []modelvariant.DiskPath{{Path: artifactDir, Role: "output", PeakBytes: 1 << 20}},
		},
	}
}
