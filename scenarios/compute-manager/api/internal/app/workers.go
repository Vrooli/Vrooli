package app

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"
)

// worker is one job that runs for as long as the app does.
type worker struct {
	name string
	run  func(ctx context.Context)
}

// restartAfter keeps a job that breaks at once from filling the log.
const restartAfter = 5 * time.Second

// workers runs every job until the app ends. A job that breaks starts again,
// because a rental must still end when something next to it went wrong.
type workers struct {
	jobs  []worker
	again time.Duration
	wg    sync.WaitGroup
	end   context.CancelFunc
}

func (w *workers) add(name string, run func(ctx context.Context)) {
	w.jobs = append(w.jobs, worker{name, run})
}

// Start begins every job. Stop ends them and waits, so that nothing writes to
// a database that is closing.
func (w *workers) Start(ctx context.Context) {
	ctx, w.end = context.WithCancel(ctx)
	for _, job := range w.jobs {
		w.wg.Go(func() {
			for ctx.Err() == nil {
				job.once(ctx)
				select {
				case <-ctx.Done():
				case <-time.After(w.wait()):
				}
			}
		})
	}
}

func (w *workers) wait() time.Duration {
	if w.again > 0 {
		return w.again
	}
	return restartAfter
}

func (j worker) once(ctx context.Context) {
	defer func() {
		if broke := recover(); broke != nil {
			slog.Error("a background job broke and starts again", "job", j.name, "error", fmt.Sprint(broke), "stack", string(debug.Stack()))
		}
	}()
	j.run(ctx)
}

func (w *workers) Stop(ctx context.Context) error {
	if w.end == nil {
		return nil
	}
	w.end()
	done := make(chan struct{})
	go func() { w.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("background jobs did not end in time: %w", ctx.Err())
	}
}

// every does one round now, then after each interval and whenever it is woken.
// woken may be nil.
func every(name string, interval time.Duration, woken <-chan struct{}, round func(context.Context) error) func(context.Context) {
	return func(ctx context.Context) {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			if err := round(ctx); err != nil && ctx.Err() == nil {
				slog.Error("a background round failed and is tried again", "job", name, "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			case <-woken:
			}
		}
	}
}
