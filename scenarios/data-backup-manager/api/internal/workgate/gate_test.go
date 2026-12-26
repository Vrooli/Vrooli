package workgate

import (
	"context"
	"errors"
	"testing"

	"github.com/vrooli/api-core/lifecycle"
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
