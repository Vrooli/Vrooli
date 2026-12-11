package variantjobs

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/packages/capacity"
)

type fakeHostLease struct {
	claims     []capacity.ClaimRef
	heartbeats int
	releases   int
	releaseErr error
}

func (l *fakeHostLease) Heartbeat(context.Context) error { l.heartbeats++; return nil }
func (l *fakeHostLease) Release(context.Context) error   { l.releases++; return l.releaseErr }
func (l *fakeHostLease) Claims() []capacity.ClaimRef     { return l.claims }

type fakeDiskLease struct {
	receipt    capacity.DiskJobReceipt
	heartbeats int
	releases   int
}

func (d *fakeDiskLease) Heartbeat(context.Context) error { d.heartbeats++; return nil }
func (d *fakeDiskLease) Observe(context.Context) (capacity.DiskJobHeadroom, error) {
	return capacity.DiskJobHeadroom{}, nil
}
func (d *fakeDiskLease) Extend(context.Context, []capacity.DiskJobPath) (capacity.DiskJobReceipt, error) {
	return d.receipt, nil
}
func (d *fakeDiskLease) SamplePath(context.Context, string, int64, int64) (capacity.DiskJobReceipt, error) {
	return d.receipt, nil
}
func (d *fakeDiskLease) Complete(context.Context) (capacity.DiskJobReceipt, error) {
	d.receipt.Status = "completed"
	return d.receipt, nil
}
func (d *fakeDiskLease) Release(context.Context) error        { d.releases++; return nil }
func (d *fakeDiskLease) Reservation() capacity.DiskJobReceipt { return d.receipt }

type fakeCapacityBroker struct {
	admitted   []capacity.Work
	host       *fakeHostLease
	verdict    capacity.Verdict
	admitErr   error
	reserveErr error
	disk       *fakeDiskLease
	diskReq    capacity.DiskJobRequest

	reattachFound bool
	reattachErr   error
	reattachOwner string
	reattachRAM   int64
	reattachCPU   int64
	current       capacity.DiskJobReceipt
}

func (b *fakeCapacityBroker) Admit(_ context.Context, work capacity.Work) (capacity.RenewableLease, capacity.Verdict, error) {
	b.admitted = append(b.admitted, work)
	if b.host == nil || b.admitErr != nil {
		return nil, b.verdict, b.admitErr
	}
	return b.host, b.verdict, nil
}
func (b *fakeCapacityBroker) ReattachResources(_ context.Context, owner string, ram, cpu int64) (capacity.RenewableLease, bool, error) {
	b.reattachOwner, b.reattachRAM, b.reattachCPU = owner, ram, cpu
	if b.reattachErr != nil || !b.reattachFound {
		return nil, b.reattachFound, b.reattachErr
	}
	return b.host, true, nil
}
func (b *fakeCapacityBroker) ReserveDiskJob(_ context.Context, request capacity.DiskJobRequest) (capacity.DiskJobLease, error) {
	b.diskReq = request
	if b.reserveErr != nil {
		return nil, b.reserveErr
	}
	b.disk = &fakeDiskLease{receipt: capacity.DiskJobReceipt{ID: "disk-1", OwnerID: request.OwnerID, JobID: request.JobID, Status: "active"}}
	return b.disk, nil
}
func (b *fakeCapacityBroker) ReattachDiskJob(context.Context, string, string, string) (capacity.DiskJobLease, error) {
	b.disk = &fakeDiskLease{receipt: b.current}
	return b.disk, nil
}
func (b *fakeCapacityBroker) GetDiskJob(context.Context, string, string) (capacity.DiskJobReceipt, error) {
	return b.current, nil
}

const testJobID = "job-1"

func admissionPlan() Plan {
	return Plan{JobID: testJobID, RAMPeakBytes: 3 << 30, DiskPaths: []DiskPath{{Path: "/data/models", Role: "variant-output", PeakBytes: 1 << 20}}}
}

func attemptDir(t *testing.T) string {
	return filepath.Join(t.TempDir(), testJobID, "attempt-001")
}

func grantedHost() *fakeHostLease {
	return &fakeHostLease{claims: []capacity.ClaimRef{
		{ID: "cpu-1", Generation: 2, ResourceKind: "cpu", AmountBytes: 4000},
		{ID: "ram-1", Generation: 1, ResourceKind: "ram", AmountBytes: 3 << 30},
	}}
}

