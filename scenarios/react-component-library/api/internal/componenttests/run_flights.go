package componenttests

import (
	"context"
	"errors"
	"sync"
)

// A report's identity (version, closure, source revision, executor key) fully
// determines what a run would produce. Two callers asking for the same identity
// at the same moment therefore want one run, not two: without this both would
// be admitted side by side and the second would overwrite the first's report.
// Re-checking for a reusable report after admission only covers a caller that
// waited behind a finished run, never one admitted while the first was running.

type runFlight struct {
	done   chan struct{}
	report Report
	reused bool
	err    error
}

type runFlights struct {
	mu     sync.Mutex
	active map[string]*runFlight
}

// Single runs fn for the first caller of key and hands every caller that
// arrives while it runs the same outcome, with shared=true for those callers.
// A caller whose own context ends stops waiting without affecting the run. If
// the running caller was cancelled, a waiter that is still wanted runs fn
// itself instead of inheriting the cancellation.
func (q *CaptureQueue) Single(ctx context.Context, key string, fn func(context.Context) (Report, bool, error)) (report Report, reused, shared bool, err error) {
	flights := &q.flights
	for {
		flights.mu.Lock()
		if current, running := flights.active[key]; running {
			flights.mu.Unlock()
			select {
			case <-current.done:
			case <-ctx.Done():
				return Report{}, false, true, ctx.Err()
			}
			if current.err == nil {
				return current.report, true, true, nil
			}
			if ctx.Err() == nil && (errors.Is(current.err, context.Canceled) || errors.Is(current.err, context.DeadlineExceeded)) {
				continue
			}
			return Report{}, false, true, current.err
		}
		if flights.active == nil {
			flights.active = map[string]*runFlight{}
		}
		flight := &runFlight{done: make(chan struct{})}
		flights.active[key] = flight
		flights.mu.Unlock()

		flight.report, flight.reused, flight.err = fn(ctx)

		flights.mu.Lock()
		delete(flights.active, key)
		flights.mu.Unlock()
		close(flight.done)
		return flight.report, flight.reused, false, flight.err
	}
}
