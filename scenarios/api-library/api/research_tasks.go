package main

import (
	"context"
	"errors"
	"sync"
)

var (
	errResearchTasksClosed = errors.New("research task manager is shutting down")
	errResearchTasksFull   = errors.New("research task capacity is full")
)

const maxConcurrentResearchTasks = 16

type researchTaskGroup struct {
	mu      sync.Mutex
	ctx     context.Context
	cancel  context.CancelFunc
	closed  bool
	slots   chan struct{}
	workers sync.WaitGroup
}

func newResearchTaskGroup(parent context.Context) *researchTaskGroup {
	ctx, cancel := context.WithCancel(parent)
	return &researchTaskGroup{ctx: ctx, cancel: cancel, slots: make(chan struct{}, maxConcurrentResearchTasks)}
}

func (g *researchTaskGroup) Submit(task func(context.Context)) error {
	if g == nil || task == nil {
		return errResearchTasksClosed
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed || g.ctx.Err() != nil {
		return errResearchTasksClosed
	}
	select {
	case g.slots <- struct{}{}:
	default:
		return errResearchTasksFull
	}
	g.workers.Add(1)
	go func() {
		defer func() {
			<-g.slots
			g.workers.Done()
		}()
		task(g.ctx)
	}()
	return nil
}

func (g *researchTaskGroup) Shutdown(ctx context.Context) error {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	g.closed = true
	g.cancel()
	g.mu.Unlock()
	done := make(chan struct{})
	go func() {
		g.workers.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
