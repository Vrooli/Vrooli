package commitments

import (
	"context"
	"fmt"
)

const (
	StateProposed         = "proposed"
	StateActive           = "active"
	StateFulfilled        = "fulfilled"
	StateCancelled        = "cancelled"
	RiskUnknown           = "unknown"
	AcknowledgmentUnknown = "unknown"
)

type Commitment struct {
	ID, Result, DefinitionOfDone, PromisedBoundary, Timezone, Beneficiary, Assumptions, ScopeExclusions, State, Risk, AcknowledgmentStatus string
	CreatedAt, UpdatedAt, Revision                                                                                                         int64
}

type Revision struct {
	ID, CommitmentID, PromisedBoundary, Assumptions, ScopeExclusions, Reason, AcknowledgmentStatus string
	CreatedAt, Revision                                                                            int64
}

type CreateInput struct {
	Result, DefinitionOfDone, PromisedBoundary, Timezone, Beneficiary, Assumptions, ScopeExclusions, State string
}

type ReviseInput struct {
	ID, PromisedBoundary, Assumptions, ScopeExclusions, Reason, AcknowledgmentStatus string
	ExpectedRevision                                                                 int64
}

type WorkLinks struct {
	CommitmentID string
	WorkItemIDs  []string
	Revision     int64
}
type ReplaceWorkLinksInput struct {
	CommitmentID     string
	WorkItemIDs      []string
	ExpectedRevision int64
}

// WorkItemReader is the narrow read boundary used to ensure links reference existing Work.
type WorkItemReader interface {
	ExistingWorkItemIDs(context.Context, []string) (map[string]bool, error)
}

type ErrInvalidCommitment struct{ Field, Reason string }

func (e ErrInvalidCommitment) Error() string { return fmt.Sprintf("%s: %s", e.Field, e.Reason) }

type ErrCommitmentNotFound struct{ ID string }

func (e ErrCommitmentNotFound) Error() string { return fmt.Sprintf("commitment %q not found", e.ID) }

type ErrRevisionConflict struct{ ID string }

func (e ErrRevisionConflict) Error() string {
	return fmt.Sprintf("commitment %q changed; reload before updating", e.ID)
}

type ErrWorkItemNotFound struct{ ID string }

func (e ErrWorkItemNotFound) Error() string { return fmt.Sprintf("work item %q not found", e.ID) }

type ErrWorkItemLookupUnavailable struct{ Cause error }

func (ErrWorkItemLookupUnavailable) Error() string   { return "Work items could not be verified" }
func (e ErrWorkItemLookupUnavailable) Unwrap() error { return e.Cause }