func TestAcquireAdmitsRAMAndCPUInOneGrantThenReservesDisk(t *testing.T) {
	broker := &fakeCapacityBroker{host: grantedHost()}
	admitter := &SharedWorkerAdmitter{Broker: broker}
	// attemptFromWorkDir needs the job directory name, so build the path under it.
	admission, err := admitter.Acquire(context.Background(), admissionPlan(), attemptDir(t))
	if err != nil {
		t.Fatal(err)
	}
	owner := workerDiskOwner + ":" + testJobID
	want := capacity.Work{OwnerID: owner, Tier: "batch", NoReclaim: true, Demand: capacity.Demand{RAMBytes: 3 << 30, CPUMilli: 4000}}
	if len(broker.admitted) != 1 || broker.admitted[0] != want {
		t.Fatalf("admissions = %+v, want one %+v", broker.admitted, want)
	}
	receipt := admission.Receipt()
	if receipt.RAM != (HostClaimPin{ClaimID: "ram-1", Generation: 1, OwnerID: owner, Kind: "ram", Amount: 3 << 30, Status: "granted"}) ||
		receipt.CPU != (HostClaimPin{ClaimID: "cpu-1", Generation: 2, OwnerID: owner, Kind: "cpu", Amount: 4000, Status: "granted"}) {
		t.Fatalf("receipt does not pin the exact granted claims: %+v", receipt)
	}
	if broker.diskReq.OwnerID != workerDiskOwner || broker.diskReq.FloorBytes != 0 || broker.diskReq.JobID != workerDiskJobID(testJobID, 1) || broker.diskReq.ProcessID == 0 {
		t.Fatalf("disk reservation = %+v", broker.diskReq)
	}
}

func TestAcquireRefusalIsAnUnavailableErrorAndReservesNoDisk(t *testing.T) {
	broker := &fakeCapacityBroker{verdict: capacity.Verdict{Kind: "queue", Reason: "ram is not free"}}
	_, err := (&SharedWorkerAdmitter{Broker: broker}).Acquire(context.Background(), admissionPlan(), attemptDir(t))
	var unavailable *capacity.UnavailableError
	if !errors.As(err, &unavailable) || unavailable.Verdict.Reason != "ram is not free" {
		t.Fatalf("refusal = %v, want *capacity.UnavailableError", err)
	}
	if broker.disk != nil {
		t.Fatal("disk was reserved after a host refusal")
	}
	broker = &fakeCapacityBroker{admitErr: errors.New("ledger unreachable")}
	_, err = (&SharedWorkerAdmitter{Broker: broker}).Acquire(context.Background(), admissionPlan(), attemptDir(t))
	if err == nil || errors.As(err, &unavailable) {
		t.Fatalf("failure = %v, want a failure that is not a refusal", err)
	}
}

func TestAcquireReleasesHostClaimsWhenDiskIsRefused(t *testing.T) {
	broker := &fakeCapacityBroker{host: grantedHost(), reserveErr: capacity.ErrDiskAdmissionDenied}
	_, err := (&SharedWorkerAdmitter{Broker: broker}).Acquire(context.Background(), admissionPlan(), attemptDir(t))
	if !errors.Is(err, capacity.ErrDiskAdmissionDenied) || broker.host.releases != 1 {
		t.Fatalf("disk refusal err=%v hostReleases=%d, want the denial and a released grant", err, broker.host.releases)
	}
}

func TestAcquireRefusesAGrantThatIsNotTheExactRequest(t *testing.T) {
	host := grantedHost()
	host.claims[1].AmountBytes = 1 << 30
	broker := &fakeCapacityBroker{host: host}
	_, err := (&SharedWorkerAdmitter{Broker: broker}).Acquire(context.Background(), admissionPlan(), attemptDir(t))
	if err == nil || host.releases != 1 || broker.disk != nil {
		t.Fatalf("undersized grant err=%v releases=%d disk=%v", err, host.releases, broker.disk)
	}
}

