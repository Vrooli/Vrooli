// Package workgate tracks background work across a lifecycle fence.
package workgate

import (
	"context"
	"fmt"
	"sort"
	"sync"
)

type Gate struct {
	mu      sync.Mutex
	closed  bool
	nextID  uint64
	active  map[uint64]activeWork
	changed chan struct{}
}

// WorkItem identifies one active background operation admitted by the gate.
type WorkItem struct {
	ID   string
	Kind string
}

type activeWork struct {
	item   WorkItem
	cancel context.CancelFunc
}

// RunNamed tracks the owner operation by a stable kind while its callback is
// active. The generated ID distinguishes overlapping operations of one kind.
func (g *Gate) RunNamed(kind string, fn func() error) error {
	if kind == "" {
		return fmt.Errorf("background work kind is required")
	}
	if fn == nil {
		return fmt.Errorf("background work callback is required")
	}
	return g.runNamed(context.Background(), kind, false, func(context.Context) error { return fn() })
}

// RunCancelableNamed admits read-only work that lifecycle quiescence can
// cancel before waiting for it to exit. Destructive work should use
// RunNamed so it drains to a safe completion point.
func (g *Gate) RunCancelableNamed(ctx context.Context, kind string, fn func(context.Context) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if kind == "" {
		return fmt.Errorf("background work kind is required")
	}
	if fn == nil {
		return fmt.Errorf("background work callback is required")
	}
	return g.runNamed(ctx, kind, true, fn)
}

func (g *Gate) runNamed(ctx context.Context, kind string, cancelOnQuiesce bool, fn func(context.Context) error) error {
	workCtx := ctx
	var cancel context.CancelFunc
	if cancelOnQuiesce {
		workCtx, cancel = context.WithCancel(ctx)
	}
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		return nil
	}
	id := g.beginLocked(kind, cancel)
	g.mu.Unlock()
	defer func() {
		if cancel != nil {
			cancel()
		}
		g.finish(id)
	}()
	return fn(workCtx)
}

func (g *Gate) Active() int { g.mu.Lock(); defer g.mu.Unlock(); return len(g.active) }

// ActiveWork returns a snapshot suitable for lifecycle inventories.
func (g *Gate) ActiveWork() []WorkItem {
	g.mu.Lock()
	defer g.mu.Unlock()
	items := make([]WorkItem, 0, len(g.active))
	for _, active := range g.active {
		items = append(items, active.item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	return items
}

func (g *Gate) beginLocked(kind string, cancel context.CancelFunc) uint64 {
	if g.active == nil {
		g.active = make(map[uint64]activeWork)
	}
	g.nextID++
	id := g.nextID
	g.active[id] = activeWork{item: WorkItem{ID: fmt.Sprintf("workgate-%d", id), Kind: kind}, cancel: cancel}
	return id
}

// RunWhenOpenNamed retains the work kind while a deferred task waits and while
// its callback runs. Only admitted work appears in ActiveWork.
func (g *Gate) RunWhenOpenNamed(ctx context.Context, kind string, fn func() error) error {
	if kind == "" {
		return fmt.Errorf("background work kind is required")
	}
	if fn == nil {
		return fmt.Errorf("background work callback is required")
	}
	for {
		g.mu.Lock()
		if err := ctx.Err(); err != nil {
			g.mu.Unlock()
			return err
		}
		if !g.closed {
			id := g.beginLocked(kind, nil)
			g.mu.Unlock()
			defer g.finish(id)
			return fn()
		}
		if g.changed == nil {
			g.changed = make(chan struct{})
		}
		changed := g.changed
		g.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
	}
}

func (g *Gate) finish(id uint64) {
	g.mu.Lock()
	delete(g.active, id)
	if g.changed != nil {
		close(g.changed)
		g.changed = nil
	}
	g.mu.Unlock()
}

// Quiesce closes admission before waiting. Cancellation leaves it closed, so a
// failed maintenance attempt cannot claim quiescence or admit new work.
func (g *Gate) Quiesce(ctx context.Context) error {
	g.mu.Lock()
	g.closed = true
	for len(g.active) != 0 {
		if g.changed == nil {
			g.changed = make(chan struct{})
		}
		changed := g.changed
		var cancel []context.CancelFunc
		for _, active := range g.active {
			if active.cancel != nil {
				cancel = append(cancel, active.cancel)
			}
		}
		g.mu.Unlock()
		for _, stop := range cancel {
			stop()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
		g.mu.Lock()
	}
	g.mu.Unlock()
	return nil
}

func (g *Gate) Resume() {
	g.mu.Lock()
	g.closed = false
	if g.changed != nil {
		close(g.changed)
		g.changed = nil
	}
	g.mu.Unlock()
}
