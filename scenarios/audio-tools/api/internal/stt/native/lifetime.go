package native

import (
	"context"
	"errors"
	"sync"

	"connectrpc.com/connect"
)

// NativeTurnLifetime joins detached owners during Audio Tools process shutdown.
type Lifetime struct {
	ctx     context.Context
	cancel  context.CancelFunc
	mu      sync.Mutex
	workers sync.WaitGroup
}

func NewLifetime(parent context.Context) *Lifetime {
	ctx, cancel := context.WithCancel(parent)
	return &Lifetime{ctx: ctx, cancel: cancel}
}

func (l *Lifetime) Begin() (context.Context, func(), error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ctx.Err() != nil {
		return nil, nil, connect.NewError(connect.CodeUnavailable, errors.New("native stream runtime is shutting down"))
	}
	l.workers.Add(1)
	return l.ctx, l.workers.Done, nil
}

func (l *Lifetime) Close(ctx context.Context) error {
	l.mu.Lock()
	l.cancel()
	l.mu.Unlock()
	done := make(chan struct{})
	go func() {
		l.workers.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
