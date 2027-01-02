package runs

import (
	"context"
	"errors"
	"time"
)

var (
	ErrDeletedRunHistoryIncomplete = errors.New("deleted-run history has an incomplete deletion")
	ErrDeletedRunHistoryChanged    = errors.New("deleted-run history changed during pagination")
	ErrDeletedRunCursorNotFound    = errors.New("deleted-run cursor is not present in the filtered snapshot")
	ErrTooManyIncompleteDeletions  = errors.New("deleted-run recovery set exceeds its bound")
)

const (
	DeletedRunStatusUnknown    = "unknown"
	DeletedRunStatusQueued     = StatusQueued
	DeletedRunStatusInProgress = StatusInProgress
	DeletedRunStatusPassed     = StatusPassed
	DeletedRunStatusFailed     = StatusFailed
	DeletedRunStatusAborted    = StatusAborted
	MaxDeletedRunHistoryPage   = 1000
	MaxIncompleteDeletedRuns   = 1000
)

// DeletedRunHistoryRecord is the minimal durable lifecycle pointer retained
// after run evidence is removed. ArtifactScope identifies the artifact root;
// RunID is stable within that scope.
type DeletedRunHistoryRecord struct {
	ArtifactScope string
	RunID         string
	Reason        string
	Status        string
	DeletedAt     time.Time
}

// DeletedRunHistoryPage is one bounded, run-ID-ordered page. SnapshotFingerprint
// includes the artifact scope, normalized status filter, and the scope's
// durable generation; it changes whenever a deletion begins or completes.
type DeletedRunHistoryPage struct {
	Runs                []DeletedRunHistoryRecord
	NextCursor          string
	SnapshotFingerprint string
}

// DeletedRunHistoryStore is the persistence seam used by retention to journal
// deletion intent before removing evidence and complete it after cleanup. Page
// reads are bounded keyset queries and fail closed while any deletion in the
// artifact scope is incomplete.
type DeletedRunHistoryStore interface {
	BeginDeletedRun(ctx context.Context, artifactScope, runID, reason, status string) error
	CompleteDeletedRun(ctx context.Context, artifactScope, runID string, completedAt time.Time) error
	ListIncompleteDeletedRuns(ctx context.Context, artifactScope string) ([]DeletedRunHistoryRecord, error)
	ListDeletedRunsPage(ctx context.Context, artifactScope string, statuses []string, cursor, snapshotFingerprint string, pageSize int) (DeletedRunHistoryPage, error)
}
