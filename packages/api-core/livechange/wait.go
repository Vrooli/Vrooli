package livechange

import (
	"context"
	"errors"
	"time"
)

const (
	// WaitTimeout is the maximum time WaitForChange holds an unchanged cursor.
	WaitTimeout = 8 * time.Second
	// WaitInterval is the cadence at which WaitForChange re-reads the cursor.
	WaitInterval = 400 * time.Millisecond
)

// WaitOptions bounds a WaitForChange hold. Zero durations use WaitTimeout and
// WaitInterval.
type WaitOptions struct {
	Timeout  time.Duration
	Interval time.Duration
}

// WaitResult is the cursor observed by WaitForChange.
type WaitResult struct {
	// Cursor is the last cursor read. It is the changed cursor when Changed is
	// true, or the unchanged cursor when the hold times out.
	Cursor string
	// Changed reports that Cursor differs from the caller's after value.
	Changed bool
	// TimedOut reports that the hold window ended while the cursor still
	// matched after. Callers that return data, not only an opaque cursor, must
	// revalidate before treating this as a successful fresh read.
	TimedOut bool
}

// WaitForChange re-reads read until its cursor differs from after or a bounded
// hold window ends. A read callback receives a context bounded by the hold
// timeout and preserves the request context values, like WatchChanges.
//
// An empty after or a first read that differs from after returns immediately.
// An unchanged cursor holds for at most the configured timeout, re-reading
// sequentially at the configured interval. Reads never overlap. A read error
// during the hold is returned unchanged unless the hold window itself expired
// while the read was in flight; parent request cancellation and deadlines are
// returned as the parent context error. On timeout the unchanged cursor is
// returned with TimedOut set. The callback's error is never rewritten here so
// each transport can apply its own sanitization policy.
func WaitForChange(ctx context.Context, after string, read func(context.Context) (string, error), opts WaitOptions) (WaitResult, error) {
	if read == nil {
		return WaitResult{}, errors.New("livechange: nil wait reader")
	}
	if err := ctx.Err(); err != nil {
		return WaitResult{}, err
	}
	if opts.Timeout <= 0 {
		opts.Timeout = WaitTimeout
	}
	if opts.Interval <= 0 {
		opts.Interval = WaitInterval
	}

	pollCtx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()

	current, err := read(pollCtx)
	if err != nil {
		if ctx.Err() != nil {
			return WaitResult{}, ctx.Err()
		}
		return WaitResult{}, err
	}
	if after == "" || current != after {
		return WaitResult{Cursor: current, Changed: current != after}, nil
	}

	timer := time.NewTimer(opts.Interval)
	defer timer.Stop()
	for {
		select {
		case <-pollCtx.Done():
			if err := ctx.Err(); err != nil {
				return WaitResult{}, err
			}
			return WaitResult{Cursor: current, TimedOut: true}, nil
		case <-timer.C:
			next, err := read(pollCtx)
			if err != nil {
				if pollCtx.Err() != nil {
					if err := ctx.Err(); err != nil {
						return WaitResult{}, err
					}
					return WaitResult{Cursor: current, TimedOut: true}, nil
				}
				return WaitResult{}, err
			}
			if next != current {
				return WaitResult{Cursor: next, Changed: true}, nil
			}
			timer.Reset(opts.Interval)
		}
	}
}
