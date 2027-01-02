package main

import (
	"context"
	"testing"
	"time"
)

func TestDocumentGenerationRetryDelayBacksOffAndCaps(t *testing.T) {
	base := 5 * time.Minute
	want := []time.Duration{base, 2 * base, 4 * base, 8 * base, time.Hour, time.Hour}
	for index, expected := range want {
		if got := documentGenerationRetryDelay(base, index+1); got != expected {
			t.Errorf("failure %d delay = %s, want %s", index+1, got, expected)
		}
	}
}

func TestDocumentGenerationLoopWaitsAfterLongRun(t *testing.T) {
	interval := 30 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan int, 2)
	releaseFirst := make(chan struct{})
	firstReturned := make(chan struct{})
	calls := 0
	go runDocumentGenerationSyncLoop(ctx, interval, func(context.Context) error {
		calls++
		call := calls
		started <- call
		if call == 1 {
			<-releaseFirst
			close(firstReturned)
			return nil
		}
		cancel()
		return nil
	})

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("first reconcile did not start")
	}
	time.Sleep(3 * interval)
	close(releaseFirst)
	select {
	case <-firstReturned:
	case <-time.After(time.Second):
		t.Fatal("first reconcile did not return")
	}
	select {
	case call := <-started:
		t.Fatalf("reconcile %d started immediately after a long attempt; expected a fresh interval", call)
	case <-time.After(interval / 2):
	}
	select {
	case call := <-started:
		if call != 2 {
			t.Fatalf("second reconcile call number = %d, want 2", call)
		}
	case <-time.After(time.Second):
		t.Fatal("second reconcile did not start after the interval")
	}
}
