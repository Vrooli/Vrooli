package livechange

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestWaitForChangeDefaultsAndImmediateReads(t *testing.T) {
	if WaitTimeout != 8*time.Second || WaitInterval != 400*time.Millisecond {
		t.Fatalf("wait defaults = %v/%v, want 8s/400ms", WaitTimeout, WaitInterval)
	}
	for _, after := range []string{"", "different"} {
		var calls atomic.Int32
		result, err := WaitForChange(context.Background(), after, func(context.Context) (string, error) {
			calls.Add(1)
			return "current", nil
		}, WaitOptions{})
		if err != nil {
			t.Fatalf("WaitForChange(%q): %v", after, err)
		}
		if result.Cursor != "current" || !result.Changed || result.TimedOut {
			t.Fatalf("WaitForChange(%q) = %+v", after, result)
		}
		if calls.Load() != 1 {
			t.Fatalf("WaitForChange(%q) calls = %d, want 1", after, calls.Load())
		}
	}
}

func TestWaitForChangeHoldsSequentiallyAndWakesOnChange(t *testing.T) {
	var calls atomic.Int32
	var active atomic.Int32
	var overlapped atomic.Bool
	read := func(context.Context) (string, error) {
		if active.Add(1) != 1 {
			overlapped.Store(true)
		}
		defer active.Add(-1)
		if calls.Add(1) == 1 {
			return "old", nil
		}
		return "new", nil
	}
	result, err := WaitForChange(context.Background(), "old", read, WaitOptions{Timeout: time.Second, Interval: 5 * time.Millisecond})
	if err != nil {
		t.Fatalf("WaitForChange: %v", err)
	}
	if result.Cursor != "new" || !result.Changed || result.TimedOut {
		t.Fatalf("result = %+v", result)
	}
	if overlapped.Load() {
		t.Fatal("wait reads overlapped")
	}
}

func TestWaitForChangeTimeoutReturnsSameAndSwallowsTimeoutReadError(t *testing.T) {
	var calls atomic.Int32
	start := time.Now()
	result, err := WaitForChange(context.Background(), "same", func(ctx context.Context) (string, error) {
		if calls.Add(1) == 1 {
			return "same", nil
		}
		<-ctx.Done()
		return "", ctx.Err()
	}, WaitOptions{Timeout: 30 * time.Millisecond, Interval: 5 * time.Millisecond})
	if err != nil {
		t.Fatalf("WaitForChange: %v", err)
	}
	if result.Cursor != "same" || result.Changed || !result.TimedOut {
		t.Fatalf("result = %+v", result)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("timeout wait took %v", elapsed)
	}
	if calls.Load() < 2 {
		t.Fatalf("calls = %d, want polling", calls.Load())
	}
}

func TestWaitForChangePreservesReadAndParentErrors(t *testing.T) {
	readErr := errors.New("read failed")
	if _, err := WaitForChange(context.Background(), "same", func(context.Context) (string, error) {
		return "", readErr
	}, WaitOptions{Timeout: 20 * time.Millisecond, Interval: 5 * time.Millisecond}); !errors.Is(err, readErr) {
		t.Fatalf("read error = %v, want %v", err, readErr)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := WaitForChange(ctx, "same", func(context.Context) (string, error) {
			return "same", nil
		}, WaitOptions{Timeout: time.Second, Interval: 5 * time.Millisecond})
		done <- err
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled error = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("WaitForChange did not stop on cancellation")
	}
}
