package recordingjobs

import (
	"context"
	"errors"
	"time"
)

// Transcribe must use the stored local model ID. It returns a serialized
// transcript or a product-safe failure code for the owner to see and retry.
type Transcribe func(context.Context, Work) (result []byte, failureCode string)

type Worker struct {
	Repository Repository
	Transcribe Transcribe
	OnError    func(error)
	Wake       chan struct{}
	Lease      time.Duration
	Poll       time.Duration
	Timeout    time.Duration
}

type Runtime struct {
	Repository Repository
	ctx        context.Context
	cancel     context.CancelFunc
	wake       chan struct{}
	done       chan struct{}
}

func NewRuntime(ctx context.Context, repository Repository) *Runtime {
	ctx, cancel := context.WithCancel(ctx)
	return &Runtime{Repository: repository, ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1)}
}

func (r *Runtime) Start(transcribe Transcribe, onError func(error)) {
	r.done = make(chan struct{})
	worker := Worker{Repository: r.Repository, Transcribe: transcribe, OnError: onError,
		Wake: r.wake, Lease: 15 * time.Second, Poll: time.Second, Timeout: 20 * time.Minute}
	go func() {
		defer close(r.done)
		worker.Run(r.ctx)
	}()
}

func (r *Runtime) Notify() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *Runtime) Close() {
	r.cancel()
	if r.done != nil {
		<-r.done
	}
}

func (w Worker) Run(ctx context.Context) {
	poll := time.NewTicker(w.Poll)
	defer poll.Stop()
	for ctx.Err() == nil {
		now := time.Now()
		work, err := w.Repository.Claim(ctx, now, w.Lease)
		if err == nil {
			w.runAttempt(ctx, work, now.Add(w.Lease))
			continue
		}
		w.report(ctx, err)
		select {
		case <-ctx.Done():
		case <-poll.C:
		case <-w.Wake:
		}
	}
}

func (w Worker) runAttempt(ctx context.Context, work Work, leaseUntil time.Time) {
	if !time.Now().Before(leaseUntil) {
		return
	}
	attemptCtx, cancel := context.WithTimeout(ctx, w.Timeout)
	leaseLost := make(chan bool, 1)
	go func() {
		lost := w.maintainLease(attemptCtx, work, leaseUntil)
		if lost {
			cancel()
		}
		leaseLost <- lost
	}()
	result, failure := w.Transcribe(attemptCtx, work)
	if errors.Is(attemptCtx.Err(), context.DeadlineExceeded) {
		result, failure = nil, "transcription_timeout"
	}
	cancel()
	if <-leaseLost {
		// The next claim will use the last durable checkpoint.
		return
	}
	writeCtx, stopWrite := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer stopWrite()
	if ctx.Err() != nil {
		w.report(writeCtx, w.Repository.Release(writeCtx, work, time.Now()))
		return
	}
	w.report(writeCtx, w.Repository.Finish(writeCtx, work, result, failure, time.Now()))
}

// maintainLease retries transient renewal failures while the known lease still
// authorizes work. A definitive loss or expiry stops the attempt.
func (w Worker) maintainLease(ctx context.Context, work Work, expires time.Time) bool {
	interval := w.Lease / 3
	if w.Poll > 0 && w.Poll < interval {
		interval = w.Poll
	}
	timer := time.NewTimer(min(interval, time.Until(expires)))
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-timer.C:
		}

		now := time.Now()
		if !now.Before(expires) {
			return true
		}
		renewCtx, cancel := context.WithDeadline(ctx, expires)
		err := w.Repository.Renew(renewCtx, work, now, w.Lease)
		cancel()
		if ctx.Err() != nil {
			return false
		}
		if errors.Is(err, ErrLeaseLost) {
			return true
		}

		delay := interval
		if err == nil {
			expires = now.Add(w.Lease)
		} else {
			w.report(ctx, err)
			delay = min(w.Poll, interval)
		}
		timer.Reset(min(delay, time.Until(expires)))
	}
}

func (w Worker) report(ctx context.Context, err error) {
	if err != nil && ctx.Err() == nil && w.OnError != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrLeaseLost) {
		w.OnError(err)
	}
}
