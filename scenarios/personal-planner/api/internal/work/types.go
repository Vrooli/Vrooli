package work

import (
	"fmt"
	"time"
)

type WorkItem struct {
	ID, Title, Description string
	RemainingMinutes       int
	SourceLabel            string
	Status                 WorkItemStatus
	CreatedAt, UpdatedAt   time.Time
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

type ListScope int

const (
	ScopeMixed ListScope = iota
	ScopeActive
	ScopeCompleted
)

type CreateInput struct {
	Title, Description, SourceLabel string
	IdempotencyKey                  string
	RemainingMinutes                int
}

type TodayPlan struct {
	Entries          []TodayPlanEntry
	PlannedMinutes   int
	AvailableMinutes int
	BreathingRoom    int
}

type TodayPlanEntry struct {
	WorkItemID, Title, SourceLabel string
	StartMinutes, DurationMinutes  int
}

type ErrWorkItemNotFound struct{ ID string }

func (e ErrWorkItemNotFound) Error() string { return fmt.Sprintf("work item %q not found", e.ID) }

type ErrInvalidWorkItem struct{ Field, Reason string }

func (e ErrInvalidWorkItem) Error() string { return fmt.Sprintf("%s: %s", e.Field, e.Reason) }

type ErrCreateConflict struct{}

func (ErrCreateConflict) Error() string {
	return "idempotency key is already bound to a different work item request"
}
