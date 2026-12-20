package localqemu

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	cloudprovider "compute-manager/internal/provider"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/packages/capacity"
)

type refusingAdmission struct{ calls int }

func (a *refusingAdmission) Acquire(context.Context, AdmissionRequest) (*QEMULease, error) {
	a.calls++
	return nil, errors.New("disk floor denied")
}
func (a *refusingAdmission) Reattach(context.Context, CapacityReceipt) (*QEMULease, error) {
	return nil, errors.New("not used")
}
func (a *refusingAdmission) FindOrphan(context.Context, string, string) (CapacityReceipt, bool, error) {
	return CapacityReceipt{}, false, nil
}
func (a *refusingAdmission) Reconcile(context.Context, CapacityReceipt) error        { return nil }
func (a *refusingAdmission) ReleaseResources(context.Context, CapacityReceipt) error { return nil }

func TestAdapterRefusesQEMUCreateBeforeAnyQEMUEffectWithoutCapacityAdmission(t *testing.T) {
	primary := storage.Paths{ConfigDir: filepath.Join(t.TempDir(), "config"), DataDir: filepath.Join(t.TempDir(), "data"), CacheDir: filepath.Join(t.TempDir(), "cache"), LogsDir: filepath.Join(t.TempDir(), "logs"), StateDir: filepath.Join(t.TempDir(), "state")}
	for _, path := range []string{primary.ConfigDir, primary.DataDir, primary.CacheDir, primary.LogsDir, primary.StateDir} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	roots := filerouting.New(primary)
	if _, err := roots.InstallLeasedTestRoots("local-qemu-capacity-refusal", time.Minute, false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = roots.ClearTestRoots("local-qemu-capacity-refusal") })
	image := filepath.Join(t.TempDir(), "fixture.img")
	if err := os.WriteFile(image, []byte("read-only fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	qemuCreateCalls, starts := 0, 0
	qemu := LocalQEMUProvider{
		MeasureImage: func(string) (int64, error) { return 1 << 30, nil },
		LookPath:     func(name string) (string, error) { return "/fixture/" + name, nil },
		RunImage: func(...string) error {
			qemuCreateCalls++
			return nil
		},
		BuildCloudInit: func(string, string, string, string) error { return nil },
		StartProcess: func(string, []string, string) (int, error) {
			starts++
			return 12345, nil
		},
	}
	admission := &refusingAdmission{}
	adapter := &Adapter{Roots: roots, QEMU: qemu, Admission: admission, RequireCapacity: true}
	ctx := database.WithTestMode(context.Background())
	if err := adapter.RecoverCapacity(ctx); err != nil {
		t.Fatal(err)
	}
	_, err := adapter.Create(ctx, cloudprovider.Spec{
		Region: "local", Size: "headless-linux", Image: image, Memory: "2048", CPUs: 2,
		Profile: string(ProfileHeadlessLinux), SSHUser: "vrooli", SSHAuthorizedKey: fixtureAuthorizedPublicKey(),
		Tags: map[string]string{"vrooli-request": "capacity-refusal"},
	})
	if err == nil || admission.calls != 1 || qemuCreateCalls != 0 || starts != 0 {
		t.Fatalf("Create err=%v admission=%d qemu-img writes=%d process starts=%d", err, admission.calls, qemuCreateCalls, starts)
	}
}

func TestAdapterMissingBrokerIsNotReadyAndRefusesBeforeQEMU(t *testing.T) {
	root := filepath.Join(t.TempDir(), "manager-data")
	qemuEffects := 0
	adapter := &Adapter{
		DataDir: root, RequireCapacity: true,
		QEMU: LocalQEMUProvider{
			MeasureImage: func(string) (int64, error) { return 1 << 30, nil },
			RunImage:     func(...string) error { qemuEffects++; return nil },
			StartProcess: func(string, []string, string) (int, error) { qemuEffects++; return 1234, nil },
		},
	}
	if err := adapter.RecoverCapacity(context.Background()); err == nil {
		t.Fatal("manager became ready without the shared capacity broker")
	}
	_, err := adapter.Create(context.Background(), cloudprovider.Spec{
		Region: "local", Size: "headless-linux", Image: "/fixture/image", Memory: "2048", CPUs: 2,
		Profile: string(ProfileHeadlessLinux), SSHUser: "runner", SSHAuthorizedKey: fixtureAuthorizedPublicKey(),
		Tags: map[string]string{"vrooli-request": "missing-broker"},
	})
	if err == nil || qemuEffects != 0 {
		t.Fatalf("Create err=%v QEMU effects=%d without broker", err, qemuEffects)
	}
}

func TestAdapterBrokerRAMAndDiskRefusalsReachNoQEMUEffect(t *testing.T) {
	for _, tc := range []struct {
		name   string
		broker *fakeCapacityBroker
	}{
		{name: "insufficient RAM and CPU", broker: &fakeCapacityBroker{resourceErr: errors.New("fixture insufficient RAM/CPU"), verdict: capacity.Verdict{Kind: "deny", Reason: "insufficient RAM/CPU"}}},
		{name: "host disk floor", broker: &fakeCapacityBroker{resource: &fakeResourceLease{}, diskErr: errors.New("fixture host disk floor denied")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "manager-data")
			qemuEffects := 0
			adapter := &Adapter{
				DataDir: root, Admission: NewBrokerAdmission(tc.broker), RequireCapacity: true,
				QEMU: LocalQEMUProvider{
					MeasureImage: func(string) (int64, error) { return 1 << 30, nil },
					RunImage:     func(...string) error { qemuEffects++; return nil },
					StartProcess: func(string, []string, string) (int, error) { qemuEffects++; return 1234, nil },
				},
			}
			if err := adapter.RecoverCapacity(context.Background()); err != nil {
				t.Fatal(err)
			}
			defer adapter.CloseCapacity()
			_, err := adapter.Create(context.Background(), cloudprovider.Spec{
				Region: "local", Size: "headless-linux", Image: "/fixture/base.img", Memory: "2048", CPUs: 2,
				Profile: string(ProfileHeadlessLinux), SSHUser: "runner", SSHAuthorizedKey: fixtureAuthorizedPublicKey(),
				Tags: map[string]string{"vrooli-request": "capacity-refusal-" + tc.name},
			})
			if err == nil || qemuEffects != 0 {
				t.Fatalf("Create err=%v QEMU image/process effects=%d", err, qemuEffects)
			}
			if tc.name == "insufficient RAM and CPU" && tc.broker.request.OwnerID != "" {
				t.Fatalf("RAM/CPU refusal continued to disk reservation: %#v", tc.broker.request)
			}
			if tc.name == "host disk floor" && (tc.broker.request.FloorBytes != 0 || tc.broker.resource.releases != 1) {
				t.Fatalf("disk denial did not preserve/refund correct reservation: %#v", tc.broker)
			}
		})
	}
}

