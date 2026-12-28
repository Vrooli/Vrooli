package foldercarry

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/vrooli/api-core/folders"
	"github.com/vrooli/platform-go/nodestate"
)

// defaultCheckRight is how soon a right that was taken away stops work that
// asks for nothing just then.
const defaultCheckRight = time.Second

var (
	errOnlyReadings = folders.Refuse(folders.ReasonNotAllowed, folders.OnlyReadings)
	// errStopped ends work that had begun while it was still allowed.
	errStopped = folders.Refuse(folders.ReasonNotAllowed, folders.Stopped)
	// errOnlyFilesFolder refuses a path outside the files folder, and ends work
	// on one that had begun.
	errOnlyFilesFolder = folders.Refuse(folders.ReasonNotAllowed, nodestate.LimitedHere+folders.OnlyFilesFolder)
)

// lostRight reports whether work ended because a right was taken away.
func lostRight(err error) bool {
	return errors.Is(err, errStopped) || errors.Is(err, errOnlyFilesFolder)
}

// right is something the person at this computer allows or not. It is asked for
// at every step, so a change counts without a restart.
type right struct {
	// denied asks. Nil means that it is allowed.
	denied func() bool
	// refused answers a new order, and stopped ends work under way.
	refused, stopped error
	// changed is called after the answer became another one.
	changed func()

	mu    sync.Mutex
	given context.Context // Ends when the right is taken away.
	end   context.CancelCauseFunc
}

func newRight(denied func() bool, refused, stopped error, changed func()) *right {
	r := &right{denied: denied, refused: refused, stopped: stopped, changed: changed}
	r.given, r.end = context.WithCancelCause(context.Background())
	return r
}

// check asks now. Without the right it returns refused.
func (r *right) check() error {
	r.mu.Lock()
	denied := r.denied != nil && r.denied()
	had := r.given.Err() == nil
	switch {
	case denied && had:
		r.end(r.stopped)
	case !denied && !had:
		r.given, r.end = context.WithCancelCause(context.Background())
	}
	r.mu.Unlock()
	if denied == had {
		r.changed()
	}
	if denied {
		return r.refused
	}
	return nil
}

// mayRead is check for a transfer that is under way.
func (r *right) mayRead() error {
	if r.check() != nil {
		return r.stopped
	}
	return nil
}

// last is the answer check gave last.
func (r *right) last() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.given.Err() == nil
}

// during returns a context that also ends, with stopped as its cause, when the
// right is taken away.
func (r *right) during(ctx context.Context) (context.Context, func()) {
	_ = r.check()
	r.mu.Lock()
	given := r.given
	r.mu.Unlock()
	ctx, cancel := context.WithCancelCause(ctx)
	stop := context.AfterFunc(given, func() { cancel(context.Cause(given)) })
	if given.Err() != nil {
		cancel(context.Cause(given)) // At once, not a moment later.
	}
	return ctx, func() { stop(); cancel(nil) }
}

// watch notices a change while nothing asks.
func (r *right) watch(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			_ = r.check()
		}
	}
}
