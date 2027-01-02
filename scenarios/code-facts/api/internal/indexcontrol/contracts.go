// Package indexcontrol owns durable reconciliation and generation controls.
package indexcontrol

import (
	"context"
	"time"
)

type Job struct {
	ID         string
	Kind       string
	State      JobState
	Generation string
	Progress   int64
	Total      int64
	Error      string
	Cursor     string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// JobState is the durable index job lifecycle. All changes are checked against
// this graph by the SQLite owner before they are committed.
type JobState string

const (
	JobQueued                JobState = "queued"
	JobRunning               JobState = "running"
	JobCancellationRequested JobState = "cancellation_requested"
	JobSucceeded             JobState = "succeeded"
	JobFailed                JobState = "failed"
	JobCancelled             JobState = "cancelled"
	JobInterrupted           JobState = "interrupted"
)

func (state JobState) Valid() bool {
	switch state {
	case JobQueued, JobRunning, JobCancellationRequested, JobSucceeded, JobFailed, JobCancelled, JobInterrupted:
		return true
	default:
		return false
	}
}

func (state JobState) CanTransitionTo(next JobState) bool {
	if state == next {
		return state.Valid()
	}
	switch state {
	case JobQueued:
		return next == JobRunning || next == JobCancellationRequested || next == JobInterrupted || next == JobFailed
	case JobRunning:
		return next == JobSucceeded || next == JobFailed || next == JobCancelled || next == JobCancellationRequested || next == JobInterrupted
	case JobCancellationRequested:
		return next == JobCancelled || next == JobFailed || next == JobInterrupted
	case JobInterrupted:
		return next == JobCancelled || next == JobFailed || next == JobRunning || next == JobCancellationRequested
	default:
		return false
	}
}

type JobStore interface {
	Create(context.Context, Job) error
	Update(context.Context, Job) error
	Get(context.Context, string) (Job, error)
	ListActive(context.Context) ([]Job, error)
	RequestCancel(context.Context, string, time.Time) error
	RecoverInterrupted(context.Context, time.Time) ([]Job, error)
}

// RecoveryStore persists the replacement relationship for manifest replays.
// Reusing a recovery key after restart returns the same durable job row.
type RecoveryStore interface {
	EnsureRecovery(context.Context, string, Job, []string) (Job, bool, error)
	RecoveryRoots(context.Context, string) ([]string, error)
	RecoveryKeyForJob(context.Context, string) (string, error)
	ExtendRecoveryRoots(context.Context, string, []string) error
	RecordRecoveryRetry(context.Context, string, string, time.Time, time.Time) error
	RecoveryRetryState(context.Context, string) (int, time.Time, error)
	PendingRecoveryFinalizations(context.Context) ([]Job, error)
	ClearRecoveryRetry(context.Context, string, time.Time) error
	FinishRecovery(context.Context, string, JobState, time.Time) error
}

type Status struct {
	ActiveGeneration     string
	PreviousGeneration   string
	State                string
	SourceFiles          int64
	SearchDocuments      int64
	SemanticCards        int64
	GraphFacts           int64
	StorageBytes         int64
	LastReconcileAt      time.Time
	LastReconcileOutcome string
	DescriptorDigest     string
	SourceDigest         string
	Degraded             []string
	ActiveJobs           []Job
}

type StatusReader interface {
	Status(context.Context) (Status, error)
}

type Change struct {
	Path      string
	Operation string
	Hash      string
}

type ChangeBatch struct {
	Cursor     string
	NextCursor string
	Changes    []Change
	Done       bool
}

type ChangeSource interface {
	Changes(context.Context, string, int) (ChangeBatch, error)
}

type Processor interface {
	Apply(context.Context, string, []Change) (int64, error)
}

type GenerationLifecycle interface {
	Active(context.Context) (string, error)
	BeginShadow(context.Context, string) error
	CompleteShadow(context.Context, string) error
	Activate(context.Context, string) error
	Rollback(context.Context, string) error
}

type AliasController interface {
	Promote(context.Context, string) error
	Rollback(context.Context, string) error
}

type GenerationValidator interface {
	Validate(context.Context, string) error
}

type PromotionStore interface {
	Prepare(context.Context, string, string, string, time.Time) error
	Transition(context.Context, string, string, string, time.Time) error
}

type Reconciler interface {
	Reconcile(context.Context, string) (Job, error)
	Cancel(context.Context, string) error
	Promote(context.Context, string) error
	Rollback(context.Context, string) error
	Cleanup(context.Context) error
}

type ProcessRunner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}

type Clock interface{ Now() time.Time }
