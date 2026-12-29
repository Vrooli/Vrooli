package folders

import (
	"context"
	"sync"
)

// pool runs a bounded number of jobs and stops at the first error.
type pool struct {
	ctx    context.Context
	cancel context.CancelCauseFunc
	slots  chan struct{}
	wg     sync.WaitGroup
}

func newPool(ctx context.Context, size int) *pool {
	ctx, cancel := context.WithCancelCause(ctx)
	return &pool{ctx: ctx, cancel: cancel, slots: make(chan struct{}, size)}
}

func (p *pool) run(job func(context.Context) error) {
	select {
	case p.slots <- struct{}{}:
	case <-p.ctx.Done():
		return
	}
	p.wg.Go(func() {
		defer func() { <-p.slots }()
		if err := job(p.ctx); err != nil {
			p.cancel(err)
		}
	})
}

func (p *pool) wait() error {
	p.wg.Wait()
	err := context.Cause(p.ctx)
	p.cancel(nil)
	return err
}
