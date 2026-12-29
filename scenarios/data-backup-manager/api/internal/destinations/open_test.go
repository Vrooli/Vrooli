package destinations_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"data-backup-manager/internal/destinationreadiness"
	"data-backup-manager/internal/destinations"
	"data-backup-manager/internal/destinations/mocks"
	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/failures"
	"data-backup-manager/internal/sysmounts"
	enginemocks "data-backup-manager/internal/testutil/mocks"
)

var (
	errSlow    = errors.New("resource-kopia [repo]: signal: killed (context deadline exceeded)")
	errRefused = errors.New("Error: kopia CLI refresh was not admitted or did not complete")
	errKey     = errors.New("read repository passphrase: credential is not configured")
	errDamage  = errors.New("kopia: unable to read pack p12: input/output error")
)

// drive is a mounted drive with one registered store on it.
type drive struct {
	destinations.Service
	id     string
	marker string
	eng    *enginemocks.FakeKopiaEngine
	probe  *mutableDestinationProbe
	repo   *mocks.FakeRepository
}

func newDrive(t *testing.T, capBytes int64) *drive {
	t.Helper()
	mount := t.TempDir()
	d := destinations.Destination{
		ID: "dest-1", Name: "usb", BackendKind: destinations.BackendFilesystem, RelativePath: "backups",
		Location: filepath.Join(mount, "backups"), SecretRef: "ref", CapBytes: capBytes, CapPolicy: destinations.CapPolicyAlertBlock,
		DeviceIdentity: &destinationreadiness.DeviceIdentity{DevicePath: "/dev/usb1", Mountpoint: mount, Filesystem: "ext4", UUID: "usb-uuid", Serial: "usb-serial", TotalBytes: 2000},
	}
	d.RepositoryLocation = destinations.RepositoryPathFor(d.Location, d.Name)
	if err := os.MkdirAll(d.RepositoryLocation, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(d.RepositoryLocation, "kopia.repository.f")
	if err := os.WriteFile(marker, []byte(`{"uniqueID":"one"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	writer := &destinations.FSBundleWriter{}
	if err := writer.WriteMetadata(t.Context(), destinations.BundleMetadata{
		DestinationID: d.ID, Name: d.Name, Backend: string(d.BackendKind), BundleRoot: d.Location,
		RelativePath: d.RelativePath, RepositoryPath: d.RepositoryLocation, SecretRef: d.SecretRef,
	}); err != nil {
		t.Fatal(err)
	}
	repo := mocks.NewFakeRepository()
	if _, err := repo.Create(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	eng := &enginemocks.FakeKopiaEngine{}
	probe := &mutableDestinationProbe{inspection: destinationreadiness.Inspection{
		Identity: *d.DeviceIdentity, Mounted: true, LocationExists: true, LocationIsDirectory: true,
		FilesystemState: sysmounts.FilesystemStateClean, FreeBytes: 1000,
	}}
	return &drive{
		Service: destinations.NewService(repo, eng, writer, filepath.Join(t.TempDir(), "protected"), destinations.WithReadinessGate(probe), testVolumeLeaseOption()),
		id:      d.ID, marker: marker, eng: eng, probe: probe, repo: repo,
	}
}

func (d *drive) write(t *testing.T, result error) error {
	t.Helper()
	return d.WithResolvedDestinationForWrite(t.Context(), d.id, func(destinations.Destination) error { return result })
}

func (d *drive) measures(size int64, err error) {
	d.eng.RepoStatsFn = func(context.Context, string) (engine.RepoStats, error) {
		return engine.RepoStats{SizeBytes: size}, err
	}
}

// asked counts the looks into the store that the engine was asked for.
func (d *drive) asked(command string) (n int) {
	for _, call := range d.eng.Calls {
		if strings.HasPrefix(call, command+"(") {
			n++
		}
	}
	return n
}

// One opening takes a minute on a slow disk, and a run can write three hundred
// targets, each with its retention.
func TestAStoreIsOpenedOnceForManyWrites(t *testing.T) {
	d := newDrive(t, 0)
	if _, err := d.ProveStore(t.Context(), d.id); err != nil {
		t.Fatal(err)
	}
	for range 20 {
		if err := d.write(t, nil); err != nil {
			t.Fatal(err)
		}
	}
	if len(d.eng.Calls) != 2 || d.asked("RepoRebind") != 1 || d.asked("SnapshotList") != 1 {
		t.Fatalf("engine calls = %v, want one connection and one listing", d.eng.Calls)
	}
}

func TestAnEarlierOpeningDoesNotAnswerForAFailureOrAnotherStore(t *testing.T) {
	d := newDrive(t, 0)
	_ = d.write(t, errDamage)
	if err := d.write(t, nil); err != nil || d.asked("SnapshotList") != 2 {
		t.Fatalf("after a failed write: err=%v listings=%d", err, d.asked("SnapshotList"))
	}
	if err := os.WriteFile(d.marker, []byte(`{"uniqueID":"two"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := d.write(t, nil); err == nil {
		t.Fatal("written into another store in the same place")
	}
}

func TestTheDriveIsCheckedBeforeEveryWrite(t *testing.T) {
	d := newDrive(t, 0)
	if err := d.write(t, nil); err != nil {
		t.Fatal(err)
	}
	proven := d.probe.inspection
	for name, change := range map[string]func(*destinationreadiness.Inspection){
		"read-only":     func(i *destinationreadiness.Inspection) { i.ReadOnly = true },
		"another drive": func(i *destinationreadiness.Inspection) { i.Identity.UUID, i.Identity.Serial = "other", "other" },
		"unplugged":     func(i *destinationreadiness.Inspection) { i.Mounted = false },
	} {
		d.probe.inspection = proven
		change(&d.probe.inspection)
		if err := d.write(t, nil); err == nil {
			t.Errorf("%s: written", name)
		}
	}
}

func TestOnlyWhatCannotBeReadIsCalledDamage(t *testing.T) {
	for _, tc := range []struct {
		err    error
		damage bool
	}{{errSlow, false}, {errRefused, false}, {errKey, false}, {context.Canceled, false}, {errDamage, true}} {
		d := newDrive(t, 0)
		d.eng.SnapshotListFn = func(context.Context, string, string) ([]engine.Snapshot, error) { return nil, tc.err }
		_, err := d.ProveStore(t.Context(), d.id)
		if _, damage := errors.AsType[failures.StoreUnreadable](err); err == nil || damage != tc.damage {
			t.Errorf("listing fails with %q: %v", tc.err, err)
		}
		d.eng.SnapshotListFn = nil
		d.measures(0, tc.err)
		if _, err := d.MeasureUsage(t.Context(), d.id); err == nil {
			t.Errorf("measuring hid %q", tc.err)
		}
		if last, _, _ := d.LastMeasurement(t.Context(), d.id); (last.Damage != "") != tc.damage {
			t.Errorf("measuring fails with %q: damage on record = %q", tc.err, last.Damage)
		}
	}
}

// Nothing measures a store in front of a backup, so damage that only measuring
// finds has to stop the next backup from the record.
func TestDamageOnRecordStopsBackupsUntilItIsGone(t *testing.T) {
	d := newDrive(t, 0)
	d.measures(700, nil)
	measured(t, d, d.id)
	d.measures(0, errDamage)
	if _, err := d.MeasureUsage(t.Context(), d.id); err == nil {
		t.Fatal("damage was not reported")
	}
	for _, again := range []error{errDamage, errSlow} {
		d.measures(0, again)
		if _, err := d.ProveStore(t.Context(), d.id); failures.Classify(err).Code != failures.RepositoryInvalid {
			t.Fatalf("with %q now: %v", again, err)
		}
		if err := d.write(t, nil); err == nil {
			t.Fatal("written into a damaged store")
		}
	}
	if last, _, _ := d.LastMeasurement(t.Context(), d.id); last.SizeBytes != 700 || last.Damage == "" {
		t.Fatalf("on record = %+v, want the last good size and the damage", last)
	}
	d.measures(650, nil)
	if err := d.write(t, nil); err != nil {
		t.Fatalf("after the repair: %v", err)
	}
	if last, _, _ := d.LastMeasurement(t.Context(), d.id); last.SizeBytes != 650 || last.Damage != "" {
		t.Fatalf("on record = %+v", last)
	}
}

func TestUsageAnswersFromTheLastMeasurement(t *testing.T) {
	d := newDrive(t, 1000)
	if _, err := d.GetDestinationUsage(t.Context(), d.id); err == nil {
		t.Fatal("a store that was never measured has a size")
	}
	d.measures(950, nil)
	measured(t, d, d.id)
	d.measures(0, errSlow)
	_, _ = d.MeasureUsage(t.Context(), d.id)
	usage, err := d.GetDestinationUsage(t.Context(), d.id)
	if err != nil || usage.UsageBytes != 950 || usage.UsageState != destinations.UsageStateNear || usage.MeasuredAt.IsZero() {
		t.Fatalf("usage = %+v, %v", usage, err)
	}
	if d.asked("RepoStats") != 2 {
		t.Fatal("showing the usage read the store")
	}
}

func TestACapIsJudgedWithoutReadingTheStoreUntilItMayBeReached(t *testing.T) {
	for name, tc := range map[string]struct {
		capBytes, free int64
		last           destinations.Measurement
		now            int64
		nowErr         error
		blocked        bool
		measured       int
		// The run goes on, and says that nothing holds it to the cap.
		unchecked bool
	}{
		"the whole drive holds less":     {capBytes: 1200, free: 1000, nowErr: errSlow},
		"never measured":                 {capBytes: 900, free: 1000, nowErr: errSlow, unchecked: true},
		"small when last measured":       {capBytes: 900, free: 1000, last: destinations.Measurement{SizeBytes: 500, FreeBytes: 1000}, nowErr: errSlow},
		"grown since, and still small":   {capBytes: 900, free: 1000, last: destinations.Measurement{SizeBytes: 500, FreeBytes: 1500}, now: 600, measured: 1},
		"grown over the cap since":       {capBytes: 900, free: 1000, last: destinations.Measurement{SizeBytes: 500, FreeBytes: 1500}, now: 850, blocked: true, measured: 1},
		"maybe grown, but too slow":      {capBytes: 900, free: 1000, last: destinations.Measurement{SizeBytes: 500, FreeBytes: 1500}, nowErr: errSlow, measured: 1},
		"full, and pruned since":         {capBytes: 900, free: 1000, last: destinations.Measurement{SizeBytes: 900, FreeBytes: 1000}, now: 400, measured: 1},
		"full, and too slow to look now": {capBytes: 900, free: 1000, last: destinations.Measurement{SizeBytes: 900, FreeBytes: 1000}, nowErr: errSlow, blocked: true, measured: 1},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDrive(t, tc.capBytes)
			d.probe.inspection.FreeBytes = tc.free
			if tc.last.SizeBytes > 0 {
				tc.last.MeasuredAt = time.Now().Add(-48 * time.Hour)
				if err := d.repo.SaveMeasurement(t.Context(), d.id, tc.last); err != nil {
					t.Fatal(err)
				}
			}
			d.measures(tc.now, tc.nowErr)
			blocked, reason, err := d.WouldBlock(t.Context(), d.id, 100)
			if err != nil || blocked != tc.blocked || (blocked || tc.unchecked) != (reason != "") || d.asked("RepoStats") != tc.measured {
				t.Fatalf("blocked=%v (%s) err=%v after %d measurements", blocked, reason, err, d.asked("RepoStats"))
			}
		})
	}
}
