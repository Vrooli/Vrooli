package restores_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"data-backup-manager/internal/makeway"
	"data-backup-manager/internal/restores"
	restoresmocks "data-backup-manager/internal/restores/mocks"
	"data-backup-manager/internal/sources"
	sourcesmocks "data-backup-manager/internal/sources/mocks"
	"data-backup-manager/internal/testutil/mocks"
	"data-backup-manager/internal/workgate"

	"github.com/vrooli/api-core/scheduletest"
)

type pretendKopia struct {
	*mocks.StuckKopia
	t     *testing.T
	sizes sizes
	// server is the lifetime of the server the service runs in.
	server context.Context
	disks  *makeway.Disks
	work   *workgate.Gate
}

// sizes are the bytes of each snapshot. One that is missing is unknown.
type sizes map[string]int64

func (s sizes) SnapshotBytes(_ context.Context, _, snapshotID string) (int64, error) {
	return s[snapshotID], nil
}

func newPretendKopia(t *testing.T) pretendKopia {
	return pretendKopia{StuckKopia: mocks.NewStuckKopia(), t: t, sizes: sizes{}}
}

func (k pretendKopia) service(patience restores.Patience) (restores.Service, string) {
	k.t.Helper()
	svc, scratch, _, _ := k.wired(patience)
	return svc, scratch
}

func (k pretendKopia) wired(patience restores.Patience) (restores.Service, string, restores.Repository, *scheduletest.FakeClock) {
	k.t.Helper()
	scratch := filepath.Join(k.t.TempDir(), "scratch")
	clock := scheduletest.New(time.Time{})
	lookup := map[string]restores.DestinationForRestore{"usb": {ID: "usb", Name: "elements"}, "nas": {ID: "nas", Name: "shelf"},
		"usb-second": {ID: "usb-second", Name: "private", Disk: "destination:usb"}}
	repo := restores.NewSQLiteRepository(newRestoresDB(k.t), clock)
	svc := restores.NewService(restores.Deps{
		Repo:         repo,
		Targets:      &restoresmocks.FakeTargetLookup{Targets: map[string]restores.TargetForRestore{"t1": {ID: "t1", Kind: sources.KindFilesystem, Locator: "loc"}}},
		Destinations: &restoresmocks.FakeDestinationLookup{Destinations: lookup},
		Engine:       k.StuckKopia,
		Sources:      sources.NewRegistry(&sourcesmocks.FakeCapturer{SourceKind: sources.KindFilesystem}),
		Clock:        clock, Workers: 4, Patience: patience, Sizes: k.sizes, BaseContext: k.server, Disks: k.disks, Work: k.work, VerifyScratchRoot: scratch, ScratchRoot: k.t.TempDir(),
	})
	k.t.Cleanup(func() { _ = svc.Shutdown(context.Background()) })
	return svc, scratch, repo, clock
}

func (k pretendKopia) eventually(what string, ok func() bool) {
	k.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			k.t.Fatalf("never happened: %s", what)
		}
	}
}

func (k pretendKopia) verify(svc restores.Service, destination, snapshot string) string {
	k.t.Helper()
	r, err := svc.VerifyTarget(k.t.Context(), "t1", destination, snapshot)
	if err != nil {
		k.t.Fatal(err)
	}
	return r.ID
}

func isEmpty(dir string) bool {
	left, err := os.ReadDir(dir)
	return err == nil && len(left) == 0
}

func TestCancelledVerificationIsGoneWhenTheCallReturns(t *testing.T) {
	k := newPretendKopia(t)
	svc, scratch := k.service(restores.Patience{})
	id := k.verify(svc, "usb", "snap")
	k.eventually("kopia starts", func() bool { return k.Runs("snap") })

	got, err := svc.CancelVerify(t.Context(), id, "nobody waits for it")
	if err != nil {
		t.Fatal(err)
	}
	if k.Runs("snap") {
		t.Fatal("kopia still writes")
	}
	if !isEmpty(scratch) {
		t.Fatal("the scratch folder is still there")
	}
	if got.Status != restores.RestoreFailed || got.CancelRequestedAt.IsZero() || got.CancelReason != "nobody waits for it" ||
		!strings.Contains(got.Error, "nobody waits for it") || !got.LastVerifiedAt.IsZero() {
		t.Fatalf("record = %+v", got)
	}
	again, err := svc.CancelVerify(t.Context(), id, "asked twice")
	if err != nil || again.CancelReason != "nobody waits for it" {
		t.Fatalf("a second request = %+v, %v; want the first one's result", again, err)
	}
}

