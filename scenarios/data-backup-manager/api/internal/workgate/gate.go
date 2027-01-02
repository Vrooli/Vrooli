// Package workgate owns DBM snapshot-work admission across requests, schedulers,
// and detached workers.
package workgate

import (
	"context"
	"errors"
	"strconv"
	"sync"

	"github.com/vrooli/api-core/lifecycle"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

var ErrClosed = errors.New("backup and restore admission is closed for maintenance")

type Gate struct {
	// Pause ends work that is repeated by itself later, until resume is called.
	// A restart would otherwise wait for hours of reading.
	Pause  func() (resume func())
	resume func()
	mu     sync.Mutex
	closed bool
	next   uint64
	active map[*Ticket]workItem
	empty  chan struct{}
}

type workItem struct{ Id, Kind, Status string }

type Ticket struct{ gate *Gate }

type ticketKey struct{}

// Admit reserves a slot before work is persisted or queued. A child can
// continue an admitted operation while the fence is closed, provided its
// parent's ticket is still live. This lets a queued drill start its restore.
func (g *Gate) Admit(ctx context.Context, kind string) (*Ticket, error) {
	if g == nil {
		return nil, nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	parent, _ := ctx.Value(ticketKey{}).(*Ticket)
	if _, active := g.active[parent]; g.closed && !active {
		return nil, ErrClosed
	}
	if len(g.active) == 0 {
		g.active = make(map[*Ticket]workItem)
		g.empty = make(chan struct{})
	}
	g.next++
	t := &Ticket{gate: g}
	g.active[t] = workItem{Id: strconv.FormatUint(g.next, 10), Kind: kind, Status: "admitting"}
	return t, nil
}

// Queue records the durable job identity before the executor can take it.
func (t *Ticket) Queue(id string) {
	if t == nil {
		return
	}
	t.gate.mu.Lock()
	defer t.gate.mu.Unlock()
	item := t.gate.active[t]
	item.Id, item.Status = id, "queued"
	t.gate.active[t] = item
}

func (t *Ticket) Start(ctx context.Context) context.Context {
	if t == nil {
		return ctx
	}
	t.gate.mu.Lock()
	defer t.gate.mu.Unlock()
	item := t.gate.active[t]
	item.Status = "running"
	t.gate.active[t] = item
	return context.WithValue(ctx, ticketKey{}, t)
}

// Abort releases failed admission. A successfully queued job is owned by its
// worker, which calls Done after the entire worker body and its cleanup return.
func (t *Ticket) Abort() { t.finish(true) }

func (t *Ticket) Done() { t.finish(false) }

func (t *Ticket) finish(admissionOnly bool) {
	if t == nil {
		return
	}
	g := t.gate
	g.mu.Lock()
	defer g.mu.Unlock()
	item, active := g.active[t]
	if !active || (admissionOnly && item.Status != "admitting") {
		return
	}
	delete(g.active, t)
	if len(g.active) == 0 {
		close(g.empty)
	}
}

func (g *Gate) snapshot(context.Context) (lifecycle.Inventory, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	result := lifecycle.Inventory{Complete: true, Remaining: int32(len(g.active))}
	for _, item := range g.active {
		result.Work = append(result.Work, &common.LifecycleWorkItem{Id: item.Id, Kind: item.Kind, Status: item.Status})
	}
	return result, nil
}

func (g *Gate) drain(ctx context.Context) error {
	g.mu.Lock()
	g.closed = true
	empty, idle := g.empty, len(g.active) == 0
	if g.Pause != nil && g.resume == nil {
		g.resume = g.Pause()
	}
	g.mu.Unlock()
	if idle {
		return ctx.Err()
	}
	select {
	case <-empty:
		return ctx.Err()
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Hooks drains DBM work before stopping existing background monitors, whose
// cancellation contexts may also belong to an admitted migration. The
// provider serializes quiesce and resume calls.
func (g *Gate) Hooks(monitors lifecycle.Hooks) lifecycle.Hooks {
	var stopAttempted, stopped bool
	return lifecycle.Hooks{
		Snapshot: g.snapshot,
		Quiesce: func(ctx context.Context) error {
			if err := g.drain(ctx); err != nil {
				return err
			}
			stopAttempted = true
			if err := monitors.Quiesce(ctx); err != nil {
				return err
			}
			stopped = true
			return nil
		},
		Resume: func(ctx context.Context) error {
			if stopAttempted {
				if !stopped {
					if err := monitors.Quiesce(ctx); err != nil {
						return err
					}
					stopped = true
				}
				if err := monitors.Resume(ctx); err != nil {
					return err
				}
				stopAttempted, stopped = false, false
			}
			g.mu.Lock()
			g.closed = false
			if g.resume != nil {
				g.resume()
				g.resume = nil
			}
			g.mu.Unlock()
			return nil
		},
	}
}
