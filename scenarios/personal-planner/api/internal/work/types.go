package work

import (
	"errors"
	"fmt"
	"time"
)

type WorkItem struct {
	ID, Title, Description  string
	RemainingMinutes        int
	OriginalEstimateMinutes int
	SourceLabel             string
	Status                  WorkItemStatus
	Kind                    Kind
	DueDate, GoalID         string
	SnoozedUntil            string
	OriginRef               string
	CompletedAt             time.Time
	Decision                Decision
	Triage                  TriageState
	Revision                int64
	StepsTotal, StepsDone   int
	// LatestReservedDate is the day of the latest accepted reservation.
	LatestReservedDate string
	// CalendarSourceID is the calendar source row the work belongs to
	// (calendar.WorkSourceIDs).
	CalendarSourceID     string
	CreatedAt, UpdatedAt time.Time
}

// ReadOnly reports work owned by a registered source; it is edited there.
func (w WorkItem) ReadOnly() bool {
	return w.Status == StatusSourceManaged || w.Status == StatusSourceReleased
}

type WorkItemStatus string

const (
	StatusOpen           WorkItemStatus = "open"
	StatusInProgress     WorkItemStatus = "in_progress"
	StatusBlocked        WorkItemStatus = "blocked"
	StatusComplete       WorkItemStatus = "complete"
	StatusCancelled      WorkItemStatus = "cancelled"
	StatusArchived       WorkItemStatus = "archived"
	StatusSourceManaged  WorkItemStatus = "source_managed"
	StatusSourceReleased WorkItemStatus = "source_released"
)

// Kind is the owner's classification used for estimate learning (D8).
type Kind string

const (
	KindUnset  Kind = ""
	KindDeep   Kind = "deep"
	KindAdmin  Kind = "admin"
	KindErrand Kind = "errand"
	KindOther  Kind = "other"
)

// Kinds lists every assignable kind in display order.
var Kinds = []Kind{KindDeep, KindAdmin, KindErrand, KindOther}

func (k Kind) Valid() bool {
	for _, known := range Kinds {
		if k == known {
			return true
		}
	}
	return k == KindUnset
}

// TriageState is derived on read; see triageExpression.
type TriageState string

const (
	TriageInbox   TriageState = "inbox"
	TriagePlanned TriageState = "planned"
	TriageSomeday TriageState = "someday"
	TriageDropped TriageState = "dropped"
)

// Decision is the owner's explicit triage choice stored on the work item.
// Reserving time needs no decision: an accepted allocation already plans it.
type Decision string

const (
	DecisionNone    Decision = ""
	DecisionGoal    Decision = "goal"
	DecisionSomeday Decision = "someday"
)

type ListScope int

const (
	ScopeMixed ListScope = iota
	ScopeActive
	ScopeCompleted
	ScopeSomeday
	ScopeDropped
)

type CreateInput struct {
	Title, Description, SourceLabel string
	IdempotencyKey                  string
	RemainingMinutes                int
}

type Step struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Done  bool   `json:"done"`
}

type ErrWorkItemNotFound struct{ ID string }

func (e ErrWorkItemNotFound) Error() string { return fmt.Sprintf("work item %q not found", e.ID) }

type ErrInvalidWorkItem struct{ Field, Reason string }

func (e ErrInvalidWorkItem) Error() string { return fmt.Sprintf("%s: %s", e.Field, e.Reason) }

type ErrCreateConflict struct{}

func (ErrCreateConflict) Error() string {
	return "idempotency key is already bound to a different work item request"
}

var (
	// ErrRevisionConflict means the work changed since the caller read it.
	ErrRevisionConflict = errors.New("this task changed; reload it before trying again")
	// ErrReadOnly protects work owned by a registered source.
	ErrReadOnly = errors.New("this task is managed by its source app; change it there")
	// ErrNotApplicable rejects a command the work's current state does not allow.
	ErrNotApplicable = errors.New("this change does not apply to the task in its current state")
	// ErrUndoUnavailable means the token is unknown, used, or the work changed since.
	ErrUndoUnavailable = errors.New("this change can no longer be undone")
)

// ErrPlacement wraps a calendar refusal to reserve the requested day or time.
type ErrPlacement struct{ Cause error }

func (e ErrPlacement) Error() string {
	return "the requested day or time is not available: " + e.Cause.Error()
}
func (e ErrPlacement) Unwrap() error { return e.Cause }
