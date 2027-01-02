package jobs

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"
)

// One attempt owns its dispatch slot until all admission cleanup has finished.
// A reroute can change the queued lane before this attempt returns its slot.
func (m *Manager) execute(entry *jobEntry, lane Lane) {
	defer m.wg.Done()
	defer m.finishedSlot(entry, lane)
	ctx, cancel := context.WithCancel(m.baseCtx)
	defer cancel()
	request := valueOverlayContext{Context: ctx, values: entry.routeValues}
	job, started, err := m.beginAttempt(entry, cancel)
	if !started {
		return
	}
	if err != nil {
		m.complete(entry, Result{}, err, request.Err() != nil)
		return
	}

	report := func(progress int, message string) { m.admissionProgress(entry, progress, message) }
	admission, err := m.acquire(WithAdmissionProgress(request, report), job)
	if admission.Context == nil {
		admission.Context = request
	}
	result, err := m.perform(entry, job, request, admission.Context, err)
	err = m.settleAdmission(request, admission, &result, err)
	canceled := request.Err() != nil
	if (err != nil || canceled) && !errors.Is(err, ErrReleaseFailed) && m.requeue(entry, result.Ref, err, canceled) {
		return
	}
	m.complete(entry, result, err, canceled)
}

// The queue lock always comes before the entry lock. If a pause beat the
// scheduler, return the untouched entry without holding both in reverse.
func (m *Manager) beginAttempt(entry *jobEntry, cancel context.CancelFunc) (Job, bool, error) {
	entry.mu.Lock()
	if entry.job.State.Terminal() {
		entry.mu.Unlock()
		return Job{}, false, nil
	}
	if m.draining.Load() || scheduledLater(entry.job, m.clock.Now()) {
		entry.mu.Unlock()
		m.mu.Lock()
		m.pending = append(m.pending, entry)
		m.mu.Unlock()
		return Job{}, false, nil
	}
	defer entry.mu.Unlock()
	entry.cancel = cancel
	if entry.job.Meta[scheduleKey] != "" {
		entry.job.Meta = maps.Clone(entry.job.Meta)
		delete(entry.job.Meta, scheduleKey)
	}
	// A recheck is part of the same wait. Keep the last measured reason
	// visible until admission makes progress, changes route or ends.
	message := "preparing"
	if entry.job.Meta[MetaCapacityWait] == "true" {
		message = entry.job.Message
	}
	err := m.transitionLocked(entry, StateAdmitting, message)
	// A previous refusal is presentation state, never an input to the
	// next admission or its runner.
	attempt := entry.job
	attempt.clearCapacityWait()
	attempt.Message = "preparing"
	return attempt, true, err
}

// Only a durable transition to running starts the execution clock. Request
// cancellation, lease loss and the runner's deadline have different causes.
func (m *Manager) perform(entry *jobEntry, job Job, request, admitted context.Context, err error) (Result, error) {
	if err == nil && admitted.Err() == nil {
		err = m.startRunning(entry)
	}
	if err != nil || admitted.Err() != nil {
		return Result{}, withAdmissionCause(request, admitted, err)
	}
	run := entry.runner
	if run == nil {
		run = m.runner
	}
	ctx := admitted
	if job.ExecutionTimeoutSeconds > 0 {
		var stop context.CancelFunc
		ctx, stop = context.WithTimeout(admitted, time.Duration(job.ExecutionTimeoutSeconds)*time.Second)
		defer stop()
	}
	result, err := runSafely(ctx, job, func(n int, message string) { m.progress(entry, n, message) }, run)
	if ownerReleased(err, request, ctx) {
		return result, nil
	}
	return result, executionError(err, request, admitted, ctx)
}

func executionError(err error, request, admitted, run context.Context) error {
	if run.Err() != nil && cancellationExplainsFailure(err, request, run) {
		err = errors.Join(err, run.Err())
		if errors.Is(run.Err(), context.DeadlineExceeded) && admitted.Err() == nil {
			err = errors.Join(err, ErrExecutionTimeLimit)
		}
	}
	return withAdmissionCause(request, admitted, err)
}

