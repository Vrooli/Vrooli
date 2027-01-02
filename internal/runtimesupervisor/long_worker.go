package runtimesupervisor

import (
	"context"
	"time"
)

// longWorkerRetry spaces restarts of a long-running worker that returned.
var longWorkerRetry = time.Minute

// longWorkerShutdown bounds how long the supervisor waits for a long-running
// worker to stop: long enough for a deferred command's process tree to be
// stopped politely and then by force.
var longWorkerShutdown = 20 * time.Second

// startLongWorker runs a worker that is meant to run until ctx ends, in its
// own goroutine with its own context and no per-call timeout. If it returns
// or panics it is started again after longWorkerRetry; a failure is logged
// when it first appears or changes, never once per retry. Nothing it does
// touches the supervisor's renewal loop.
func (s *Service) startLongWorker(parent context.Context, name string, run func(context.Context) error) func() {
	if run == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.runLongWorker(ctx, name, run)
	}()
	return func() {
		cancel()
		select {
		case <-done:
		case <-time.After(longWorkerShutdown):
			s.logf("%s worker did not stop within %s", name, longWorkerShutdown)
		}
	}
}

func (s *Service) runLongWorker(ctx context.Context, name string, run func(context.Context) error) {
	lastFailure := ""
	for ctx.Err() == nil {
		err := reconcileWorkerOnce(ctx, name, run)
		if ctx.Err() != nil {
			return
		}
		failure := "returned"
		if err != nil {
			failure = err.Error()
		}
		if failure != lastFailure {
			s.logf("%s worker stopped (%s); retrying every %s", name, failure, longWorkerRetry)
			lastFailure = failure
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(longWorkerRetry):
		}
	}
}