func TestVerificationEndsAtItsOwnLimit(t *testing.T) {
	k := newPretendKopia(t)
	svc, scratch := k.service(restores.Patience{Longest: 300 * time.Millisecond})
	id := k.verify(svc, "usb", "snap")
	var got restores.Restore
	k.eventually("the verification ends", func() bool {
		got, _ = svc.GetRestore(t.Context(), id)
		return got.Status == restores.RestoreFailed
	})
	if got.CutOff != restores.CutOffTimeLimit || !strings.Contains(got.Error, "says nothing about whether the backup is good") {
		t.Fatalf("record = %+v; want it cut off, and nothing said about the backup", got)
	}
	if k.Runs("snap") || !isEmpty(scratch) {
		t.Fatalf("error %q, kopia runs %t, scratch empty %t", got.Error, k.Runs("snap"), isEmpty(scratch))
	}
}

func reading(t *testing.T, svc restores.Service, destination string) bool {
	t.Helper()
	busy, err := svc.Reading(t.Context(), destination)
	if err != nil {
		t.Fatal(err)
	}
	return busy
}

func TestOneVerificationPerDisk(t *testing.T) {
	k := newPretendKopia(t)
	svc, _ := k.service(restores.Patience{})
	first := k.verify(svc, "usb", "first")
	k.eventually("the first starts", func() bool { return k.Runs("first") })
	second, third := k.verify(svc, "usb-second", "second"), k.verify(svc, "usb", "third")
	k.verify(svc, "nas", "elsewhere")
	k.eventually("another disk is not held up", func() bool { return k.Runs("elsewhere") })
	if _, err := svc.RestoreTarget(t.Context(), "t1", "usb", "wanted", filepath.Join(t.TempDir(), "to")); err != nil {
		t.Fatal(err)
	}
	k.eventually("a restore a person asked for starts at once", func() bool { return k.Runs("wanted") })
	if k.Runs("second") || k.Runs("third") {
		t.Fatal("two verifications read from one disk")
	}

	// One that waits ends at once, although the first still runs.
	got, err := svc.CancelVerify(t.Context(), second, "not needed")
	if err != nil || got.Status != restores.RestoreFailed || !k.Runs("first") {
		t.Fatalf("cancel a waiting one = %+v, %v; the first runs: %t", got, err, k.Runs("first"))
	}
	if _, err := svc.CancelVerify(t.Context(), first, "make room"); err != nil {
		t.Fatal(err)
	}
	if !reading(t, svc, "usb") || !reading(t, svc, "usb-second") || k.Runs("third") {
		t.Fatal("the person's restore no longer counts as reading there")
	}
	if got, _ := svc.GetRestore(t.Context(), third); got.Status != restores.RestoreRequested {
		t.Fatalf("the third = %s, want it to wait for the person's restore", got.Status)
	}
}

func TestTheNextVerificationStartsWhenTheDiskIsFree(t *testing.T) {
	k := newPretendKopia(t)
	svc, _ := k.service(restores.Patience{})
	first := k.verify(svc, "usb", "first")
	k.eventually("the first starts", func() bool { return k.Runs("first") })
	second := k.verify(svc, "usb", "second")
	if _, err := svc.CancelVerify(t.Context(), first, "make room"); err != nil {
		t.Fatal(err)
	}
	k.eventually("the second starts", func() bool { return k.Runs("second") })
	if _, err := svc.CancelVerify(t.Context(), second, "done"); err != nil {
		t.Fatal(err)
	}
	k.eventually("nothing reads there", func() bool { return !reading(t, svc, "usb") })
}