func TestAdmissionRenewsHostAndDiskTogetherAndReleasesHostAfterDiskCompletes(t *testing.T) {
	broker := &fakeCapacityBroker{host: grantedHost()}
	admission, err := (&SharedWorkerAdmitter{Broker: broker}).Acquire(context.Background(), admissionPlan(), attemptDir(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := admission.Heartbeat(context.Background()); err != nil || broker.host.heartbeats != 1 || broker.disk.heartbeats != 1 {
		t.Fatalf("heartbeat err=%v host=%d disk=%d", err, broker.host.heartbeats, broker.disk.heartbeats)
	}
	if err := admission.Release(context.Background()); err == nil || broker.host.releases != 0 {
		t.Fatalf("host claims released before the DiskJob completed: err=%v releases=%d", err, broker.host.releases)
	}
	samples := []capacity.DiskJobPathSample{{Path: "/data/models", Bytes: 10}}
	if _, err := admission.Complete(context.Background(), samples); err != nil {
		t.Fatal(err)
	}
	broker.host.releaseErr = errors.New("ledger busy")
	if err := admission.Release(context.Background()); err == nil {
		t.Fatal("failed release reported success")
	}
	broker.host.releaseErr = nil
	if err := admission.Release(context.Background()); err != nil {
		t.Fatalf("retried release: %v", err)
	}
	if err := admission.Release(context.Background()); err != nil || broker.host.releases != 2 {
		t.Fatalf("release after settle err=%v releases=%d, want no further ledger call", err, broker.host.releases)
	}
}

func reattachReceipt(owner string) WorkerAdmissionReceipt {
	return WorkerAdmissionReceipt{
		Attempt: 1,
		Paths:   []DiskPath{{Path: "/data/models", Role: "variant-output", PeakBytes: 1 << 20}},
		RAM:     HostClaimPin{ClaimID: "ram-1", Generation: 1, OwnerID: owner, Kind: "ram", Amount: 3 << 30, Status: "granted"},
		CPU:     HostClaimPin{ClaimID: "cpu-1", Generation: 2, OwnerID: owner, Kind: "cpu", Amount: 4000, Status: "granted"},
		DiskJob: capacity.DiskJobReceipt{ID: "disk-1", OwnerID: workerDiskOwner, JobID: workerDiskJobID(testJobID, 1)},
	}
}

func reattachBroker() *fakeCapacityBroker {
	return &fakeCapacityBroker{host: grantedHost(), reattachFound: true,
		current: capacity.DiskJobReceipt{ID: "disk-1", OwnerID: workerDiskOwner, JobID: workerDiskJobID(testJobID, 1), Status: "active"}}
}

func TestReattachResumesTheExactHostClaimsAndTheDiskJob(t *testing.T) {
	owner := workerDiskOwner + ":" + testJobID
	broker := reattachBroker()
	admission, err := (&SharedWorkerAdmitter{Broker: broker}).Reattach(context.Background(), reattachReceipt(owner))
	if err != nil {
		t.Fatal(err)
	}
	if broker.reattachOwner != owner || broker.reattachRAM != 3<<30 || broker.reattachCPU != 4000 {
		t.Fatalf("reattached %q ram=%d cpu=%d", broker.reattachOwner, broker.reattachRAM, broker.reattachCPU)
	}
	if broker.host.heartbeats != 1 || broker.disk.heartbeats != 1 {
		t.Fatalf("reattach did not renew both: host=%d disk=%d", broker.host.heartbeats, broker.disk.heartbeats)
	}
	if _, err := admission.Complete(context.Background(), []capacity.DiskJobPathSample{{Path: "/data/models", Bytes: 1}}); err != nil {
		t.Fatal(err)
	}
	if err := admission.Release(context.Background()); err != nil || broker.host.releases != 1 {
		t.Fatalf("release of reattached claims err=%v releases=%d", err, broker.host.releases)
	}
}

func TestReattachProceedsWithTheDiskJobWhenTheLedgerAlreadyFreedTheHostClaims(t *testing.T) {
	broker := reattachBroker()
	broker.reattachFound = false // the holder died and the ledger released its claims
	admission, err := (&SharedWorkerAdmitter{Broker: broker}).Reattach(context.Background(), reattachReceipt(workerDiskOwner+":"+testJobID))
	if err != nil {
		t.Fatalf("reattach with freed host claims: %v", err)
	}
	if broker.disk == nil || broker.disk.heartbeats != 1 {
		t.Fatalf("DiskJob was not reattached and renewed: %+v", broker.disk)
	}
	if err := admission.Heartbeat(context.Background()); err != nil {
		t.Fatalf("heartbeat without host claims: %v", err)
	}
}

func TestReattachRefusesHostClaimsThatAreNotTheReceiptsClaims(t *testing.T) {
	owner := workerDiskOwner + ":" + testJobID
	t.Run("generation changed", func(t *testing.T) {
		broker := reattachBroker()
		broker.host.claims[0].Generation = 9
		if _, err := (&SharedWorkerAdmitter{Broker: broker}).Reattach(context.Background(), reattachReceipt(owner)); err == nil {
			t.Fatal("changed claim was reattached")
		}
	})
	t.Run("ledger refuses the claim set", func(t *testing.T) {
		broker := reattachBroker()
		broker.reattachErr = capacity.ErrResourceClaimsNotReusable
		if _, err := (&SharedWorkerAdmitter{Broker: broker}).Reattach(context.Background(), reattachReceipt(owner)); !errors.Is(err, capacity.ErrResourceClaimsNotReusable) {
			t.Fatalf("err=%v, want the ledger's refusal", err)
		}
	})
	t.Run("receipt pins different owners", func(t *testing.T) {
		receipt := reattachReceipt(owner)
		receipt.CPU.OwnerID = owner + ":cpu"
		if _, err := (&SharedWorkerAdmitter{Broker: reattachBroker()}).Reattach(context.Background(), receipt); err == nil {
			t.Fatal("receipt with split owners was reattached")
		}
	})
}