func TestAdapterCapacityRecoverySerializesOneLocalQEMUOwner(t *testing.T) {
	primary := storage.Paths{ConfigDir: filepath.Join(t.TempDir(), "config"), DataDir: filepath.Join(t.TempDir(), "data"), CacheDir: filepath.Join(t.TempDir(), "cache"), LogsDir: filepath.Join(t.TempDir(), "logs"), StateDir: filepath.Join(t.TempDir(), "state")}
	for _, path := range []string{primary.ConfigDir, primary.DataDir, primary.CacheDir, primary.LogsDir, primary.StateDir} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	roots := filerouting.New(primary)
	if _, err := roots.InstallLeasedTestRoots("local-qemu-owner-lock", time.Minute, false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = roots.ClearTestRoots("local-qemu-owner-lock") })
	ctx := database.WithTestMode(context.Background())
	first := &Adapter{Roots: roots, Admission: &refusingAdmission{}, RequireCapacity: true}
	if err := first.RecoverCapacity(ctx); err != nil {
		t.Fatal(err)
	}
	second := &Adapter{Roots: roots, Admission: &refusingAdmission{}, RequireCapacity: true}
	if err := second.RecoverCapacity(ctx); err == nil {
		t.Fatal("second Compute Manager process acquired the local-QEMU owner lock")
	}
	if err := first.CloseCapacity(); err != nil {
		t.Fatal(err)
	}
	if first.requireReady() == nil {
		t.Fatal("closed owner remained available")
	}
	if err := second.RecoverCapacity(ctx); err != nil {
		t.Fatalf("second owner could not recover after the first lock was released: %v", err)
	}
	if err := first.Destroy(ctx, "qemu-0123456789abcdef01234567"); err == nil || !strings.Contains(err.Error(), "manager lock") {
		t.Fatalf("old owner attempted destruction during handoff: %v", err)
	}
	if err := second.CloseCapacity(); err != nil {
		t.Fatal(err)
	}
}

