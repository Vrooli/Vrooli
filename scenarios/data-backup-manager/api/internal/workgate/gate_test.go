package workgate

import (
	"context"
	"errors"
	"testing"

	"github.com/vrooli/api-core/lifecycle"

	"data-backup-manager/internal/makeway"
)

func TestAbortBeforeQuiescenceReopensWithoutInterruptingWorker(t *testing.T) {
	ctx := context.Background()
	var gate Gate
	work, err := gate.Admit(ctx, "backup")
	if err != nil {
		t.Fatal(err)
	}
	worker := work.Start(ctx)
	monitorCalls := 0
	monitor := func(context.Context) error { monitorCalls++; return nil }
	hooks := gate.Hooks(lifecycle.Hooks{Quiesce: monitor, Resume: monitor})
	expired, cancel := context.WithCancel(ctx)
	cancel()
	if err := hooks.Quiesce(expired); !errors.Is(err, context.Canceled) {
		t.Fatalf("quiesce = %v", err)
	}
	if _, err := gate.Admit(ctx, "restore"); !errors.Is(err, ErrClosed) {
		t.Fatalf("unrelated admission while fenced = %v", err)
	}
	if err := hooks.Resume(ctx); err != nil {
		t.Fatal(err)
	}
	if monitorCalls != 0 || worker.Err() != nil {
		t.Fatalf("aborted quiescence touched monitors or worker: %d, %v", monitorCalls, worker.Err())
	}
	next, err := gate.Admit(ctx, "restore")
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := hooks.Snapshot(ctx)
	if err != nil || inventory.Remaining != 2 {
		t.Fatalf("resumed inventory = %+v, %v", inventory, err)
	}
	next.Abort()
	work.Done()
}

// Reading a store on a slow disk takes hours and is repeated by itself. A restart
// that waited for it would run out of time.
func TestARestartWaitsForBackupsButNotForReadingThatIsRepeated(t *testing.T) {
	disks := makeway.New()
	gate := Gate{Pause: disks.Pause}
	backup, err := gate.Admit(t.Context(), "backup")
	if err != nil {
		t.Fatal(err)
	}
	backingUp := backup.Start(t.Context())
	measurement, err := gate.Admit(t.Context(), "repository_upkeep")
	if err != nil {
		t.Fatal(err)
	}
	reading, end := disks.Background(measurement.Start(t.Context()), "usb")
	go func() {
		<-reading.Done()
		end()
		measurement.Done()
		if backingUp.Err() == nil {
			backup.Done()
		}
	}()

	nothing := func(context.Context) error { return nil }
	hooks := gate.Hooks(lifecycle.Hooks{Quiesce: nothing, Resume: nothing})
	if err := hooks.Quiesce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !makeway.GaveWay(reading) || backingUp.Err() != nil {
		t.Fatalf("measurement: %v, backup: %v", context.Cause(reading), backingUp.Err())
	}
	if err := hooks.Quiesce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := hooks.Resume(t.Context()); err != nil {
		t.Fatal(err)
	}
	again, end := disks.Background(t.Context(), "usb")
	defer end()
	if again.Err() != nil {
		t.Fatalf("after a restart that was called off: %v", again.Err())
	}
}
