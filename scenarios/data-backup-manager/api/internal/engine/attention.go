package engine

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// Patience is how long a look at a repository may get nowhere. It is no limit
// on the whole: opening a large repository on a slow disk takes as long as it
// takes, and only a disk that no longer answers must not hold a run forever.
type Patience struct {
	// Quiet ends the command when its processes neither got anything done nor
	// waited for the disk for this long, as one does that waits for a lock.
	Quiet time.Duration
	// Blocked ends it when nothing came back from the disk for this long. A
	// disk that serves others first can keep a read waiting for a good while.
	// It is also the limit where what processes do can't be observed.
	Blocked time.Duration
}

// ForALook is the patience for commands that only look at a repository.
var ForALook = Patience{Quiet: 10 * time.Minute, Blocked: time.Hour}

type patienceKey struct{}

// WithPatience applies p to every command run under the returned context.
func WithPatience(ctx context.Context, p Patience) context.Context {
	return context.WithValue(ctx, patienceKey{}, p)
}

// errNoAnswer is a deadline to every caller: it says how the disk is, and
// nothing about what is stored there.
func errNoAnswer(after time.Duration) error {
	return fmt.Errorf("the destination did not answer for %s: %w", after, context.DeadlineExceeded)
}

// attention ends one running command when its patience is used up.
type attention struct {
	ctx      context.Context
	cancel   context.CancelCauseFunc
	watching sync.WaitGroup
}

// attend returns the context the command runs under.
func attend(ctx context.Context) (context.Context, *attention) {
	a := &attention{}
	a.ctx, a.cancel = context.WithCancelCause(ctx)
	return a.ctx, a
}

// to starts looking after a command that leads its own process group.
func (a *attention) to(group int) {
	if patience, ok := a.ctx.Value(patienceKey{}).(Patience); ok {
		a.watching.Go(func() { a.watch(patience, func() (activity, bool) { return processActivity(group) }) })
	}
}

func (a *attention) end() {
	a.cancel(nil)
	a.watching.Wait()
}

func (a *attention) watch(p Patience, look func() (activity, bool)) {
	tick := time.NewTicker(max(p.Quiet/20, time.Millisecond))
	defer tick.Stop()
	var last activity
	moved := time.Now()
	busy := moved // When it last got on or waited for the disk.
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-tick.C:
		}
		now, seen := look()
		switch {
		case seen && now.since(last, p.Quiet):
			last, moved, busy = now, time.Now(), time.Now()
		case !seen || now.onDisk:
			busy = time.Now()
		}
		if time.Since(busy) >= p.Quiet {
			a.cancel(errNoAnswer(p.Quiet))
			return
		}
		if time.Since(moved) >= p.Blocked {
			a.cancel(errNoAnswer(p.Blocked))
			return
		}
	}
}

// activity is what the processes of one command have done so far.
type activity struct {
	// processes identifies the ones that run now.
	processes uint64
	// fetched is what storage delivered to them, and read all they read, from
	// memory and the network too.
	fetched, read uint64
	computed      time.Duration
	// onDisk says that one of them waits for storage at this moment.
	onDisk bool
}

const (
	// leastRead and leastShare are more than a process needs that only waits:
	// its runtime looks around now and then, and so does whoever tries a lock
	// again and again.
	leastRead  = 1 << 20
	leastShare = 100
)

// since reports whether the processes got anything done after before.
func (a activity) since(before activity, quiet time.Duration) bool {
	return a.processes != before.processes || a.fetched != before.fetched ||
		a.read >= before.read+leastRead || a.computed >= before.computed+quiet/leastShare
}