func withAdmissionCause(request, admitted context.Context, err error) error {
	if cause := context.Cause(admitted); admitted.Err() != nil && cancellationExplainsFailure(err, request, admitted) && !errors.Is(err, cause) {
		return errors.Join(err, cause)
	}
	return err
}

// Release may add evidence. Capture it only after the release completes.
// Unconfirmed TTL-backed ledger entries can accompany successful work. A
// leaked worker or file, a canceled job or a failed run cannot use that rule.
func (m *Manager) settleAdmission(request context.Context, a Admission, result *Result, runErr error) error {
	releaseErr := m.releaseAdmission(a)
	if len(a.Meta) > 0 {
		result.Meta = mergeMeta(result.Meta, a.Meta)
	}
	if releaseErr == nil {
		return runErr
	}
	if runErr != nil || request.Err() != nil || !a.ReleaseRetryable || errors.Is(releaseErr, ErrReleaseLeaksWork) {
		return errors.Join(runErr, ErrReleaseFailed, fmt.Errorf("release job capacity: %w", releaseErr))
	}
	// A runner may retain its own result map. Add the warning to our copy.
	original := result.Meta
	result.Meta = map[string]string{}
	maps.Copy(result.Meta, original)
	switch result.Meta[MetaCapacityRelease] {
	case "", "released":
		result.Meta[MetaCapacityRelease] = "unconfirmed"
	}
	if result.Meta[MetaCapacityReleaseWarning] == "" {
		result.Meta[MetaCapacityReleaseWarning] = releaseErr.Error()
	}
	return nil
}

// A warm worker may release a reservation before the final review.
// Only a successful run with a live request and a plain cancellation matches.
func ownerReleased(runErr error, requestCtx, admitted context.Context) bool {
	return runErr == nil && requestCtx.Err() == nil && admitted.Err() != nil &&
		errors.Is(admitted.Err(), context.Canceled) && context.Cause(admitted) == context.Canceled
}

// Keep an existing failure visible when releasing the worker canceled its
// context. A canceled request, a deadline or a lost lease still matters.
func cancellationExplainsFailure(runErr error, requestCtx, admitted context.Context) bool {
	if runErr == nil {
		return true
	}
	return requestCtx.Err() != nil || !errors.Is(context.Cause(admitted), context.Canceled)
}

func runSafely(ctx context.Context, job Job, emit func(int, string), run Runner) (result Result, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("job runner panicked: %v", recovered)
		}
	}()
	return run(ctx, job, emit)
}

// startRunning moves an admitted job to running unless a re-route has claimed
// it. The claim and this check share entry.mu, so a job is either moved or run,
// never both.
func (m *Manager) startRunning(entry *jobEntry) error {
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.move != nil {
		return errAdmissionRerouted
	}
	if (m.draining.Load() || entry.pause) && !entry.job.State.Terminal() && m.entryResumable(entry) {
		// Admitted just as the drain began: do not start computing.
		entry.pause = true
		return errPausedForDrain
	}
	// Preparation can have its own progress (e.g. downloading a model).
	// That percentage says nothing about the computation being started.
	entry.job.Progress = 0
	return m.transitionLocked(entry, StateRunning, "started")
}

// releaseAttemptTimeout bounds one Release call; releaseRetryBudget bounds the
// retries of a ReleaseRetryable admission. Host capacity mutations serialize on
// one fleet-wide admission lock that other scenarios' lifecycle commands can
// hold for tens of seconds, so a single short attempt discarded finished work.
var (
	releaseAttemptTimeout = 10 * time.Second
	releaseRetryBudget    = 2 * time.Minute
	releaseRetryBackoff   = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 15 * time.Second}
)

func (m *Manager) releaseAdmission(admission Admission) error {
	if admission.Release == nil {
		return nil
	}
	base := context.WithoutCancel(admission.Context)
	deadline := time.Now().Add(releaseRetryBudget)
	for attempt := 0; ; attempt++ {
		cleanup, stop := context.WithTimeout(base, releaseAttemptTimeout)
		err := admission.Release(cleanup)
		stop()
		if err == nil || !admission.ReleaseRetryable {
			return err
		}
		wait := releaseRetryBackoff[min(attempt, len(releaseRetryBackoff)-1)]
		if time.Now().Add(wait).After(deadline) {
			return err
		}
		time.Sleep(wait)
	}
}
