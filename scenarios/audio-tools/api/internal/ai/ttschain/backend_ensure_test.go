package ttschain

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"audio-tools/internal/controlplane"
)

func unavailableTTSBackend(context.Context) bool { return false }

func TestCLIBackendEnsurerCannotReclaimOtherWorkloads(t *testing.T) {
	var got []string
	client := controlplane.NewForTest("vrooli", func(_ context.Context, _ string, args ...string) ([]byte, error) {
		got = args
		return nil, nil
	})
	if err := newCLIBackendEnsurer(client, "kale-tts").EnsureRunning(context.Background(), "kale-tts", unavailableTTSBackend); err != nil {
		t.Fatal(err)
	}
	want := []string{"resource", "start", "kale-tts", "--no-reclaim"}
	if !slices.Equal(got, want) {
		t.Fatalf("startup arguments = %v, want %v", got, want)
	}
}

func TestBackendEnsurerSingleFlightsConcurrentStartsAndAllowsRestart(t *testing.T) {
	var starts atomic.Int32
	var ready atomic.Bool
	isReady := func(context.Context) bool { return ready.Load() }
	entered, release := make(chan struct{}), make(chan struct{})
	e := NewBackendEnsurerForTest(func(ctx context.Context, resource string) error {
		if resource != "kale-tts" {
			t.Errorf("resource = %q", resource)
		}
		if starts.Add(1) == 1 {
			close(entered)
		}
		select {
		case <-release:
			ready.Store(true)
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}, "kale-tts")
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := e.EnsureRunning(context.Background(), "kale-tts", isReady); err != nil {
				t.Errorf("ensure: %v", err)
			}
		}()
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("start did not begin")
	}
	close(release)
	wg.Wait()
	if got := starts.Load(); got != 1 {
		t.Fatalf("starts = %d, want 1", got)
	}
	if err := e.EnsureRunning(context.Background(), "kale-tts", isReady); err != nil {
		t.Fatal(err)
	}
	if got := starts.Load(); got != 1 {
		t.Fatalf("ready backend caused %d starts", got)
	}
	ready.Store(false)
	if err := e.EnsureRunning(context.Background(), "kale-tts", isReady); err != nil {
		t.Fatal(err)
	}
	if got := starts.Load(); got != 2 {
		t.Fatalf("restart after successful startup caused %d starts, want 2", got)
	}
}

func TestBackendEnsurerRejectsUndeclaredResource(t *testing.T) {
	e := NewBackendEnsurerForTest(func(context.Context, string) error { return nil }, "kale-tts", "kokoro")
	if err := e.EnsureRunning(context.Background(), "whisper", unavailableTTSBackend); err == nil {
		t.Fatal("expected undeclared resource rejection")
	}
}

func TestBackendEnsurerUsesInjectedResourceAllowlist(t *testing.T) {
	var starts []string
	e := NewBackendEnsurerForTest(func(_ context.Context, resource string) error {
		starts = append(starts, resource)
		return nil
	}, "declared-new-tts")
	if err := e.EnsureRunning(context.Background(), "declared-new-tts", unavailableTTSBackend); err != nil {
		t.Fatalf("declared resource should start: %v", err)
	}
	if err := e.EnsureRunning(context.Background(), "unconfigured-tts", unavailableTTSBackend); err == nil {
		t.Fatal("unconfigured resource should be rejected")
	}
	if len(starts) != 1 || starts[0] != "declared-new-tts" {
		t.Fatalf("started resources = %v, want only declared-new-tts", starts)
	}
}

func TestBackendEnsurerBoundsStartsAcrossResources(t *testing.T) {
	entered := make(chan string, 2)
	release := make(chan struct{})
	var active, peak, starts atomic.Int32
	e := NewBackendEnsurerForTest(func(ctx context.Context, resource string) error {
		starts.Add(1)
		current := active.Add(1)
		for {
			old := peak.Load()
			if current <= old || peak.CompareAndSwap(old, current) {
				break
			}
		}
		entered <- resource
		defer active.Add(-1)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}, "kale-tts", "kokoro")

	var wg sync.WaitGroup
	for _, resource := range []string{"kale-tts", "kokoro"} {
		wg.Add(1)
		go func(resource string) {
			defer wg.Done()
			if err := e.EnsureRunning(context.Background(), resource, unavailableTTSBackend); err != nil {
				t.Errorf("ensure %s: %v", resource, err)
			}
		}(resource)
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("first start did not begin")
	}
	// Let the second request reach the serialized start slot before releasing.
	time.Sleep(20 * time.Millisecond)
	if got := starts.Load(); got != 1 {
		t.Fatalf("concurrent starts entered = %d, want 1", got)
	}
	close(release)
	wg.Wait()
	if got := peak.Load(); got != 1 {
		t.Fatalf("peak simultaneous starts = %d, want 1", got)
	}
}

