package workgate

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"testing"
	"time"
)

func TestQuiesceWaitsAndFencesUntilResume(t *testing.T) {
	var g Gate
	started, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(finished)
		_ = g.RunNamed("model-retention.tick", func() error { close(started); <-release; return nil })
	}()
	<-started
	active := g.ActiveWork()
	if len(active) != 1 || active[0].Kind != "model-retention.tick" || active[0].ID == "" {
		t.Fatalf("active work = %+v", active)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := g.Quiesce(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("quiesce: %v", err)
	}
	called := false
	_ = g.RunNamed("example.tick", func() error { called = true; return nil })
	if called {
		t.Fatal("admitted while quiesced")
	}
	close(release)
	<-finished
	if err := g.Quiesce(context.Background()); err != nil {
		t.Fatal(err)
	}
	g.Resume()
	_ = g.RunNamed("example.tick", func() error { called = true; return nil })
	if !called {
		t.Fatal("did not resume")
	}
}

func TestConcurrentAdmissionsDrain(t *testing.T) {
	var g Gate
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _ = g.RunNamed("concurrent.tick", func() error { return nil }) }()
	}
	if err := g.Quiesce(context.Background()); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if n := g.Active(); n != 0 {
		t.Fatalf("active = %d", n)
	}
}

func TestQuiesceCancelsDeclaredReadOnlyWorkAndWaits(t *testing.T) {
	var g Gate
	started := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		_ = g.RunCancelableNamed(context.Background(), "census.scan-inventory", func(ctx context.Context) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		})
	}()
	<-started
	if err := g.Quiesce(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-finished:
	default:
		t.Fatal("quiesce returned before cancelable work exited")
	}
	if active := g.ActiveWork(); len(active) != 0 {
		t.Fatalf("cancelable work remained active after quiesce: %+v", active)
	}
}

func TestOneShotWaitsForResumeAndHonorsCancellation(t *testing.T) {
	var g Gate
	if err := g.Quiesce(context.Background()); err != nil {
		t.Fatal(err)
	}
	ran := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- g.RunWhenOpenNamed(context.Background(), "one-shot", func() error { close(ran); return nil })
	}()
	select {
	case <-ran:
		t.Fatal("one-shot ran while fenced")
	default:
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := g.RunWhenOpenNamed(ctx, "one-shot", func() error { t.Fatal("cancelled task ran"); return nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled task: %v", err)
	}
	g.Resume()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("one-shot did not resume")
	}
	select {
	case <-ran:
	default:
		t.Fatal("one-shot was lost")
	}
}

func TestResumeWakesWaitingOneShot(t *testing.T) {
	var g Gate
	if err := g.Quiesce(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- g.RunWhenOpenNamed(ctx, "one-shot", func() error { return nil }) }()
	deadline := time.Now().Add(time.Second)
	for {
		g.mu.Lock()
		waiting := g.changed != nil
		g.mu.Unlock()
		if waiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("one-shot did not enter wait")
		}
		runtime.Gosched()
	}
	g.Resume()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("resume did not wake waiting one-shot")
	}
}

func TestWorkMustHaveAnOwnerKindAndCallback(t *testing.T) {
	var g Gate
	if err := g.RunNamed("", func() error { return nil }); err == nil {
		t.Fatal("empty work kind was accepted")
	}
	if err := g.RunNamed("named", nil); err == nil {
		t.Fatal("nil work callback was accepted")
	}
	if err := g.RunWhenOpenNamed(context.Background(), "", func() error { return nil }); err == nil {
		t.Fatal("empty deferred work kind was accepted")
	}
	if err := g.RunWhenOpenNamed(context.Background(), "named", nil); err == nil {
		t.Fatal("nil deferred work callback was accepted")
	}
	if active := g.ActiveWork(); len(active) != 0 {
		t.Fatalf("invalid work was admitted: %+v", active)
	}
}
