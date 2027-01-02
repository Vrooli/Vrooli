package recovery

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
)

// DefaultSessionReconcileInterval limits recovery load while ensuring a
// terminal execution cannot hold driver capacity until its idle TTL expires.
const DefaultSessionReconcileInterval = time.Minute

// DefaultSessionTerminalGrace gives normal close/release cleanup a short
// opportunity to finish before recovery force-closes the orphan.
const DefaultSessionTerminalGrace = 15 * time.Second

// DefaultSoakOrphanGrace bounds cleanup for the out-of-band audio-tools soak.
// That workflow is server-owned rather than represented by a Test Genie
// execution row, so last activity is its only durable liveness signal.
const DefaultSoakOrphanGrace = 5 * time.Minute

const audioToolsSoakWorkflowID = "audio-tools-long-form-dictation-soak"

type sessionInventory interface {
	ListObservedSessions(context.Context) ([]driver.ObservedSession, error)
	ForceCloseSession(context.Context, string, string, string) error
}

type executionLookup interface {
	GetExecution(context.Context, uuid.UUID) (*database.ExecutionIndex, error)
}

// SessionReconciler force-closes only sessions whose owner has reached a
// terminal state and has remained terminal past the grace period.
type SessionReconciler struct {
	driver   sessionInventory
	repo     executionLookup
	log      *logrus.Logger
	grace    time.Duration
	interval time.Duration
	now      func() time.Time
}

type SessionReconcileResult struct {
	Observed int
	Closed   int
	Skipped  int
}

type SessionReconcilerOption func(*SessionReconciler)

func WithSessionTerminalGrace(grace time.Duration) SessionReconcilerOption {
	return func(r *SessionReconciler) {
		if grace >= 0 {
			r.grace = grace
		}
	}
}

func WithSessionReconcileInterval(interval time.Duration) SessionReconcilerOption {
	return func(r *SessionReconciler) {
		if interval > 0 {
			r.interval = interval
		}
	}
}

func newSessionReconciler(driverClient sessionInventory, repo executionLookup, log *logrus.Logger, opts ...SessionReconcilerOption) *SessionReconciler {
	r := &SessionReconciler{driver: driverClient, repo: repo, log: log, grace: DefaultSessionTerminalGrace, interval: DefaultSessionReconcileInterval, now: time.Now}
	for _, opt := range opts {
		opt(r)
	}
	return r
}

// NewSessionReconciler builds the recovery worker over the canonical session broker.
func NewSessionReconciler(broker sessionInventory, repo database.Repository, log *logrus.Logger, opts ...SessionReconcilerOption) *SessionReconciler {
	return newSessionReconciler(broker, repo, log, opts...)
}

// ReconcileOnce performs one bounded, idempotent recovery pass.
func (r *SessionReconciler) ReconcileOnce(ctx context.Context) (SessionReconcileResult, error) {
	sessions, err := r.driver.ListObservedSessions(ctx)
	if err != nil {
		return SessionReconcileResult{}, fmt.Errorf("list driver sessions: %w", err)
	}
	result := SessionReconcileResult{Observed: len(sessions)}
	for index, session := range sessions {
		if err := ctx.Err(); err != nil {
			// Keep the partial accounting exact while avoiding more owner reads or
			// force-close attempts after shutdown has canceled this recovery pass.
			result.Skipped += len(sessions) - index
			return result, err
		}
		// Recovery may force-close only a complete, durable lease identity. A
		// missing session or lease ID cannot be repaired by guessing from the
		// execution row, and must not reach the driver's administrative close.
		if strings.TrimSpace(session.ID) == "" || strings.TrimSpace(session.OwnerExecutionID) == "" || strings.TrimSpace(session.LeaseID) == "" {
			result.Skipped++
			continue
		}
		ownerID, err := uuid.Parse(session.OwnerExecutionID)
		if err != nil {
			if r.reconcileOrphanedSoak(ctx, session, &result) {
				continue
			}
			result.Skipped++
			continue
		}
		execution, err := r.repo.GetExecution(ctx, ownerID)
		if ctxErr := ctx.Err(); ctxErr != nil {
			result.Skipped += len(sessions) - index
			return result, ctxErr
		}
		if err != nil || execution == nil {
			if r.reconcileOrphanedSoak(ctx, session, &result) {
				continue
			}
			result.Skipped++
			continue
		}
		if !database.IsTerminalStatus(execution.Status) {
			result.Skipped++
			continue
		}
		terminalAt := execution.UpdatedAt
		if execution.CompletedAt != nil {
			terminalAt = *execution.CompletedAt
		}
		if r.now().Before(terminalAt.Add(r.grace)) {
			result.Skipped++
			continue
		}
		if err := ctx.Err(); err != nil {
			result.Skipped += len(sessions) - index
			return result, err
		}
		if err := r.driver.ForceCloseSession(ctx, session.ID, session.OwnerExecutionID, session.LeaseID); err != nil {
			if r.log != nil {
				r.log.WithError(err).WithField("session_id", session.ID).Warn("terminal session reconciliation failed")
			}
			result.Skipped++
			continue
		}
		result.Closed++
	}
	return result, nil
}

func (r *SessionReconciler) reconcileOrphanedSoak(ctx context.Context, session driver.ObservedSession, result *SessionReconcileResult) bool {
	if session.WorkflowID != audioToolsSoakWorkflowID || strings.TrimSpace(session.LastUsedAt) == "" {
		return false
	}
	lastUsed, err := time.Parse(time.RFC3339Nano, session.LastUsedAt)
	if err != nil || r.now().Before(lastUsed.Add(DefaultSoakOrphanGrace)) {
		return false
	}
	if err := r.driver.ForceCloseSession(ctx, session.ID, session.OwnerExecutionID, session.LeaseID); err != nil {
		if r.log != nil {
			r.log.WithError(err).WithField("session_id", session.ID).Warn("orphaned soak session reconciliation failed")
		}
		result.Skipped++
		return true
	}
	result.Closed++
	return true
}

// Run owns the periodic loop; callers cancel its context during API shutdown.
func (r *SessionReconciler) Run(ctx context.Context) {
	if _, err := r.ReconcileOnce(ctx); err != nil && r.log != nil {
		r.log.WithError(err).Warn("initial terminal session reconciliation failed")
	}
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := r.ReconcileOnce(ctx); err != nil && r.log != nil {
				r.log.WithError(err).Warn("terminal session reconciliation failed")
			}
		}
	}
}
