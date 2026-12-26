package hyperframes

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/capacity"
)

type admissionLease struct {
	released     atomic.Bool
	heartbeatErr error
	releaseErr   error
}

func (l *admissionLease) Release(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	l.released.Store(true)
	return l.releaseErr
}
func (l *admissionLease) Heartbeat(ctx context.Context) error { return l.heartbeatErr }

type admissionBroker struct {
	lease     capacity.RenewableLease
	diskLease capacity.DiskJobLease
	verdict   capacity.Verdict
	err       error
	ram, cpu  int64
	owner     string
	closed    bool
}

func (b *admissionBroker) Admit(_ context.Context, work capacity.Work) (capacity.RenewableLease, capacity.Verdict, error) {
	b.owner, b.ram, b.cpu = work.OwnerID, work.Demand.RAMBytes, work.Demand.CPUMilli
	return b.lease, b.verdict, b.err
}

// every renews at a fixed cadence so tests control how often heartbeats fire.
func every(interval time.Duration) renewalMaintainer {
	return func(ctx context.Context, lease capacity.RenewableLease) *capacity.Scope {
		return capacity.MaintainWithInterval(ctx, lease, interval)
	}
}

func (b *admissionBroker) ReserveDiskJob(context.Context, capacity.DiskJobRequest) (capacity.DiskJobLease, error) {
	return nil, errors.New("unexpected disk reservation in RAM/CPU-only admission test")
}

func (b *admissionBroker) AttachDiskJobLease(context.Context, capacity.DiskJobCredential) (capacity.DiskJobLease, error) {
	if b.diskLease == nil {
		return nil, errors.New("unexpected delegated disk lease in RAM/CPU-only admission test")
	}
	return b.diskLease, nil
}
func (b *admissionBroker) Close() error { b.closed = true; return nil }
func factory(b *admissionBroker) renderBrokerFactory {
	return func(context.Context) (renderBroker, error) { return b, nil }
}

func TestRenderAdmissionRefusesUnavailableDeniedAndQueuedBeforeWork(t *testing.T) {
	for _, kind := range []string{"deny", "queue", "degrade", "grant"} {
		t.Run(kind, func(t *testing.T) {
			b := &admissionBroker{verdict: capacity.Verdict{Kind: kind, Reason: "insufficient headroom"}}
			called := false
			r, err := withRenderAdmission(context.Background(), 4096, factory(b), every(time.Hour), func(context.Context) (Receipt, error) { called = true; return Receipt{}, nil })
			if err == nil || called || !b.closed || r.Admission.Release != "not_acquired" {
				t.Fatalf("unsafe admission: %+v %v called=%v", r, err, called)
			}
		})
	}
	_, err := withRenderAdmission(context.Background(), 4096, func(context.Context) (renderBroker, error) { return nil, errors.New("sensor offline") }, every(time.Hour), func(context.Context) (Receipt, error) {
		t.Fatal("work after unavailable broker")
		return Receipt{}, nil
	})
	if err == nil || !strings.Contains(err.Error(), "sensor offline") {
		t.Fatalf("missing refusal: %v", err)
	}
}

func TestReadDiskJobCredentialRequiresStablePrivateRegularFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lease.json")
	contents := `{"id":"dsk-example","capability":"secret","process_id":123,"process_start":"456"}`
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	credential, err := readDiskJobCredential(context.Background(), path)
	if err != nil || credential.ID != "dsk-example" || credential.Capability != "secret" || credential.ProcessID != 123 || credential.ProcessStart != "456" {
		t.Fatalf("private lease credential read = %+v, %v", credential, err)
	}
	if err := os.Chmod(path, 0o604); err != nil {
		t.Fatal(err)
	}
	if _, err := readDiskJobCredential(context.Background(), path); err == nil {
		t.Fatal("accepted a group/world-readable lease credential")
	}
	alias := filepath.Join(dir, "lease-alias.json")
	if err := os.Symlink(path, alias); err != nil {
		t.Fatal(err)
	}
	if _, err := readDiskJobCredential(context.Background(), alias); err == nil {
		t.Fatal("accepted a symlink lease credential")
	}
}

func TestRenderAdmissionHoldsBudgetUntilWorkReturnsAndReleases(t *testing.T) {
	l := &admissionLease{}
	b := &admissionBroker{lease: l, verdict: capacity.Verdict{Kind: "grant"}}
	r, err := withRenderAdmission(context.Background(), 4096, factory(b), every(time.Hour), func(context.Context) (Receipt, error) {
		if l.released.Load() {
			t.Fatal("released before render cleanup")
		}
		return Receipt{Status: "completed", OutputSHA256: "retained-output"}, nil
	})
	if err != nil || !l.released.Load() || !b.closed || b.ram != 4<<30 || b.cpu != 2000 || !strings.HasPrefix(b.owner, "hyperframes:") || r.Admission.Release != "released" || r.OutputSHA256 != "retained-output" {
		t.Fatalf("bad admission lifecycle: %+v %v broker=%+v", r, err, b)
	}
}

