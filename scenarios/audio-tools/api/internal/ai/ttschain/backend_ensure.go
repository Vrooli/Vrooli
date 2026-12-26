package ttschain

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"audio-tools/internal/controlplane"
)

// BackendEnsurer is the narrow lifecycle seam used only after a local TTS
// endpoint fails its liveness check.
type BackendEnsurer interface {
	EnsureRunning(context.Context, string, func(context.Context) bool) error
}

const (
	ttsStartTimeout  = 60 * time.Second
	ttsStartCooldown = 20 * time.Second
)

// CLIBackendEnsurer starts only resources declared by the auto TTS catalog.
// Starts are single-flight and failed attempts are cooldown guarded per resource.
type CLIBackendEnsurer struct {
	control  *controlplane.Client
	mu       sync.Mutex
	inflight map[string]*ensureCall
	failures map[string]ensureFailure
	// startSlot bounds heavyweight model startup across different resources too.
	// Per-resource single-flight alone still permits Kale and Kokoro to load at once.
	startSlot chan struct{}
	allowed   map[string]struct{}
	now       func() time.Time
	start     func(context.Context, string) error
}

type ensureFailure struct {
	at  time.Time
	err error
}

type ensureCall struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	err     error
}

func NewCLIBackendEnsurer(allowedResources ...string) *CLIBackendEnsurer {
	return newCLIBackendEnsurer(controlplane.New(), allowedResources...)
}

func newCLIBackendEnsurer(c *controlplane.Client, allowedResources ...string) *CLIBackendEnsurer {
	return &CLIBackendEnsurer{
		control: c, allowed: resourceSet(allowedResources), inflight: map[string]*ensureCall{}, failures: map[string]ensureFailure{}, startSlot: make(chan struct{}, 1), now: time.Now,
		start: func(ctx context.Context, resource string) error {
			_, err := c.Run(ctx, "resource", "start", resource, "--no-reclaim")
			return err
		},
	}
}

// NewBackendEnsurerForTest injects the bounded start operation without a real
// control-plane process.
func NewBackendEnsurerForTest(start func(context.Context, string) error, allowedResources ...string) *CLIBackendEnsurer {
	return &CLIBackendEnsurer{
		control: controlplane.NewForTest("test-vrooli", nil), allowed: resourceSet(allowedResources), start: start,
		inflight: map[string]*ensureCall{}, failures: map[string]ensureFailure{}, startSlot: make(chan struct{}, 1), now: time.Now,
	}
}

func resourceSet(resources []string) map[string]struct{} {
	set := make(map[string]struct{}, len(resources))
	for _, resource := range resources {
		if resource != "" {
			set[resource] = struct{}{}
		}
	}
	return set
}

// CanAttemptStart reports whether a configured owner can receive an on-demand
// start. Admission still depends on the resource control plane.
func (e *CLIBackendEnsurer) CanAttemptStart(resource string) bool {
	if e == nil || e.control == nil || !e.control.Available() {
		return false
	}
	if _, allowed := e.allowed[resource]; !allowed {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	last, failed := e.failures[resource]
	return !failed || e.now().Sub(last.at) >= ttsStartCooldown
}

func (e *CLIBackendEnsurer) EnsureRunning(ctx context.Context, resource string, ready func(context.Context) bool) error {
	if e == nil {
		return fmt.Errorf("cannot start %q: TTS backend ensurer is not configured", resource)
	}
	if _, allowed := e.allowed[resource]; !allowed {
		return fmt.Errorf("TTS resource %q is not declared", resource)
	}
	if e.control == nil || !e.control.Available() {
		return fmt.Errorf("cannot start %q: vrooli binary not found on PATH", resource)
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		e.mu.Lock()
		if last, ok := e.failures[resource]; ok && e.now().Sub(last.at) < ttsStartCooldown {
			e.mu.Unlock()
			return last.err
		}
		call := e.inflight[resource]
		if call == nil {
			// Each request can leave independently. Keep the owner command
			// alive while any request still needs the resource.
			startCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
			call = &ensureCall{done: make(chan struct{}), cancel: cancel, waiters: 1}
			e.inflight[resource] = call
			e.mu.Unlock()
			go e.runStart(startCtx, resource, call, ready)
			return e.waitForStart(ctx, resource, call)
		}
		if call.waiters > 0 {
			call.waiters++
			e.mu.Unlock()
			return e.waitForStart(ctx, resource, call)
		}
		// The last waiter canceled this start. Wait for the owner command
		// to exit before attempting a fresh start for this request.
		e.mu.Unlock()
		select {
		case <-call.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (e *CLIBackendEnsurer) waitForStart(ctx context.Context, resource string, call *ensureCall) error {
	select {
	case <-call.done:
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return call.err
	case <-ctx.Done():
		e.mu.Lock()
		if e.inflight[resource] == call {
			call.waiters--
			if call.waiters == 0 {
				call.cancel()
			}
		}
		e.mu.Unlock()
		return ctx.Err()
	}
}

func (e *CLIBackendEnsurer) runStart(ctx context.Context, resource string, call *ensureCall, ready func(context.Context) bool) {
	defer call.cancel()
	var err error
	attempted := false
	select {
	case e.startSlot <- struct{}{}:
		// If cancellation and the available slot become ready together, select
		// may choose either case. Recheck cancellation before invoking the
		// control plane so canceled requests never start heavyweight runtimes.
		// The backend may have become ready while this caller queued for the
		// slot. Recheck liveness instead of caching an earlier start success.
		if err = ctx.Err(); err == nil {
			isReady := ready(ctx)
			if err = ctx.Err(); err == nil && !isReady {
				attempted = true
				cctx, cancel := context.WithTimeout(ctx, ttsStartTimeout)
				err = e.start(cctx, resource)
				if cctx.Err() != nil {
					err = cctx.Err()
				}
				cancel()
			}
		}
		<-e.startSlot
	case <-ctx.Done():
		err = ctx.Err()
	}
	e.mu.Lock()
	call.err = err
	delete(e.inflight, resource)
	// Cancellation says nothing about backend health. A successful start
	// also cannot prevent another attempt after the backend has stopped.
	if err == nil {
		delete(e.failures, resource)
	} else if attempted && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		e.failures[resource] = ensureFailure{at: e.now(), err: err}
	}
	close(call.done)
	e.mu.Unlock()
}
