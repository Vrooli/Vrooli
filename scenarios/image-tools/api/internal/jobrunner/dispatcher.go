// Package jobrunner gives every registered tool the same admission,
// execution, release and cleanup boundaries in the durable job manager.
package jobrunner

import (
	"context"
	"errors"
	"fmt"
	"sync"

	internaljobs "image-tools/internal/jobs"
	"image-tools/internal/safety"
)

// ErrNoRunner is returned when a job is submitted for an operation that has no
// registered handler.
var ErrNoRunner = errors.New("jobrunner: no handler registered for operation")

// OpRunner executes one operation's work. It matches the internal/jobs.Runner
// shape so a handler can be the body of a job directly.
type OpRunner func(ctx context.Context, job internaljobs.Job, emit func(progress int, message string)) (internaljobs.Result, error)

// Dispatcher routes a job to the handler registered for its operation.
type Dispatcher struct {
	Decisions    *safety.Decisions
	mu           sync.RWMutex
	handlers     map[string]OpRunner
	admitters    map[string]internaljobs.Admitter
	defaultAdmit internaljobs.Admitter
}

// New returns an empty Dispatcher.
func New(defaultAdmission ...internaljobs.Admitter) *Dispatcher {
	d := &Dispatcher{handlers: make(map[string]OpRunner), admitters: make(map[string]internaljobs.Admitter)}
	if len(defaultAdmission) > 0 {
		d.defaultAdmit = defaultAdmission[0]
	}
	return d
}

// RegisterAdmission binds an operation's capacity policy to the shared
// scheduler. It is separate from dispatch so runners remain easy to compose.
func (d *Dispatcher) RegisterAdmission(operation string, admit internaljobs.Admitter) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, exists := d.admitters[operation]; exists {
		panic("jobrunner: duplicate admission for " + operation)
	}
	d.admitters[operation] = admit
}

func (d *Dispatcher) Admit(ctx context.Context, job internaljobs.Job) (internaljobs.Admission, error) {
	d.mu.RLock()
	admit := d.admitters[job.Operation]
	if admit == nil {
		admit = d.defaultAdmit
	}
	d.mu.RUnlock()
	if d.Decisions != nil {
		var err error
		ctx, err = d.Decisions.BeginJob(ctx, job.ID, job.Operation, job.Payload)
		if err != nil {
			return internaljobs.Admission{}, internaljobs.Kinded(internaljobs.FailureRefused, err)
		}
	}
	if admit == nil {
		return internaljobs.Admission{Context: ctx}, nil
	}
	// A compute admission can end its own context when it gives back
	// inference resources. Output checks still belong to the same job.
	if d.Decisions != nil {
		ctx = context.WithValue(ctx, releaseContextKey{}, ctx)
	}
	return admit(ctx, job)
}

type releaseContextKey struct{}

func releaseContext(ctx context.Context) (context.Context, context.CancelFunc) {
	job, ok := ctx.Value(releaseContextKey{}).(context.Context)
	if !ok || context.Cause(ctx) != context.Canceled {
		return ctx, func() {}
	}
	// Do not detach owner cancellation or extend the execution deadline.
	if deadline, timed := ctx.Deadline(); timed {
		return context.WithDeadline(job, deadline)
	}
	return job, func() {}
}

// Register binds an operation to its handler. A duplicate registration for the
// same operation is a wiring bug and panics at boot.
func (d *Dispatcher) Register(operation string, run OpRunner) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, dup := d.handlers[operation]; dup {
		panic(fmt.Sprintf("jobrunner: duplicate handler for operation %q", operation))
	}
	d.handlers[operation] = run
}

// Handles reports whether an operation has a registered handler. An operation
// that does is started from its persisted payload alone, which is what lets the
// job manager resume it in a later process.
func (d *Dispatcher) Handles(operation string) bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	_, ok := d.handlers[operation]
	return ok
}

// Operations returns the registered operation names (unordered).
func (d *Dispatcher) Operations() []string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	ops := make([]string, 0, len(d.handlers))
	for op := range d.handlers {
		ops = append(ops, op)
	}
	return ops
}

// Run implements internal/jobs.Runner: it looks up the handler for the job's
// operation and executes it, or returns ErrNoRunner.
func (d *Dispatcher) Run(ctx context.Context, job internaljobs.Job, emit func(progress int, message string)) (result internaljobs.Result, err error) {
	d.mu.RLock()
	run, ok := d.handlers[job.Operation]
	d.mu.RUnlock()
	if !ok {
		return internaljobs.Result{}, fmt.Errorf("%w: %q", ErrNoRunner, job.Operation)
	}
	if d.Decisions == nil {
		return run(ctx, job, emit)
	}
	if !d.Decisions.Started(ctx, job.ID, job.Operation) {
		var err error
		ctx, err = d.Decisions.BeginJob(ctx, job.ID, job.Operation, job.Payload)
		if err != nil {
			return internaljobs.Result{}, internaljobs.Kinded(internaljobs.FailureRefused, err)
		}
	}
	defer func() {
		if cleanup := d.Decisions.DiscardPending(ctx); cleanup != nil {
			err = errors.Join(err, cleanup)
		}
	}()
	result, err = run(ctx, job, emit)
	if err != nil {
		return result, err
	}
	var stop context.CancelFunc
	ctx, stop = releaseContext(ctx)
	defer stop()
	result.Meta, err = d.Decisions.FinishJob(ctx, result.Ref, result.Meta)
	if err != nil {
		return internaljobs.Result{}, internaljobs.Kinded(internaljobs.FailureRefused, err)
	}
	return result, nil
}

// WrapAdmission composes a preparation step before the operation's existing
// admission (including the default), preserving both lifetimes until the job
// finishes. Partial admissions are returned for the scheduler to release.
func (d *Dispatcher) WrapAdmission(operation string, before internaljobs.Admitter) {
	d.mu.Lock()
	defer d.mu.Unlock()
	next := d.admitters[operation]
	if next == nil {
		next = d.defaultAdmit
	}
	d.admitters[operation] = func(ctx context.Context, job internaljobs.Job) (internaljobs.Admission, error) {
		first, err := before(ctx, job)
		if err != nil || next == nil {
			return first, err
		}
		nextCtx := ctx
		if first.Context != nil {
			nextCtx = first.Context
		}
		second, err := next(nextCtx, job)
		result := second
		if result.Context == nil {
			result.Context = nextCtx
		}
		if first.Release != nil {
			releaseFirst, releaseSecond := first.Release, second.Release
			result.Release = func(cleanup context.Context) error {
				var secondErr error
				if releaseSecond != nil {
					secondErr = releaseSecond(cleanup)
				}
				return errors.Join(secondErr, releaseFirst(cleanup))
			}
			result.ReleaseRetryable = first.ReleaseRetryable && (second.Release == nil || second.ReleaseRetryable)
		}
		if len(first.Meta) != 0 {
			if result.Meta == nil {
				result.Meta = make(map[string]string)
			}
			for key, value := range first.Meta {
				if _, exists := result.Meta[key]; !exists {
					result.Meta[key] = value
				}
			}
		}
		return result, err
	}
}
