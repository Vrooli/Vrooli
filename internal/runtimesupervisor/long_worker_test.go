package runtimesupervisor

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// A long worker that keeps failing is retried, logged once per distinct
// failure, and stops promptly when the supervisor does.
func TestLongWorkerRetriesAndLogsAFailureOnce(t *testing.T) {
	previous := longWorkerRetry
	longWorkerRetry = 5 * time.Millisecond
	t.Cleanup(func() { longWorkerRetry = previous })

	logs := &lockedBuffer{}
	svc := New(Config{Stderr: logs})
	var calls atomic.Int32
	stop := svc.startLongWorker(context.Background(), "deferred work", func(context.Context) error {
		calls.Add(1)
		return errors.New("capacity ledger unavailable")
	})
	deadline := time.Now().Add(5 * time.Second)
	for calls.Load() < 5 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	stop()
	if calls.Load() < 5 {
		t.Fatalf("worker ran %d times, want it retried", calls.Load())
	}
	if n := strings.Count(logs.String(), "capacity ledger unavailable"); n != 1 {
		t.Fatalf("failure logged %d times, want once:\n%s", n, logs.String())
	}
}

// A long worker runs under its own context with no per-call deadline, and
// stopping the supervisor cancels it.
func TestLongWorkerHasNoDeadlineAndStopsWithTheSupervisor(t *testing.T) {
	svc := New(Config{Stderr: &lockedBuffer{}})
	started := make(chan bool, 1)
	stopped := make(chan struct{})
	stop := svc.startLongWorker(context.Background(), "deferred work", func(ctx context.Context) error {
		_, hasDeadline := ctx.Deadline()
		started <- hasDeadline
		<-ctx.Done()
		close(stopped)
		return ctx.Err()
	})
	if hasDeadline := <-started; hasDeadline {
		t.Fatal("the long worker got a deadline; a long job would be cut")
	}
	stop()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the worker was not cancelled when the supervisor stopped")
	}
}

func TestLongWorkerDisabledWhenNil(t *testing.T) {
	New(Config{}).startLongWorker(context.Background(), "deferred work", nil)()
}
