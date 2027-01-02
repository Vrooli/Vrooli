package makeway

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestBackgroundWorkEndsForABackupOnItsDiskOnly(t *testing.T) {
	disks := New()
	same, endSame := disks.Background(t.Context(), "usb")
	other, endOther := disks.Background(t.Context(), "nas")
	defer endSame()
	defer endOther()

	first := disks.Backup("usb", "usb")
	if !GaveWay(same) || other.Err() != nil || !disks.InBackup("usb") || disks.InBackup("nas") {
		t.Fatalf("same disk: %v, other disk: %v", context.Cause(same), context.Cause(other))
	}
	second := disks.Backup("usb")
	first()
	first()
	late, endLate := disks.Background(t.Context(), "usb")
	defer endLate()
	if !GaveWay(late) {
		t.Fatal("work began while the second backup still ran")
	}
	second()
	after, endAfter := disks.Background(t.Context(), "usb")
	defer endAfter()
	if after.Err() != nil || disks.InBackup("usb") {
		t.Fatalf("after the backups: %v", after.Err())
	}
}

func TestBackgroundWorkEndsForARestartOnEveryDisk(t *testing.T) {
	disks := New()
	usb, endUSB := disks.Background(t.Context(), "usb")
	nas, endNAS := disks.Background(t.Context(), "nas")
	defer endUSB()
	defer endNAS()

	resume := disks.Pause()
	late, endLate := disks.Background(t.Context(), "usb")
	defer endLate()
	if !GaveWay(usb) || !GaveWay(nas) || !GaveWay(late) || disks.InBackup("usb") {
		t.Fatalf("usb: %v, nas: %v, late: %v", context.Cause(usb), context.Cause(nas), context.Cause(late))
	}
	resume()
	resume()
	after, endAfter := disks.Background(t.Context(), "usb")
	defer endAfter()
	if after.Err() != nil {
		t.Fatalf("after a restart that was called off: %v", after.Err())
	}
}

func TestWorkThatIsOverDidNotGiveWay(t *testing.T) {
	disks := New()
	ctx, end := disks.Background(t.Context(), "usb")
	end()
	disks.Backup("usb")()
	if GaveWay(ctx) {
		t.Fatal("a backup ended work that was over")
	}
	if len(disks.disks) != 0 {
		t.Fatalf("remembers %d disks nobody uses", len(disks.disks))
	}
}

func TestWaitingEndsWithTheLastBackup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		disks := New()
		first, second := disks.Backup("usb"), disks.Backup("usb")
		short, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		if err := disks.Wait(short, "usb"); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Wait during a backup = %v", err)
		}
		time.AfterFunc(time.Hour, first)
		time.AfterFunc(3*time.Hour, second)
		began := time.Now()
		if err := disks.Wait(t.Context(), "usb"); err != nil || time.Since(began) != 3*time.Hour {
			t.Fatalf("Wait = %v after %s", err, time.Since(began))
		}
	})
}

func TestWithoutDisksNothingWaits(t *testing.T) {
	var none *Disks
	defer none.Backup("usb")()
	ctx, end := none.Background(t.Context(), "usb")
	defer end()
	if err := none.Wait(t.Context(), "usb"); err != nil || ctx.Err() != nil || none.InBackup("usb") {
		t.Fatalf("Wait = %v, work = %v", err, ctx.Err())
	}
}
