package phone

import (
	"context"
	"time"
)

// ReaderSyncMinInterval is the shortest interval a background reader sync will
// honour. It bounds how often the control plane asks the node to run the
// reader, so a misconfigured interval can never spin.
const ReaderSyncMinInterval = 15 * time.Second

// ReaderSyncLoop runs SyncService.Sync on an interval so phone-delivered codes
// arrive without a caller. It is off unless the operator configures an
// interval, and it never spins: each tick waits for the previous sync to finish
// and an interval shorter than ReaderSyncMinInterval is clamped up.
type ReaderSyncLoop struct {
	Sync     SyncService
	Interval time.Duration
	// Allowed optionally gates a tick on the installation policy. A nil gate
	// allows every tick; an error or false skips it.
	Allowed func(context.Context) (bool, error)
	// AccountID optionally pins the account; empty uses the single registered one.
	AccountID string
	Limit     int
	// Log receives a one-line summary per tick. It is never given a message body
	// or a code.
	Log func(format string, args ...any)
}

func (l ReaderSyncLoop) log(format string, args ...any) {
	if l.Log != nil {
		l.Log(format, args...)
	}
}

// Run drives the loop until ctx is cancelled. It is meant to run in its own
// goroutine and returns when the context ends.
func (l ReaderSyncLoop) Run(ctx context.Context) {
	interval := l.Interval
	if interval < ReaderSyncMinInterval {
		interval = ReaderSyncMinInterval
	}
	if !l.Sync.Configured() {
		l.log("phone reader sync disabled: %v", ErrReaderSyncUnconfigured)
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			l.tick(ctx)
		}
	}
}

func (l ReaderSyncLoop) tick(ctx context.Context) {
	if l.Allowed != nil {
		allowed, err := l.Allowed(ctx)
		if err != nil {
			l.log("phone reader sync skipped: policy check failed: %v", err)
			return
		}
		if !allowed {
			return
		}
	}
	// Bound one tick so a slow node cannot pile up work behind the ticker.
	timeout := l.Sync.Timeout
	if timeout <= 0 {
		timeout = ReaderSyncDefaultTimeout
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout+5*time.Second)
	defer cancel()
	result, err := l.Sync.Sync(callCtx, l.AccountID, l.Limit)
	if err != nil {
		l.log("phone reader sync failed: %v", err)
		return
	}
	l.log("phone reader sync: read=%d captured=%d duplicate=%d node=%s", result.MessagesRead, result.MessagesIngested, result.MessagesDuplicate, result.NodeID)
}
