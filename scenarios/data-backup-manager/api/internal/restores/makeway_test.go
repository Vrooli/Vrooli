package restores_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"data-backup-manager/internal/makeway"
	"data-backup-manager/internal/restores"
	"data-backup-manager/internal/workgate"

	"github.com/vrooli/api-core/lifecycle"
)

func filesUnder(t *testing.T, dir string) (n int) {
	t.Helper()
	parts, err := filepath.Glob(filepath.Join(dir, "*", "*", "part-*"))
	if err != nil {
		t.Fatal(err)
	}
	return len(parts)
}

func (k pretendKopia) ended(svc restores.Service, id string) (got restores.Restore) {
	k.t.Helper()
	k.eventually("the verification ends", func() bool {
		got, _ = svc.GetRestore(k.t.Context(), id)
		return got.Status == restores.RestoreFailed
	})
	return got
}

// A verification says at once that it is over. Its files can take hours to
// remove, which waits for the backup as well.
func TestAVerificationEndsForABackup(t *testing.T) {
	k := newPretendKopia(t)
	k.disks = makeway.New()
	svc, scratch := k.service(restores.Patience{})
	id := k.verify(svc, "usb", "snap")
	k.eventually("kopia reads", func() bool { return filesUnder(t, scratch) > 3 })

	release := k.disks.Backup("destination:usb")
	got := k.ended(svc, id)
	if got.CutOff != restores.CutOffGaveWay || got.Error != "The test was stopped because a backup needed the drive. That says nothing about whether the backup is good." {
		t.Fatalf("record = %+v", got)
	}
	to := filepath.Join(t.TempDir(), "to")
	if _, err := svc.RestoreTarget(t.Context(), "t1", "nas", "wanted", to); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if k.Runs("snap") || filesUnder(t, scratch) == 0 || !reading(t, svc, "usb") {
		t.Fatal("during the backup nothing reads, and nothing is removed yet")
	}
	release()
	k.eventually("its files are removed after the backup", func() bool { return isEmpty(scratch) && !reading(t, svc, "usb") })
}

// A test reads for hours and is repeated by itself, so a restart ends it.
func TestARestartEndsAVerification(t *testing.T) {
	k := newPretendKopia(t)
	k.disks = makeway.New()
	k.work = &workgate.Gate{Pause: k.disks.Pause}
	svc, scratch := k.service(restores.Patience{})
	id := k.verify(svc, "usb", "snap")
	k.eventually("kopia reads", func() bool { return filesUnder(t, scratch) > 3 })

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	nothing := func(context.Context) error { return nil }
	if err := k.work.Hooks(lifecycle.Hooks{Quiesce: nothing, Resume: nothing}).Quiesce(ctx); err != nil {
		t.Fatalf("the restart waits: %v", err)
	}
	got := k.ended(svc, id)
	if got.CutOff != restores.CutOffInterrupted || got.Error != "The test was interrupted because Data Backup Manager was restarted. That says nothing about whether the backup is good." {
		t.Fatalf("record = %+v", got)
	}
}

// Removing a large copy between backups can take a day. A restart asks for all
// work to end first, and must not wait for that.
func TestRemovingWhatATestLeftHoldsUpNoRestart(t *testing.T) {
	k := newPretendKopia(t)
	k.disks, k.work = makeway.New(), &workgate.Gate{}
	svc, scratch := k.service(restores.Patience{})
	id := k.verify(svc, "usb", "snap")
	k.eventually("kopia reads", func() bool { return filesUnder(t, scratch) > 3 })
	release := k.disks.Backup("destination:usb")
	defer release()
	k.ended(svc, id)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	hooks := k.work.Hooks(lifecycle.Hooks{Quiesce: func(context.Context) error { return nil }, Resume: func(context.Context) error { return nil }})
	if err := hooks.Quiesce(ctx); err != nil || filesUnder(t, scratch) == 0 {
		t.Fatalf("the restart waits: %v (%d files left)", err, filesUnder(t, scratch))
	}
	release()
	k.eventually("its files are removed after the backup", func() bool { return isEmpty(scratch) })
}