func TestRenderAdmissionCancellationReleasesWithIndependentCleanupContext(t *testing.T) {
	l := &admissionLease{}
	b := &admissionBroker{lease: l, verdict: capacity.Verdict{Kind: "grant"}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, err := withRenderAdmission(ctx, 1024, factory(b), every(time.Hour), func(work context.Context) (Receipt, error) { cancel(); <-work.Done(); return Receipt{}, work.Err() })
	if !errors.Is(err, context.Canceled) || !l.released.Load() || r.Admission.Release != "released" {
		t.Fatalf("cancel cleanup: %+v %v", r, err)
	}
}

func TestRenderAdmissionRenewalFailureCancelsWorkBeforeRelease(t *testing.T) {
	l := &admissionLease{heartbeatErr: errors.New("lease superseded")}
	b := &admissionBroker{lease: l, verdict: capacity.Verdict{Kind: "grant"}}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	r, err := withRenderAdmission(ctx, 1024, factory(b), every(time.Millisecond), func(work context.Context) (Receipt, error) {
		<-work.Done()
		if l.released.Load() {
			t.Error("released before owned cleanup joined")
		}
		return Receipt{}, work.Err()
	})
	if err == nil || !strings.Contains(err.Error(), "lease superseded") || !l.released.Load() || r.Admission.Release != "released" {
		t.Fatalf("lost lease not surfaced: %+v %v", r, err)
	}
}

func TestRenderAdmissionRetainsClaimWhenOwnedCleanupIsUnknown(t *testing.T) {
	l := &admissionLease{}
	b := &admissionBroker{lease: l, verdict: capacity.Verdict{Kind: "grant"}}
	r, err := withRenderAdmission(context.Background(), 1024, factory(b), every(time.Hour), func(context.Context) (Receipt, error) {
		return Receipt{}, errors.Join(errOwnedCleanup, errors.New("scope cannot be read"))
	})
	if !errors.Is(err, errOwnedCleanup) || l.released.Load() || r.Admission.Release != "retained_until_expiry_cleanup_unverified" {
		t.Fatalf("unknown cleanup released: %+v %v", r, err)
	}
}

func TestRenderAdmissionReleaseFailurePreservesOutputIdentityAndFailsInvocation(t *testing.T) {
	l := &admissionLease{releaseErr: errors.New("ledger unavailable")}
	b := &admissionBroker{lease: l, verdict: capacity.Verdict{Kind: "grant"}}
	r, err := withRenderAdmission(context.Background(), 1024, factory(b), every(time.Hour), func(context.Context) (Receipt, error) { return Receipt{OutputSHA256: "already-published"}, nil })
	if err == nil || !strings.Contains(err.Error(), "ledger unavailable") || r.OutputSHA256 != "already-published" || r.Admission.Release != "failed" {
		t.Fatalf("lost retained output/release error: %+v %v", r, err)
	}
}

func TestOwnedCleanupFailureIsTypedForCapacityRetention(t *testing.T) {
	err := waitOwned(context.Background(), func() error { return nil }, func(context.Context) error { return nil }, func() ([]int, error) { return nil, errors.New("unknown scope") })
	if !errors.Is(err, errOwnedCleanup) {
		t.Fatalf("cleanup failure not typed: %v", err)
	}
}

// Completing work during a heartbeat must not turn cleanup cancellation into
// a false render failure. Synchronization makes this race deterministic.
type blockingHeartbeatLease struct {
	admissionLease
	started chan struct{}
}

func (l *blockingHeartbeatLease) Heartbeat(ctx context.Context) error {
	close(l.started)
	<-ctx.Done()
	return ctx.Err()
}

func TestRenderCompletionCancelsInflightHeartbeatWithoutFalseFailure(t *testing.T) {
	l := &blockingHeartbeatLease{started: make(chan struct{})}
	b := &admissionBroker{lease: l, verdict: capacity.Verdict{Kind: "grant"}}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	r, err := withRenderAdmission(ctx, 1024, factory(b), every(time.Millisecond), func(context.Context) (Receipt, error) {
		<-l.started
		return Receipt{Status: "completed"}, nil
	})
	if err != nil || r.Status != "completed" || !l.released.Load() {
		t.Fatalf("completion became failure: %+v %v", r, err)
	}
}

type delegatedDiskLease struct {
	reservation capacity.DiskJobReceipt
	paths       []capacity.DiskJobPath
	heartbeats  atomic.Int32
	extends     atomic.Int32
	observes    atomic.Int32
	completes   atomic.Int32
	releases    atomic.Int32
	denied      bool
}

func (l *delegatedDiskLease) Heartbeat(context.Context) error {
	l.heartbeats.Add(1)
	return nil
}
func (l *delegatedDiskLease) Observe(context.Context) (capacity.DiskJobHeadroom, error) {
	l.observes.Add(1)
	return capacity.DiskJobHeadroom{LeaseID: l.reservation.ID, Status: "active"}, nil
}
func (l *delegatedDiskLease) Extend(_ context.Context, paths []capacity.DiskJobPath) (capacity.DiskJobReceipt, error) {
	l.extends.Add(1)
	l.paths = append([]capacity.DiskJobPath(nil), paths...)
	if l.denied {
		return capacity.DiskJobReceipt{}, capacity.ErrDiskAdmissionDenied
	}
	return l.reservation, nil
}
func (l *delegatedDiskLease) SamplePath(context.Context, string, int64, int64) (capacity.DiskJobReceipt, error) {
	return capacity.DiskJobReceipt{}, errors.New("unexpected sample")
}
func (l *delegatedDiskLease) Complete(context.Context) (capacity.DiskJobReceipt, error) {
	l.completes.Add(1)
	return capacity.DiskJobReceipt{}, nil
}
func (l *delegatedDiskLease) Release(context.Context) error {
	l.releases.Add(1)
	return nil
}
func (l *delegatedDiskLease) Reservation() capacity.DiskJobReceipt { return l.reservation }

func TestRenderDelegatesAndExtendsParentDiskLeaseWithoutCompletingIt(t *testing.T) {
	inputDir := t.TempDir()
	out := filepath.Join(t.TempDir(), "render")
	diskPaths, err := renderDiskPaths(Request{InputDir: inputDir}, out)
	if err != nil {
		t.Fatal(err)
	}
	disk := &delegatedDiskLease{reservation: capacity.DiskJobReceipt{ID: "dsk-parent", Status: "active"}}
	ram := &admissionLease{}
	b := &admissionBroker{lease: ram, diskLease: disk, verdict: capacity.Verdict{Kind: "grant"}}
	leaseFile := filepath.Join(t.TempDir(), "lease.json")
	if err := os.WriteFile(leaseFile, []byte(`{"id":"dsk-parent","capability":"secret","process_id":123,"process_start":"456"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	r, err := withRenderAdmissionAndDisk(ctx, 1024, factory(b), every(time.Millisecond), diskPaths, leaseFile, func(context.Context) (Receipt, error) {
		deadline := time.Now().Add(250 * time.Millisecond)
		for disk.heartbeats.Load() == 0 && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if disk.heartbeats.Load() == 0 {
			t.Error("delegated render did not heartbeat the parent lease")
		}
		return Receipt{Status: "completed"}, nil
	})
	if err != nil {
		t.Fatalf("delegated render admission: %v", err)
	}
	if disk.extends.Load() != 1 || disk.observes.Load() < 1 || disk.completes.Load() != 0 || disk.releases.Load() != 0 {
		t.Fatalf("delegated lease lifecycle: extends=%d observes=%d completes=%d releases=%d", disk.extends.Load(), disk.observes.Load(), disk.completes.Load(), disk.releases.Load())
	}
	if len(disk.paths) != 2 || disk.paths[0].PeakBytes != 1 || disk.paths[1].PeakBytes != 6<<30 {
		t.Fatalf("delegated render did not declare source and candidate paths: %+v", disk.paths)
	}
	if r.Admission == nil || r.Admission.DiskJob == nil || r.Admission.DiskJob.ID != "dsk-parent" || r.Admission.DiskHeadroom == nil {
		t.Fatalf("delegated lease receipt was not bound to render response: %+v", r.Admission)
	}
	if !ram.released.Load() || r.Admission.Release != "released" {
		t.Fatalf("RAM lease lifecycle not released after child render: %+v", r.Admission)
	}
}

func TestRenderDelegatedDiskExtensionDenialStopsBeforeWorkAndKeepsParentOwned(t *testing.T) {
	inputDir := t.TempDir()
	diskPaths, err := renderDiskPaths(Request{InputDir: inputDir}, filepath.Join(t.TempDir(), "render"))
	if err != nil {
		t.Fatal(err)
	}
	disk := &delegatedDiskLease{reservation: capacity.DiskJobReceipt{ID: "dsk-parent", Status: "active"}, denied: true}
	ram := &admissionLease{}
	b := &admissionBroker{lease: ram, diskLease: disk, verdict: capacity.Verdict{Kind: "grant"}}
	leaseFile := filepath.Join(t.TempDir(), "lease.json")
	if err := os.WriteFile(leaseFile, []byte(`{"id":"dsk-parent","capability":"secret","process_id":123,"process_start":"456"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	called := false
	_, err = withRenderAdmissionAndDisk(context.Background(), 1024, factory(b), every(time.Hour), diskPaths, leaseFile, func(context.Context) (Receipt, error) {
		called = true
		return Receipt{Status: "completed"}, nil
	})
	if err == nil || !strings.Contains(err.Error(), "extend render disk admission before writes") || called {
		t.Fatalf("disk-extension denial did not stop before renderer: err=%v called=%v", err, called)
	}
	if disk.completes.Load() != 0 || disk.releases.Load() != 0 || disk.extends.Load() != 1 || !ram.released.Load() {
		t.Fatalf("delegated parent lifecycle on denial: extends=%d completes=%d releases=%d ramReleased=%v", disk.extends.Load(), disk.completes.Load(), disk.releases.Load(), ram.released.Load())
	}
}