func TestBackendEnsurerCanceledWaitDoesNotCacheCooldown(t *testing.T) {
	entered := make(chan string, 2)
	releaseFirst := make(chan struct{})
	var kokoroStarts atomic.Int32
	e := NewBackendEnsurerForTest(func(ctx context.Context, resource string) error {
		if resource == "kokoro" {
			kokoroStarts.Add(1)
		}
		entered <- resource
		if resource == "kale-tts" {
			select {
			case <-releaseFirst:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	}, "kale-tts", "kokoro")

	firstDone := make(chan error, 1)
	go func() { firstDone <- e.EnsureRunning(context.Background(), "kale-tts", unavailableTTSBackend) }()
	select {
	case resource := <-entered:
		if resource != "kale-tts" {
			t.Fatalf("first start resource = %q", resource)
		}
	case <-time.After(time.Second):
		t.Fatal("Kale start did not begin")
	}

	ctx, cancel := context.WithCancel(context.Background())
	secondDone := make(chan error, 1)
	go func() { secondDone <- e.EnsureRunning(ctx, "kokoro", unavailableTTSBackend) }()
	deadline := time.Now().Add(time.Second)
	for {
		e.mu.Lock()
		_, waiting := e.inflight["kokoro"]
		e.mu.Unlock()
		if waiting {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			close(releaseFirst)
			t.Fatal("Kokoro request did not enter the in-flight set")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-secondDone; err == nil {
		t.Fatal("canceled Kokoro request succeeded")
	}
	close(releaseFirst)
	if err := <-firstDone; err != nil {
		t.Fatalf("Kale start: %v", err)
	}

	if err := e.EnsureRunning(context.Background(), "kokoro", unavailableTTSBackend); err != nil {
		t.Fatalf("retry after canceled wait: %v", err)
	}
	if got := kokoroStarts.Load(); got != 1 {
		t.Fatalf("Kokoro starts = %d, want immediate retry to start once", got)
	}
}

func TestBackendEnsurerCanceledLeaderDoesNotCacheCooldown(t *testing.T) {
	entered := make(chan struct{})
	var starts atomic.Int32
	e := NewBackendEnsurerForTest(func(ctx context.Context, _ string) error {
		if starts.Add(1) == 1 {
			close(entered)
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	}, "kale-tts")

	ctx, cancel := context.WithCancel(context.Background())
	firstDone := make(chan error, 1)
	go func() { firstDone <- e.EnsureRunning(ctx, "kale-tts", unavailableTTSBackend) }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("start did not begin")
	}
	cancel()
	if err := <-firstDone; err == nil {
		t.Fatal("canceled start succeeded")
	}
	if err := e.EnsureRunning(context.Background(), "kale-tts", unavailableTTSBackend); err != nil {
		t.Fatalf("retry after canceled leader: %v", err)
	}
	if got := starts.Load(); got != 2 {
		t.Fatalf("start attempts = %d, want canceled attempt plus immediate retry", got)
	}
}

type observedWaitContext struct {
	context.Context
	waiting chan struct{}
	once    sync.Once
}

func (c *observedWaitContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.waiting) })
	return c.Context.Done()
}

func TestBackendEnsurerCanceledInitiatorKeepsSharedStartForWaiter(t *testing.T) {
	var starts atomic.Int32
	entered := make(chan struct{})
	release := make(chan struct{})
	ctx, stop := context.WithTimeout(t.Context(), 3*time.Second)
	defer stop()
	e := NewBackendEnsurerForTest(func(startCtx context.Context, _ string) error {
		if starts.Add(1) == 1 {
			close(entered)
		}
		select {
		case <-release:
			return startCtx.Err()
		case <-startCtx.Done():
			return startCtx.Err()
		}
	}, "kokoro")

	firstCtx, cancelFirst := context.WithCancel(ctx)
	defer cancelFirst()
	first := make(chan error, 1)
	go func() { first <- e.EnsureRunning(firstCtx, "kokoro", unavailableTTSBackend) }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("first request did not start the worker")
	}

	waiterCtx := &observedWaitContext{Context: ctx, waiting: make(chan struct{})}
	second := make(chan error, 1)
	go func() { second <- e.EnsureRunning(waiterCtx, "kokoro", unavailableTTSBackend) }()
	select {
	case <-waiterCtx.waiting:
	case <-ctx.Done():
		t.Fatal("second request did not join the start")
	}
	cancelFirst()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Errorf("first request returned %v, want canceled", err)
	}
	close(release)
	if err := <-second; err != nil {
		t.Errorf("active request lost the shared start: %v", err)
	}
	if got := starts.Load(); got != 1 {
		t.Errorf("started %d times, want one shared start", got)
	}
}

func TestBackendEnsurerWaitsForAbandonedStartToExitBeforeRetry(t *testing.T) {
	var starts atomic.Int32
	entered, draining, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	defer close(release)
	ctx, stop := context.WithTimeout(t.Context(), 3*time.Second)
	defer stop()
	e := NewBackendEnsurerForTest(func(startCtx context.Context, _ string) error {
		if starts.Add(1) != 1 {
			return nil
		}
		close(entered)
		<-startCtx.Done()
		close(draining)
		select {
		case <-release:
		case <-ctx.Done():
		}
		return startCtx.Err()
	}, "kokoro")

	firstCtx, cancelFirst := context.WithCancel(ctx)
	defer cancelFirst()
	first := make(chan error, 1)
	go func() { first <- e.EnsureRunning(firstCtx, "kokoro", unavailableTTSBackend) }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("first request did not start the worker")
	}
	cancelFirst()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Errorf("first request returned %v, want canceled", err)
	}
	select {
	case <-draining:
	case <-ctx.Done():
		t.Fatal("start kept running after the last waiter left")
	}

	waiterCtx := &observedWaitContext{Context: ctx, waiting: make(chan struct{})}
	retried := make(chan error, 1)
	go func() { retried <- e.EnsureRunning(waiterCtx, "kokoro", unavailableTTSBackend) }()
	select {
	case <-waiterCtx.waiting:
	case <-ctx.Done():
		t.Fatal("retry did not observe the abandoned start")
	}
	if got := starts.Load(); got != 1 {
		t.Fatalf("start attempts during cleanup = %d, want 1", got)
	}
	release <- struct{}{}
	if err := <-retried; err != nil {
		t.Errorf("request arriving during startup cleanup returned %v", err)
	}
	if got := starts.Load(); got != 2 {
		t.Errorf("start attempts = %d, want canceled start and retry", got)
	}
}