func TestStopAndCleanRefusesToSignalUnrelatedReusedPID(t *testing.T) {
	workdir := t.TempDir()
	marker := filepath.Join(workdir, "keep")
	if err := os.WriteFile(marker, []byte("owned fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	adapter := &Adapter{}
	instance := Instance{ID: "qemu-0123456789abcdef01234567", Provider: "local-qemu", State: StateRunning, PID: os.Getpid(), Workdir: workdir}
	if err := adapter.stopAndClean(context.Background(), instance, nil); err == nil {
		t.Fatal("stopAndClean accepted an unrelated process as the local-QEMU guest")
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("unverified guest workdir was removed: %v", err)
	}
}

func TestLocalDiskReservationMeasuredBeforeDirectoryRemoval(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	b, err := capacity.NewBroker(ctx, filepath.Join(root, "broker.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	const id = "qemu-a88b0c23873ac2439ada936b"
	dir := filepath.Join(root, id)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	disk, err := b.ReserveDiskJob(ctx, capacity.DiskJobRequest{OwnerID: capacityOwnerID, JobID: id, Paths: []capacity.DiskJobPath{{Path: dir, Role: "local-qemu-guest-workdir", PeakBytes: 1 << 20}}})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, instanceDiskName), []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	a := &Adapter{}
	if err = a.stopAndClean(ctx, Instance{ID: id, Workdir: dir}, &QEMULease{Disk: disk}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("workdir was not removed: %v", err)
	}
	job, err := b.GetDiskJob(ctx, capacityOwnerID, disk.Reservation().ID)
	if err != nil || job.Status != "completed" || !job.CleanupVerified {
		t.Fatalf("disk status=%q cleanup=%t err=%v", job.Status, job.CleanupVerified, err)
	}
}

func TestCancelledHeartbeatPreservesGuestForNextManager(t *testing.T) {
	workdir := t.TempDir()
	marker := filepath.Join(workdir, "disk.qcow2")
	if err := os.WriteFile(marker, []byte("still owned"), 0600); err != nil {
		t.Fatal(err)
	}
	const id = "qemu-0123456789abcdef01234567"
	disk := &fakeDiskLease{}
	item := &adapterLease{capacity: &QEMULease{Disk: disk}, instance: Instance{ID: id, Workdir: workdir}}
	a := &Adapter{ready: true, leases: map[string]*adapterLease{id: item}}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	a.capacityLost(ctx, id, item, context.Canceled)
	a.capacityLost(t.Context(), id, &adapterLease{instance: item.instance, capacity: item.capacity}, context.DeadlineExceeded)
	if _, err := os.Stat(marker); err != nil || disk.releases != 0 || !a.ready {
		t.Fatalf("cancelled or superseded renewal cleaned transferred work: %v", err)
	}
	a.capacityLost(t.Context(), id, item, context.DeadlineExceeded)
	if _, err := os.Stat(workdir); !errors.Is(err, os.ErrNotExist) || disk.releases != 1 || a.ready || !errors.Is(a.readyErr, context.DeadlineExceeded) {
		t.Fatalf("lost claim was not stopped and released: %v", err)
	}
}

func TestFailedReleasePreservesMeasuredDirectory(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "disk.qcow2")
	if err := os.WriteFile(marker, []byte("guest"), 0600); err != nil {
		t.Fatal(err)
	}
	a := &Adapter{}
	if err := a.stopAndClean(t.Context(), Instance{Workdir: dir}, &QEMULease{Disk: &unavailableCompletion{}}); err == nil {
		t.Fatal("cleanup accepted without release acknowledgement")
	}
	remaining, err := os.ReadDir(dir)
	if err != nil || len(remaining) != 0 {
		t.Fatalf("reserved path missing or not empty on release failure: %v", err)
	}
}

type unavailableCompletion struct{ fakeDiskLease }

func (*unavailableCompletion) Release(context.Context) error { return errors.New("broker unavailable") }
