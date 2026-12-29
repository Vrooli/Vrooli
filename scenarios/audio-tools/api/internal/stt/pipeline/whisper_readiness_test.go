package pipeline

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/capacity/activityedge"
)

func TestWhisperAdmissionSharesProbeAndRequiresCurrentWorker(t *testing.T) {
	var r whisperReadiness
	owner := activityedge.WhisperInferenceOwner{Generation: "a"}
	live := func() (activityedge.WhisperInferenceOwner, bool) { return owner, true }
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	probe := func(ctx context.Context) whisperAvailability {
		if calls.Add(1) == 1 {
			close(started)
		}
		select {
		case <-release:
			return whisperReady
		case <-ctx.Done():
			return whisperUnavailable
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	first := make(chan bool, 1)
	go func() { first <- (r.check(ctx, owner, live, probe) == whisperReady) }()
	<-started
	cancel()
	if <-first {
		t.Fatal("cancelled waiter admitted")
	}
	close(release)
	if r.check(t.Context(), owner, live, probe) != whisperReady || r.check(t.Context(), owner, live, probe) != whisperReady || calls.Load() != 1 {
		t.Fatalf("warm admission used %d probes", calls.Load())
	}
	other := owner
	other.Generation = "b"
	newWorker := func() (activityedge.WhisperInferenceOwner, bool) { return other, true }
	if r.check(t.Context(), other, newWorker, func(context.Context) whisperAvailability { return whisperUnavailable }) != whisperUnavailable {
		t.Fatal("previous worker admitted a failed replacement")
	}
	if r.check(t.Context(), owner, newWorker, probe) != whisperUnavailable {
		t.Fatal("accepted worker changed during probe")
	}
	if r.check(t.Context(), other, newWorker, func(context.Context) whisperAvailability { return whisperRetryLater }) != whisperRetryLater {
		t.Fatal("busy worker triggered restart instead of waiting")
	}
	if r.check(t.Context(), other, newWorker, probe) != whisperReady {
		t.Fatal("fresh replacement denied")
	}
	r.Lock()
	r.expires = time.Now().Add(-time.Second)
	r.Unlock()
	if r.check(t.Context(), other, newWorker, func(context.Context) whisperAvailability { return whisperUnavailable }) != whisperUnavailable {
		t.Fatal("expired success hid failed probe")
	}
}

func TestOutstandingProbeCannotReadmitAfterWhisperLoss(t *testing.T) {
	var cache whisperReadiness
	owner := activityedge.WhisperInferenceOwner{Generation: "a"}
	live := func() (activityedge.WhisperInferenceOwner, bool) { return owner, true }
	result := cache.check(t.Context(), owner, live, func(context.Context) whisperAvailability {
		cache.invalidate()
		return whisperReady
	})
	if result != whisperUnavailable {
		t.Fatal("stale probe admitted after loss")
	}
	if cache.check(t.Context(), owner, live, func(context.Context) whisperAvailability {
		return whisperRetryLater
	}) != whisperRetryLater {
		t.Fatal("stale probe remained cached")
	}
}
