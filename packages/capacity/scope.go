package capacity

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// UnavailableError means the broker evaluated a request but did not admit it.
// Schedulers may retry it; transport and cleanup errors are separate failures.
type UnavailableError struct{ Verdict Verdict }

func (e *UnavailableError) Error() string {
	return fmt.Sprintf("capacity admission %s: %s", e.Verdict.Kind, e.Verdict.Reason)
}

// Scope renews a claim while its owner is executing. Losing renewal cancels the
// work context. Cancellation never releases capacity early: the owner must reap
// its worker before calling Release. Failed releases can be retried.
type Scope struct {
	ctx context.Context
	// stopLoop cancels the renewal loop and any heartbeat in flight; the loop
	// treats that as a stop, never as a lost lease.
	stopLoop context.CancelFunc
	done     chan struct{}
	mu       sync.Mutex
	lease    RenewableLease
	close    func() error

	lostMu sync.Mutex
	lost   error
}

// scopeCleanupTimeout bounds release and connection cleanup. The ledger's
// writer lock can be held by another process for up to its SQLite busy timeout
// (10s) across several retries, so cleanup gets a window that outlives them,
// while an enclosing caller deadline still wins.
const scopeCleanupTimeout = 55 * time.Second

// AcquireScoped admits work against the shared ledger, renews the resulting
// lease while the owner executes, and owns the ledger connection until
// Release. It applies no waiting policy; the caller's scheduler owns admission
// retries. A refusal returns *UnavailableError.
func AcquireScoped(ctx context.Context, work Work) (*Scope, error) {
	broker, err := NewBroker(ctx, "")
	if err != nil {
		return nil, err
	}
	lease, verdict, err := broker.Admit(ctx, work)
	if err != nil || lease == nil {
		err = errors.Join(err, broker.Close())
		if err == nil {
			err = &UnavailableError{Verdict: verdict}
		}
		return nil, err
	}
	s := Maintain(ctx, lease)
	s.close = broker.Close
	return s, nil
}

// Maintain renews an already-owned CPU/RAM or GPU lease. The caller retains any
// enclosing broker connection until Release succeeds.
//
// A renewal that only TIMES OUT is retried every scopeRenewRetryInterval until
// two cadences have passed since the last confirmed renewal: the cadence is a
// third of the broker TTL, so the claim never lapses while retrying, and one
// slow ledger call (the admission lock is fleet-wide and other lifecycle
// commands hold it for tens of seconds) no longer cancels a long job. Any other
// renewal error cancels the work immediately.
func Maintain(ctx context.Context, lease RenewableLease) *Scope {
	interval := RecommendedLeaseHeartbeatInterval()
	return maintain(ctx, lease, interval, 2*interval)
}

// MaintainWithInterval supports leases with a shorter TTL than the shared
// broker's default. Invalid or overlong cadences use the recommended interval;
// the caller must choose a cadence shorter than the lease owner's TTL. Because
// that is the only promise, any renewal failure cancels the work immediately.
func MaintainWithInterval(ctx context.Context, lease RenewableLease, interval time.Duration) *Scope {
	if interval <= 0 || interval > RecommendedLeaseHeartbeatInterval() {
		interval = RecommendedLeaseHeartbeatInterval()
	}
	return maintain(ctx, lease, interval, 0)
}

// scopeRenewRetryInterval is the retry cadence while renewals time out.
var scopeRenewRetryInterval = 10 * time.Second

func maintain(ctx context.Context, lease RenewableLease, interval, staleBudget time.Duration) *Scope {
	ctx, cancel := context.WithCancelCause(ctx)
	loopCtx, stopLoop := context.WithCancel(ctx)
	s := &Scope{ctx: ctx, stopLoop: stopLoop, done: make(chan struct{}), lease: lease}
	go func() {
		defer close(s.done)
		lastRenewed := time.Now()
		timer := time.NewTimer(interval)
		defer timer.Stop()
		for {
			select {
			case <-loopCtx.Done():
				return
			case <-timer.C:
				beat, end := context.WithTimeout(loopCtx, 5*time.Second)
				err := lease.Heartbeat(beat)
				timedOut := beat.Err() != nil || errors.Is(err, context.DeadlineExceeded)
				end()
				if err == nil {
					lastRenewed = time.Now()
					timer.Reset(interval)
					continue
				}
				if loopCtx.Err() != nil {
					// Stopped or cancelled mid-heartbeat: the owner is finishing,
					// the lease was not lost.
					return
				}
				if timedOut && time.Since(lastRenewed) < staleBudget {
					timer.Reset(min(scopeRenewRetryInterval, interval))
					continue
				}
				err = fmt.Errorf("capacity renewal lost: %w", err)
				s.lostMu.Lock()
				s.lost = err
				s.lostMu.Unlock()
				cancel(err)
				return
			}
		}
	}()
	return s
}

func (s *Scope) Context() context.Context { return s.ctx }

// Lease returns the lease the scope renews, or nil once it has been released.
// A lease admitted with VRAM is also a GPULease, and every admitted lease is a
// ClaimedLease.
func (s *Scope) Lease() RenewableLease {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lease
}

// Lost returns the renewal failure that cancelled the work context, or nil if
// renewal has not been lost. Owners join it into their result: a context that
// merely reads "canceled" does not say the admission was revoked.
func (s *Scope) Lost() error {
	s.lostMu.Lock()
	defer s.lostMu.Unlock()
	return s.lost
}

// StopRenew stops and joins the heartbeat loop without releasing the claim.
// It is useful when a producer has exited but cleanup cannot be verified: the
// lease remains retained in the ledger while no caller goroutine is leaked.
// Release may still be called later after owner-verified cleanup.
func (s *Scope) StopRenew() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopRenewLocked()
}

func (s *Scope) stopRenewLocked() {
	if s.done == nil {
		return
	}
	s.stopLoop()
	<-s.done
	s.done = nil
}

// Release stops and joins renewal, then releases using bounded cleanup that
// survives caller cancellation. It is safe to retry after a ledger failure.
func (s *Scope) Release(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopRenewLocked()
	cleanup, cancel := detachedCleanupContext(ctx, scopeCleanupTimeout)
	defer cancel()
	if s.lease != nil {
		if err := s.lease.Release(cleanup); err != nil {
			return fmt.Errorf("release capacity: %w", err)
		}
		s.lease = nil
	}
	if s.close != nil {
		if err := s.close(); err != nil {
			return err
		}
		s.close = nil
	}
	return nil
}

// detachedCleanupContext ignores caller cancellation but retains an earlier
// caller deadline. Cleanup can finish after a canceled job, while an enclosing
// owner timeout still bounds how long the shared broker operation may run.
func detachedCleanupContext(ctx context.Context, max time.Duration) (context.Context, context.CancelFunc) {
	deadline := time.Now().Add(max)
	if callerDeadline, ok := ctx.Deadline(); ok && callerDeadline.Before(deadline) {
		deadline = callerDeadline
	}
	return context.WithDeadline(context.Background(), deadline)
}
