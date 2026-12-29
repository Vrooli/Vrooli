// Package sttbackend provides on-demand recovery of a down STT backend resource
// (plan L1 — the 2026-06-29 incident fix). audio-tools is the only consumer of
// its local STT backends, so when whisper (and its :8090 activity-edge companion)
// is torn down, a restart of audio-tools does NOT re-ensure it — the optional
// dependency defaults to skip. The next transcribe then hits connection-refused
// and, before this package, returned the raw transport error with no recovery.
//
// Ensurer closes that gap: on a backend-down transcribe, the STT pipeline asks
// the Ensurer to bring the backing resource up (the sanctioned
// `vrooli resource start <resource>`), then retries the request once. It is:
//
//   - single-flighted per resource — N concurrent transcribes that all hit the
//     down backend trigger at most ONE `resource start`;
//   - cooldown-guarded — repeated failures within a short window return the
//     cached result instead of thrashing the lifecycle;
//   - allowlisted — only resources in the STT engine manifest are ever
//     started; never an arbitrary name.
//
// It is best-effort and bounded: a missing vrooli binary or a start timeout
// surfaces as an error the caller maps to a typed, user-actionable message — it
// never blocks the request unboundedly.
package sttbackend

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"audio-tools/internal/controlplane"
)

// ErrResourceNotAllowed is returned when EnsureRunning is asked to start a
// resource outside the STT-backend allowlist (defence-in-depth).
var ErrResourceNotAllowed = errors.New("resource is not a declared STT backend")

// DefaultEnsureTimeout bounds a single `vrooli resource start` so a hung
// lifecycle never blocks a transcribe indefinitely; on timeout the caller maps
// the failure to a typed "backend could not be started" error.
const DefaultEnsureTimeout = 60 * time.Second

// DefaultCooldown suppresses repeated start attempts for a resource within this
// window after an attempt completes — so a backend that is genuinely down (or
// slow to come up) does not get a fresh `resource start` on every queued
// transcribe.
const DefaultCooldown = 20 * time.Second

// Ensurer brings a down STT backend resource back up on demand. The nil Ensurer
// is never used in production; callers gate on a non-nil seam.
type Ensurer interface {
	// EnsureRunning starts the named backend resource if it is not already
	// running, returning nil once the start command succeeds (or was recently
	// attempted successfully). Returns a non-nil error when the resource is not
	// allowlisted or the start failed/timed out.
	EnsureRunning(ctx context.Context, resource string) error
}

// CLIEnsurer is the production Ensurer. It shells the sanctioned
// `vrooli resource start <resource> --no-reclaim` so a transcription cannot
// reclaim capacity from other workloads.
type CLIEnsurer struct {
	controlPlane     *controlplane.Client
	allowedResources map[string]struct{}
	// now is the clock seam (tests inject a fake to exercise the cooldown).
	now func() time.Time

	timeout  time.Duration
	cooldown time.Duration

	mu       sync.Mutex
	inflight map[string]*ensureCall
	last     map[string]ensureOutcome
}

type ensureCall struct {
	done chan struct{}
	err  error
}

type ensureOutcome struct {
	at  time.Time
	err error
}

// NewCLIEnsurer resolves the vrooli binary once at startup and accepts the
// resource allowlist projected from the STT engine manifest by bootstrap.
// An empty list fails closed.
func NewCLIEnsurer(resources []string) *CLIEnsurer {
	allowed := make(map[string]struct{}, len(resources))
	for _, resource := range resources {
		if resource != "" {
			allowed[resource] = struct{}{}
		}
	}
	return &CLIEnsurer{
		controlPlane:     controlplane.New(),
		allowedResources: allowed,
		now:              time.Now,
		timeout:          DefaultEnsureTimeout,
		cooldown:         DefaultCooldown,
		inflight:         map[string]*ensureCall{},
		last:             map[string]ensureOutcome{},
	}
}

// EnsureRunning implements Ensurer with single-flight + cooldown + allowlist.
func (e *CLIEnsurer) EnsureRunning(ctx context.Context, resource string) error {
	if _, ok := e.allowedResources[resource]; !ok {
		return fmt.Errorf("%w: %q", ErrResourceNotAllowed, resource)
	}
	if e.controlPlane == nil || !e.controlPlane.Available() {
		return fmt.Errorf("cannot start %q: vrooli binary not found on PATH", resource)
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	e.mu.Lock()
	// Cooldown: within the window after the last attempt, return its cached result
	// rather than re-shelling. A recent SUCCESS means the resource is (being)
	// started; a recent FAILURE means stop hammering the lifecycle.
	if out, ok := e.last[resource]; ok && e.since(out.at) < e.cooldown {
		e.mu.Unlock()
		return out.err
	}
	// The first stream has the same wait budget as every other stream.
	// Its admission deadline must not kill a shared cold start or put a
	// canceled caller's error into the resource cooldown.
	call := e.inflight[resource]
	if call == nil {
		call = &ensureCall{done: make(chan struct{})}
		e.inflight[resource] = call
		go e.start(resource, call)
	}
	e.mu.Unlock()

	select {
	case <-call.done:
		return call.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// A start is owned by the resource, with its own finite deadline. No
// request audio, credentials or cancellation state enters the worker.
func (e *CLIEnsurer) start(resource string, call *ensureCall) {
	ctx, cancel := context.WithTimeout(context.Background(), e.timeout)
	defer cancel()
	_, err := e.controlPlane.Run(ctx, "resource", "start", resource, "--no-reclaim")
	if err != nil {
		err = fmt.Errorf("vrooli resource start %s: %w", resource, err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	call.err = err
	delete(e.inflight, resource)
	e.last[resource] = ensureOutcome{at: e.now(), err: err}
	close(call.done)
}

func (e *CLIEnsurer) since(at time.Time) time.Duration {
	now := time.Now
	if e.now != nil {
		now = e.now
	}
	return now().Sub(at)
}
