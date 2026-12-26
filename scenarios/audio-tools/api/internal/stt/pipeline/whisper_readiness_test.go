package pipeline

import (
	"context"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
	"sync/atomic"
	"testing"
	"time"
)

func TestWhisperAdmissionSharesProbeAndRequiresCurrentWorker(t *testing.T) {
	var r whisperReadiness
	owner := activityedge.WhisperInferenceOwner{Generation: "a"}
	live := func() (activityedge.WhisperInferenceOwner, bool) { return owner, true }
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	probe := func(ctx context.Context) bool {
		if calls.Add(1) == 1 {
			close(started)
		}
		select {
		case <-release:
			return true
		case <-ctx.Done():
			return false
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	first := make(chan bool, 1)
	go func() { first <- r.check(ctx, owner, live, probe) }()
	<-started
	cancel()
	if <-first {
		t.Fatal("cancelled waiter admitted")
	}
	close(release)
	if !r.check(t.Context(), owner, live, probe) || !r.check(t.Context(), owner, live, probe) || calls.Load() != 1 {
		t.Fatalf("warm admission used %d probes", calls.Load())
	}
	other := owner
	other.Generation = "b"
	newWorker := func() (activityedge.WhisperInferenceOwner, bool) { return other, true }
	if r.check(t.Context(), other, newWorker, func(context.Context) bool { return false }) {
		t.Fatal("previous worker admitted a failed replacement")
	}
	if r.check(t.Context(), owner, newWorker, probe) {
		t.Fatal("accepted worker changed during probe")
	}
	if !r.check(t.Context(), other, newWorker, probe) {
		t.Fatal("fresh replacement denied")
	}
	r.Lock()
	r.expires = time.Now().Add(-time.Second)
	r.Unlock()
	if r.check(t.Context(), other, newWorker, func(context.Context) bool { return false }) {
		t.Fatal("expired success hid failed probe")
	}
}