// A server that stops leaves the rest to the next one.
func TestRemovingWhatATestLeftEndsWithTheServer(t *testing.T) {
	k := newPretendKopia(t)
	server, stop := context.WithCancel(t.Context())
	k.disks, k.server = makeway.New(), server
	svc, scratch := k.service(restores.Patience{})
	id := k.verify(svc, "usb", "snap")
	k.eventually("kopia reads", func() bool { return filesUnder(t, scratch) > 3 })
	release := k.disks.Backup("destination:usb")
	defer release()
	k.ended(svc, id)
	stop()
	k.eventually("the removal ends", func() bool { return !reading(t, svc, "usb") })
	release()
	if filesUnder(t, scratch) == 0 {
		t.Fatal("it went on after the server had stopped")
	}
}

func TestARestoreAPersonAskedForMakesWayForNothing(t *testing.T) {
	k := newPretendKopia(t)
	k.disks = makeway.New()
	svc, _ := k.service(restores.Patience{})
	defer k.disks.Backup("destination:usb")()
	if _, err := svc.RestoreTarget(t.Context(), "t1", "usb", "wanted", filepath.Join(t.TempDir(), "to")); err != nil {
		t.Fatal(err)
	}
	k.eventually("it starts during the backup", func() bool { return k.Runs("wanted") })
	defer k.disks.Backup("destination:usb")()
	time.Sleep(50 * time.Millisecond)
	if !k.Runs("wanted") {
		t.Fatal("a backup ended it")
	}
}

// However many verifications wait, backups pass all of them.
func TestABackupPassesAWholeLineOfVerifications(t *testing.T) {
	k := newPretendKopia(t)
	k.disks = makeway.New()
	svc, _ := k.service(restores.Patience{})
	snapshots := []string{"a", "b", "c", "d", "e"}
	ids := map[string]string{}
	for _, snapshot := range snapshots {
		ids[snapshot] = k.verify(svc, "usb", snapshot)
	}
	running := func() (all string) {
		for _, snapshot := range snapshots {
			if k.Runs(snapshot) {
				all += snapshot
			}
		}
		return all
	}
	k.eventually("the first reads", func() bool { return running() == "a" })
	release := k.disks.Backup("destination:usb")
	k.ended(svc, ids["a"])
	if _, err := svc.CancelVerify(t.Context(), ids["b"], "not wanted any more"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if now := running(); now != "" {
		t.Fatalf("%q reads during the backup", now)
	}
	for _, snapshot := range snapshots[2:] {
		if got, err := svc.GetRestore(t.Context(), ids[snapshot]); err != nil || got.Status != restores.RestoreRequested {
			t.Fatalf("%s = %+v, %v; want it still waiting", snapshot, got, err)
		}
	}
	release()
	k.eventually("the next reads after the backup", func() bool { return running() == "c" })
}

func TestACopyThatNeverFitsBetweenBackupsSaysSo(t *testing.T) {
	k := newPretendKopia(t)
	k.disks = makeway.New()
	k.sizes["snap"] = 3 * gigabyte
	svc, _ := k.service(restores.Patience{})
	try := func(target string) restores.Restore {
		t.Helper()
		id := k.verify(svc, "usb", target)
		k.eventually("kopia reads", func() bool { return k.Runs(target) })
		k.disks.Backup("destination:usb")()
		return k.ended(svc, id)
	}
	for i := 1; i < 3; i++ {
		if got := try("snap"); got.CutOff != restores.CutOffGaveWay {
			t.Fatalf("try %d = %+v", i, got)
		}
	}
	for i := 3; i < 5; i++ { // It stays so until one test gets through.
		if got := try("snap"); got.CutOff != restores.CutOffNoRoom || !strings.HasPrefix(got.Error, "This copy, 3 GB, is too big to be tested between backups: the last ") {
			t.Fatalf("try %d = %+v", i, got)
		}
	}
}

// Everything was read and found good. A backup that begins while the files are
// removed changes nothing about that.
func TestABackupAfterTheLastReadTakesNoResultAway(t *testing.T) {
	disks := makeway.New()
	svc, _, _ := buildRestoreService(t, func(d *restores.Deps) {
		d.Disks = disks
		d.RemoveAll = func(string, func() error) error {
			disks.Backup("destination:dst-1")()
			return nil
		}
	})
	got, err := svc.VerifyTarget(t.Context(), "tgt-filesystem", "dst-1", "snap")
	if err != nil || got.Status != restores.RestoreVerified {
		t.Fatalf("record = %+v, %v", got, err)
	}
}
