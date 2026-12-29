package destinations_test

import (
	"context"
	"errors"
	"io"
	"log"
	"slices"
	"strings"
	"testing"
	"time"

	"data-backup-manager/internal/destinationreadiness"
	"data-backup-manager/internal/destinations"
	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/makeway"
	"data-backup-manager/internal/workgate"
)

func TestStoresAreMeasuredOnceADayWhenNothingUsesTheirDisk(t *testing.T) {
	d := newDrive(t, 0)
	d.measures(700, nil)
	why, unknown := "a backup is due there", error(nil)
	upkeep := func() *destinations.Upkeep {
		return &destinations.Upkeep{
			Destinations: d, Disks: makeway.New(), Work: &workgate.Gate{}, Logger: log.New(io.Discard, "", 0),
			InUse: func(context.Context, string) (string, error) { return why, unknown },
		}
	}
	upkeep().Round(t.Context())
	why, unknown = "", errors.New("history is unavailable")
	upkeep().Round(t.Context())
	if d.asked("RepoStats") != 0 {
		t.Fatal("measured beside other work")
	}
	unknown = nil
	for range 3 {
		upkeep().Round(t.Context())
	}
	if last, known, _ := d.LastMeasurement(t.Context(), d.id); d.asked("RepoStats") != 1 || !known || last.SizeBytes != 700 {
		t.Fatalf("on record = %+v after %d measurements, want one", last, d.asked("RepoStats"))
	}
	if err := d.repo.SaveMeasurement(t.Context(), d.id, destinations.Measurement{SizeBytes: 700, MeasuredAt: time.Now().Add(-25 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	d.measures(0, errSlow)
	slow := upkeep()
	for range 3 {
		slow.Round(t.Context())
	}
	if d.asked("RepoStats") != 2 {
		t.Fatalf("a disk that was too slow was asked %d times at once", d.asked("RepoStats")-1)
	}
}

// A backup that comes first is no slow disk: the store is measured as soon as
// the disk is free, and nothing is said about its state.
func TestAMeasurementEndsForABackupAndIsRepeated(t *testing.T) {
	d := newDrive(t, 0)
	disks := makeway.New()
	upkeep := &destinations.Upkeep{
		Destinations: d, Disks: disks, Work: &workgate.Gate{}, Logger: log.New(io.Discard, "", 0),
		InUse: func(context.Context, string) (string, error) { return "", nil },
	}
	d.eng.RepoStatsFn = func(ctx context.Context, _ string) (engine.RepoStats, error) {
		dest, err := d.repo.GetByID(ctx, d.id)
		if err != nil {
			return engine.RepoStats{}, err
		}
		defer disks.Backup(destinationreadiness.DiskKey(dest.DeviceIdentity, dest.ID))()
		<-ctx.Done()
		return engine.RepoStats{}, errors.New("resource-kopia: signal: killed")
	}
	upkeep.Round(t.Context())
	if last, known, _ := d.LastMeasurement(t.Context(), d.id); known {
		t.Fatalf("on record = %+v", last)
	}
	d.measures(700, nil)
	upkeep.Round(t.Context())
	if last, _, _ := d.LastMeasurement(t.Context(), d.id); last.SizeBytes != 700 {
		t.Fatalf("on record = %+v", last)
	}
}

func quiet(d *drive, disks *makeway.Disks) *destinations.Upkeep {
	return &destinations.Upkeep{
		Destinations: d, Disks: disks, Work: &workgate.Gate{}, Logger: log.New(io.Discard, "", 0), Cleans: true,
		InUse: func(context.Context, string) (string, error) { return "", nil },
	}
}

func (d *drive) lastCleaned(ago time.Duration, owner string) {
	d.eng.RepoMaintenanceFn = func(context.Context, string) (engine.Maintenance, error) {
		known := engine.Maintenance{Owner: owner}
		if ago > 0 {
			known.LastFull = time.Now().Add(-ago)
		}
		return known, nil
	}
}

// Nobody cleaned three stores up for weeks, until opening one took half an
// hour. The first time deletes a lot, so that is a person's to start.
func TestAStoreIsCleanedUpDailyOnceSomebodyHasBegun(t *testing.T) {
	d := newDrive(t, 0)
	upkeep := quiet(d, makeway.New())
	d.lastCleaned(0, "root@here")
	upkeep.Round(t.Context())
	last, err := d.LastMaintenance(t.Context(), d.id)
	if err != nil || d.asked("RepoMaintain") != 0 || !strings.Contains(last.Held, "never cleaned up") || !strings.Contains(last.Held, "root@here") {
		t.Fatalf("a first cleaning: started %d times, says %q, %v", d.asked("RepoMaintain"), last.Held, err)
	}

	d = newDrive(t, 0)
	upkeep = quiet(d, makeway.New())
	d.lastCleaned(30*time.Hour, "me@here")
	for range 3 {
		upkeep.Round(t.Context())
	}
	last, err = d.LastMaintenance(t.Context(), d.id)
	if err != nil || d.asked("RepoMaintain") != 1 || last.Held != "" || time.Since(last.DoneAt) > time.Minute {
		t.Fatalf("cleaned %d times, on record %+v, %v", d.asked("RepoMaintain"), last, err)
	}
	cleaned, measured := slices.Index(d.eng.Calls, "RepoMaintain(usb)"), slices.Index(d.eng.Calls, "RepoStats(usb)")
	if cleaned < 0 || measured < cleaned {
		t.Fatalf("not measured after it was cleaned: %v", d.eng.Calls)
	}

	d = newDrive(t, 0)
	d.lastCleaned(time.Hour, "me@here") // Kopia did it at the end of a backup.
	quiet(d, makeway.New()).Round(t.Context())
	if d.asked("RepoMaintain") != 0 {
		t.Fatal("cleaned twice a day")
	}
}

func TestNothingIsCleanedUpBeforeItIsAllowed(t *testing.T) {
	d := newDrive(t, 0)
	d.lastCleaned(30*time.Hour, "me@here")
	upkeep := quiet(d, makeway.New())
	upkeep.Cleans = false
	upkeep.Round(t.Context())
	if d.asked("RepoMaintain") != 0 || d.asked("RepoMaintenance") != 0 || d.asked("RepoStats") != 1 {
		t.Fatalf("engine calls = %v, want only a measurement", d.eng.Calls)
	}
}

func TestNothingIsDeletedFromADamagedStore(t *testing.T) {
	d := newDrive(t, 0)
	d.lastCleaned(30*time.Hour, "me@here")
	if err := d.repo.SaveMeasurement(t.Context(), d.id, destinations.Measurement{Damage: "a pack can't be read", DamageAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	quiet(d, makeway.New()).Round(t.Context())
	if last, err := d.LastMaintenance(t.Context(), d.id); err != nil || d.asked("RepoMaintain") != 0 || last.Held == "" {
		t.Fatalf("on record %+v, %v", last, err)
	}
}

func TestAStoreThatRefusesToBeCleanedUpSaysSo(t *testing.T) {
	d := newDrive(t, 0)
	d.lastCleaned(30*time.Hour, "root@here")
	d.eng.RepoMaintainFn = func(context.Context, string) error {
		return errors.New("maintenance must be run by designated user: root@here")
	}
	upkeep := quiet(d, makeway.New())
	upkeep.Round(t.Context())
	upkeep.Round(t.Context())
	if last, err := d.LastMaintenance(t.Context(), d.id); err != nil || d.asked("RepoMaintain") != 1 || !strings.Contains(last.Held, "root@here") {
		t.Fatalf("asked %d times, on record %+v, %v", d.asked("RepoMaintain"), last, err)
	}
}

// Tests of backups wait for upkeep, but not for one that backups always end.
func TestUpkeepGoesBeforeTestsUntilItKeepsBeingInterrupted(t *testing.T) {
	d := newDrive(t, 0)
	disks := makeway.New()
	upkeep := quiet(d, disks)
	d.measures(700, nil)
	d.lastCleaned(30*time.Hour, "me@here")
	at, err := d.repo.GetByID(t.Context(), d.id)
	if err != nil {
		t.Fatal(err)
	}
	claims := func() string {
		why, err := upkeep.Claims(t.Context(), at)
		if err != nil {
			t.Fatal(err)
		}
		return why
	}
	d.eng.RepoMaintainFn = func(ctx context.Context, _ string) error {
		if claims() == "" {
			t.Error("a test may read beside it")
		}
		defer disks.Backup(destinationreadiness.DiskKey(at.DeviceIdentity, at.ID))()
		<-ctx.Done()
		return errors.New("resource-kopia: signal: killed")
	}
	for i := range 3 {
		if claims() == "" {
			t.Fatalf("after %d interruptions a test goes first", i)
		}
		upkeep.Round(t.Context())
	}
	if why := claims(); why != "" || d.asked("RepoMaintain") != 3 {
		t.Fatalf("tests wait although %d attempts were ended: %q", d.asked("RepoMaintain"), why)
	}
	if last, err := d.LastMaintenance(t.Context(), d.id); err != nil || last.Held != "" {
		t.Fatalf("giving way is on record as a problem: %+v, %v", last, err)
	}
}
