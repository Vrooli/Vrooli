package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSchedulerStartupRetriesBeforeLoading(t *testing.T) {
	attempts, loads := 0, 0
	retrySchedulerStartup(context.Background(), func(context.Context) error {
		attempts++
		if attempts < 3 {
			return errors.New("owner unavailable")
		}
		return nil
	}, func() { loads++ }, time.Millisecond, time.Second)
	if attempts != 3 || loads != 1 {
		t.Fatalf("attempts=%d loads=%d; want 3 and 1", attempts, loads)
	}
}

func TestSchedulerStartupCancellationStopsRetryAndLoad(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	attempts, loads := 0, 0
	retrySchedulerStartup(ctx, func(context.Context) error {
		attempts++
		cancel()
		return errors.New("owner unavailable")
	}, func() { loads++ }, time.Millisecond, time.Second)
	if attempts != 1 || loads != 0 {
		t.Fatalf("attempts=%d loads=%d; want 1 and 0", attempts, loads)
	}
}
