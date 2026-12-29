package restores_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"data-backup-manager/internal/restores"

	"github.com/vrooli/api-core/scheduletest"
)

const gigabyte = 1_000_000_000

// tested puts a finished verification of so many bytes on record.
func tested(t *testing.T, repo restores.Repository, clock *scheduletest.FakeClock, destination string, bytes int64, took time.Duration) {
	t.Helper()
	r, err := repo.CreateRestore(t.Context(), restores.Restore{TargetID: "t1", DestinationID: destination, SnapshotID: "old", Mode: restores.ModeVerify, Bytes: bytes})
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(5 * time.Hour) // It waited for its turn, which is no part of its speed.
	if err := repo.UpdateRestoreStatus(t.Context(), r.ID, restores.EventStartVerify); err != nil {
		t.Fatal(err)
	}
	clock.Advance(took)
	if err := repo.FinishRestore(t.Context(), r.ID, restores.EventVerified, "sum", clock.Now(), clock.Now(), ""); err != nil {
		t.Fatal(err)
	}
}

func TestAVerificationGetsTheTimeItsCopyNeedsAtThatDestination(t *testing.T) {
	k := newPretendKopia(t)
	k.sizes["small"], k.sizes["large"], k.sizes["huge"] = 1000, 175*gigabyte, 900*gigabyte
	svc, _, repo, clock := k.wired(restores.Patience{})
	limitOf := func(destination, snapshot string) time.Duration {
		t.Helper()
		r, err := svc.VerifyTarget(t.Context(), "t1", destination, snapshot)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CancelVerify(t.Context(), r.ID, "only its limit is wanted"); err != nil {
			t.Fatal(err)
		}
		return r.Limit.Round(time.Minute)
	}
	const unmeasured = 7*time.Hour + 48*time.Minute
	if got := limitOf("usb", "large"); got != unmeasured {
		t.Fatalf("175 GB with nothing measured = %s, want %s", got, unmeasured)
	}
	if got := limitOf("usb", "small"); got != time.Hour {
		t.Fatalf("a small copy = %s, want an hour", got)
	}
	if got := limitOf("usb", "unknown"); got != 24*time.Hour {
		t.Fatalf("a copy of unknown size = %s, want the longest", got)
	}

	tested(t, repo, clock, "usb", 100*gigabyte, 50000*time.Second) // 2 MB/s, but four tests ago.
	tested(t, repo, clock, "usb", 100*gigabyte, 2500*time.Second)  // 40 MB/s
	tested(t, repo, clock, "usb", 100*gigabyte, 5000*time.Second)  // 20 MB/s
	tested(t, repo, clock, "usb", 100*gigabyte, 2500*time.Second)
	tested(t, repo, clock, "usb", 1000, 10*time.Second) // Too small to measure anything.
	tested(t, repo, clock, "nas", 100*gigabyte, 1000*time.Second)
	const at20 = 4*time.Hour + 9*time.Minute
	if got := limitOf("usb", "large"); got != at20 {
		t.Fatalf("175 GB at the slowest of the last three, 20 MB/s = %s, want %s", got, at20)
	}
}

func TestACopyTooBigToTestIsNotStartedAndSaysWhy(t *testing.T) {
	k := newPretendKopia(t)
	k.sizes["huge"] = 900 * gigabyte
	svc, _, repo, clock := k.wired(restores.Patience{})
	refusal := func() string {
		t.Helper()
		_, err := svc.VerifyTarget(t.Context(), "t1", "usb", "huge")
		var tooBig restores.ErrTooBigToTest
		if !errors.As(err, &tooBig) {
			t.Fatalf("err = %v, want the copy refused as too big", err)
		}
		return err.Error()
	}
	if got, want := refusal(), "Never tested, because reading back its 900 GB could take 38 hours, and a test may take at most 24 hours."; got != want {
		t.Fatalf("refusal = %q\nwant      %q", got, want)
	}
	if rows, err := repo.ListRestores(t.Context(), "", 10); err != nil || len(rows) != 0 || reading(t, svc, "usb") {
		t.Fatalf("records = %+v, %v; want nothing started", rows, err)
	}
	tested(t, repo, clock, "nas", 1000, time.Second)
	if got := refusal(); !strings.HasPrefix(got, "Never tested, because") {
		t.Fatalf("a test at another destination counts: %q", got)
	}
	tested(t, repo, clock, "usb", 1000, time.Second)
	if got := refusal(); !strings.HasPrefix(got, "Not tested since "+clock.Now().Format("2 January 2006")+", because") {
		t.Fatalf("refusal after an earlier test = %q", got)
	}
}

// The pretend kopia writes a byte every 5 ms and never ends.
func TestAVerificationThatGetsNowhereIsStopped(t *testing.T) {
	k := newPretendKopia(t)
	k.sizes["snap"] = 1000
	svc, scratch, _, _ := k.wired(restores.Patience{Window: 200 * time.Millisecond, Arrival: 500})
	id := k.verify(svc, "usb", "snap")
	var got restores.Restore
	k.eventually("the verification ends", func() bool {
		got, _ = svc.GetRestore(t.Context(), id)
		return got.Status == restores.RestoreFailed
	})
	if got.CutOff != restores.CutOffNoProgress || got.Error != "The test was stopped because less than 500 bytes was read in 200ms. That says nothing about whether the backup is good." {
		t.Fatalf("record = %+v", got)
	}
	if k.Runs("snap") || !isEmpty(scratch) {
		t.Fatal("kopia or its scratch folder is still there")
	}
}

func TestASlowVerificationThatGetsOnIsLeftAlone(t *testing.T) {
	for name, c := range map[string]struct {
		size    int64
		arrival int64
	}{
		"enough arrives":        {size: 1_000_000, arrival: 2},
		"only the rest is left": {size: 400, arrival: 500},
	} {
		t.Run(name, func(t *testing.T) {
			k := newPretendKopia(t)
			k.sizes["snap"] = c.size
			svc, _, _, _ := k.wired(restores.Patience{Window: 200 * time.Millisecond, Arrival: c.arrival})
			id := k.verify(svc, "usb", "snap")
			k.eventually("kopia starts", func() bool { return k.Runs("snap") })
			time.Sleep(700 * time.Millisecond)
			if got, err := svc.GetRestore(t.Context(), id); err != nil || got.Status != restores.RestoreVerifying {
				t.Fatalf("record = %+v, %v; want it still running", got, err)
			}
		})
	}
}

func TestAVerificationTheServerStopsIsNotAFailedCopy(t *testing.T) {
	k := newPretendKopia(t)
	ctx, stop := context.WithCancel(t.Context())
	k.server = ctx
	svc, _, _, _ := k.wired(restores.Patience{})
	id := k.verify(svc, "usb", "snap")
	k.eventually("kopia starts", func() bool { return k.Runs("snap") })
	stop()
	if err := svc.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err := svc.GetRestore(t.Context(), id)
	if err != nil || got.CutOff != restores.CutOffInterrupted || !strings.Contains(got.Error, "says nothing about whether the backup is good") {
		t.Fatalf("record = %+v, %v", got, err)
	}
}
