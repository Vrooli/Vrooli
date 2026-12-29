package main

import (
	"context"
	"log"
	"time"
)

const schedulerStartupRetryInterval = 30 * time.Second
const schedulerStartupAttemptTimeout = 10 * time.Second

// startHeartbeatScheduler retries qualification, then loads the current enabled
// schedules once. Each attempt is read-only and bounded so an unavailable owner
// cannot prevent shutdown or permanently strand the scheduler.
func startHeartbeatScheduler(ctx context.Context, start func(context.Context) error, load func()) {
	retrySchedulerStartup(ctx, start, load, schedulerStartupRetryInterval, schedulerStartupAttemptTimeout)
}

func retrySchedulerStartup(ctx context.Context, start func(context.Context) error, load func(), interval, timeout time.Duration) {
	for ctx.Err() == nil {
		attemptCtx, cancel := context.WithTimeout(ctx, timeout)
		err := start(attemptCtx)
		cancel()
		if err == nil {
			if ctx.Err() == nil {
				load()
			}
			return
		}
		if ctx.Err() != nil {
			return
		}
		log.Printf("Warning: Failed to start heartbeat scheduler; retrying: %v", err)
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
