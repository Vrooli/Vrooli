package jobs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"image-tools/internal/access"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
)

// The scheduler and the callers that own pending writes share one lifetime.
// Close seals registration under the same lock before waiting for them all.
func (m *Manager) beginWrite() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.started {
		return false
	}
	m.wg.Add(1)
	return true
}

func (m *Manager) newJob(ctx context.Context, spec Spec) Job {
	return Job{
		Owner:                   access.Owner(ctx),
		Caller:                  access.Caller(ctx),
		ID:                      uuid.NewString(),
		Operation:               spec.Operation,
		Lane:                    normalizeLane(spec.Lane),
		Priority:                normalizePriority(spec.Priority),
		State:                   StateQueued,
		Payload:                 spec.Payload,
		ClientOperationID:       spec.ClientOperationID,
		RequestFingerprint:      spec.RequestFingerprint,
		TestMode:                database.IsTestMode(ctx),
		ExecutionTimeoutSeconds: spec.ExecutionTimeoutSeconds,
		EstimatedSeconds:        spec.EstimatedSeconds,
		CreatedAt:               m.clock.Now(),
	}
}

func (m *Manager) submissionRoute(ctx context.Context) (context.Context, error) {
	// Copy only identity and the pinned lease. Retaining arbitrary request values
	// here would keep closed transports and multipart payloads alive in the queue.
	routeValues := access.WithCaller(access.WithOwner(m.baseCtx, access.Owner(ctx)), access.Caller(ctx))
	if database.IsTestMode(ctx) {
		routeValues = database.WithTestMode(routeValues)
		if pinner, ok := m.st.db.(testPoolPinner); ok {
			leaseID := pinner.ActiveLeaseID()
			if leaseID == "" {
				return nil, fmt.Errorf("jobs: test-mode submission requires an active database lease")
			}
			var err error
			routeValues, err = pinner.PinTestPool(routeValues, leaseID)
			if err != nil {
				return nil, fmt.Errorf("jobs: pin test database lease: %w", err)
			}
		}
	}
	return routeValues, nil
}

// lookupRetry uses the same owner partition and fingerprint before insertion
// and after a competing submission wins the unique key.
func (m *Manager) lookupRetry(ctx context.Context, job Job) (Job, error) {
	prior, err := m.st.getByClientOperation(ctx, job.ClientOperationID)
	if err != nil {
		return Job{}, err
	}
	if prior.RequestFingerprint != job.RequestFingerprint {
		return Job{}, ErrIdempotencyConflict
	}
	return prior, nil
}

func (m *Manager) persistSubmission(ctx context.Context, job Job) (Job, bool, error) {
	keyed := job.ClientOperationID != ""
	if keyed {
		if job.RequestFingerprint == "" {
			return Job{}, false, ErrIdempotencyConflict
		}
		prior, err := m.lookupRetry(ctx, job)
		if !errors.Is(err, sql.ErrNoRows) {
			return prior, false, err
		}
	}
	err := m.st.insert(ctx, job)
	if err == nil {
		return job, true, nil
	}
	if keyed {
		prior, lookupErr := m.lookupRetry(ctx, job)
		if lookupErr == nil || errors.Is(lookupErr, ErrIdempotencyConflict) {
			return prior, false, lookupErr
		}
	}
	return Job{}, false, err
}

// Submit persists a job and places it in the shared priority queue.
func (m *Manager) Submit(ctx context.Context, spec Spec) (Job, error) {
	return m.submit(ctx, spec, nil)
}

// SubmitTask routes an inline domain operation through the same scheduler.
// The closure is server-owned until completion, just like the configured runner.
func (m *Manager) SubmitTask(ctx context.Context, spec Spec, run Runner) (Job, error) {
	if run == nil {
		return Job{}, errors.New("jobs: task runner is required")
	}
	return m.submit(ctx, spec, run)
}

func (m *Manager) submit(ctx context.Context, spec Spec, run Runner) (Job, error) {
	if !m.beginWrite() {
		return Job{}, ErrNotStarted
	}
	defer m.wg.Done()
	routeValues, err := m.submissionRoute(ctx)
	if err != nil {
		return Job{}, err
	}
	job, created, err := m.persistSubmission(routeValues, m.newJob(ctx, spec))
	if !created {
		return job, err
	}
	m.changed(job)
	entry := &jobEntry{job: job, routeValues: routeValues, done: make(chan struct{}), runner: run}
	m.mu.Lock()
	if !m.started || m.baseCtx.Err() != nil {
		m.mu.Unlock()
		_ = m.transition(entry, StateCanceled, "server shutting down")
		m.finish(entry)
		return job, nil
	}
	if len(m.pending) >= queueCapacity {
		m.mu.Unlock()
		entry.job.Error = "scheduler queue is full"
		_ = m.transition(entry, StateFailed, entry.job.Error)
		m.finish(entry)
		return Job{}, ErrQueueFull
	}
	m.entries[job.ID] = entry
	m.pending = append(m.pending, entry)
	m.mu.Unlock()
	m.signal()
	return job, nil
}

// RecordContext publishes an inline edit through the same durable record and
// activity observer as queued work. The owner and routing survive disconnect.
func (m *Manager) RecordContext(ctx context.Context, spec Spec, resultRef string, runErr error) (Job, error) {
	if !m.beginWrite() {
		return Job{}, ErrNotStarted
	}
	defer m.wg.Done()
	job := m.newJob(ctx, spec)
	job.Meta = spec.Meta
	now := job.CreatedAt
	job.StartedAt, job.FinishedAt = &now, &now
	job.Progress = 100
	if runErr != nil {
		job.State = StateFailed
		job.Error = runErr.Error()
		job.Meta = mergeMeta(job.Meta, failureMeta(runErr))
		job.Progress = 0
	} else {
		job.State = StateSucceeded
		job.ResultRef = resultRef
	}
	if err := m.st.insert(context.WithoutCancel(ctx), job); err != nil {
		return Job{}, err
	}
	m.changed(job)
	if m.onComplete != nil {
		m.onComplete(job)
	}
	return job, nil
}
