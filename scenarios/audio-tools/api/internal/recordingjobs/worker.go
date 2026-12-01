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
		work, err := w.Repository.Claim(ctx, time.Now(), w.Lease)
		if err == nil {
			w.runAttempt(ctx, work)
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

func (w Worker) runAttempt(ctx context.Context, work Work) {
	attemptCtx, cancel := context.WithTimeout(ctx, w.Timeout)
	renewed := make(chan struct{})
	go func() {
		defer close(renewed)
		ticker := time.NewTicker(w.Lease / 3)
		defer ticker.Stop()
		for {
			select {
			case <-attemptCtx.Done():
				return
			case <-ticker.C:
				if err := w.Repository.Renew(attemptCtx, work, time.Now(), w.Lease); err != nil {
					w.report(attemptCtx, err)
					cancel()
					return
				}
			}
		}
	}()
	result, failure := w.Transcribe(attemptCtx, work)
	if errors.Is(attemptCtx.Err(), context.DeadlineExceeded) {
		result, failure = nil, "transcription_timeout"
	}
	cancel()
	<-renewed
	writeCtx, stopWrite := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer stopWrite()
	if ctx.Err() != nil {
		w.report(writeCtx, w.Repository.Release(writeCtx, work, time.Now()))
		return
	}
	w.report(writeCtx, w.Repository.Finish(writeCtx, work, result, failure, time.Now()))
}

func (w Worker) report(ctx context.Context, err error) {
	if err != nil && ctx.Err() == nil && w.OnError != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrLeaseLost) {
		w.OnError(err)
	}
}
