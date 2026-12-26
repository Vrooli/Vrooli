package calendar

import (
	"fmt"
	"time"

	"personal-planner/internal/workdeps"
)

type Allocation struct {
	ID              string `json:"id"`
	WorkItemID      string `json:"workItemId"`
	Title           string `json:"title"`
	SourceLabel     string `json:"sourceLabel"`
	LocalDate       string `json:"localDate"`
	State           string `json:"state"`
	CarriedFromID   string `json:"carriedFromId,omitempty"`
	StartMinutes    int    `json:"startMinutes"`
	DurationMinutes int    `json:"durationMinutes"`
	SetupMinutes    int    `json:"setupMinutes"`
	Dated           bool   `json:"dated"`
	WorkCompleted   bool   `json:"workCompleted"`
	Locked          bool   `json:"locked"`
	// Flexible blocks were placed by the planner, which may move them; an
	// owner move pins a block (internal/placement).
	Flexible           bool      `json:"flexible,omitempty"`
	Revision           int64     `json:"revision"`
	ParentAllocationID string    `json:"parentAllocationId,omitempty"`
	CreatedAt          time.Time `json:"createdAt"`
}

type CreateInput struct {
	WorkItemID, LocalDate, IdempotencyKey string
	StartMinutes, DurationMinutes         int
	Dated                                 bool
}

type PreviewInput struct {
	WorkItemID, LocalDate         string
	StartMinutes, DurationMinutes int
}

type PlacementProposal struct {
	ID, WorkItemID, LocalDate, State, Reason string
	StartMinutes, DurationMinutes            int
	BaseRevision                             int64
	SetupMinutes                             int
}

type ApplyProposalInput struct {
	ProposalID, IdempotencyKey string
	ExpectedRevision           int64
}

type SchedulePreviewInput struct {
	LocalDate    string
	StartMinutes int
	WorkItemIDs  []string
	HorizonDays  int
	WorkPolicies []ScheduleWorkPolicy `json:",omitempty"`
}

type ScheduleWorkPolicy struct {
	WorkItemID                        string
	MinimumChunkMinutes, SetupMinutes int
}

type ProposedPlacement struct {
	WorkItemID, Title, LocalDate, State, Reason string
	StartMinutes, DurationMinutes, SetupMinutes int
}

type ScheduleProposal struct {
	ID, LocalDate, HorizonEnd, State, Reason string
	StartMinutes                             int
	BaseRevision                             int64
	Placements                               []ProposedPlacement
}

type ApplyScheduleProposalInput struct {
	ProposalID, IdempotencyKey string
	ExpectedRevision           int64
	SelectedWorkItemIDs        []string
}

type CarryForwardInput struct {
	AllocationID, TargetLocalDate, ReasonCode string
	// StartMinutes is the chosen start. Nil places a timed reservation in the
	// target day's first open slot, by SuggestSlots' ranking.
	StartMinutes *int
}

const (
	RescheduleInterrupted    = "interrupted"
	RescheduleUnderestimated = "underestimated"
	RescheduleBlocked        = "blocked"
	RescheduleDeprioritized  = "deprioritized"
	RescheduleExternal       = "external"
)

type Today struct {
	Allocations                                                                 []Allocation
	WorkReadiness                                                               map[string]workdeps.Readiness
	Holds                                                                       []DayHold
	LocalDate, Timezone                                                         string
	PlannedMinutes, AvailableMinutes, BreathingRoomMinutes, ExternalBusyMinutes int
	TimedOccupancyMinutes, DatedDemandMinutes                                   int
	ExternalEventCount                                                          int
	ExternalFreshness                                                           string
	WholeDay                                                                    CapacityTotals
	RemainingToday                                                              *CapacityTotals
}

type DayHold struct {
	ID, Title, Kind string
	Start, End      int
	AllDay          bool
}

type CapacityTotals struct {
	AvailabilityMinutes, ProtectedMinutes, FixedBusyMinutes            int
	PotentialCapacityMinutes, ReserveMinutes, AllocatableBudgetMinutes int
	PlannedOccupancyMinutes, SafeSpareMinutes, UnallocatedRoomMinutes  int
	TimedOccupancyMinutes, DatedDemandMinutes, ElapsedOccupancyMinutes int
}

type DateRange struct{ Allocations []Allocation }

type Routine struct {
	ID, Title, Kind, Timezone, StartDate, EndDate  string
	Weekdays                                       []int
	StartMinute, DurationMinutes, FrequencyPerWeek int
	Revision                                       int64
	Active                                         bool
}

type RoutineOccurrence struct {
	RoutineID, Title, LocalDate, Kind string
	StartMinute, DurationMinutes      int
	Generated                         bool
	StartAt                           time.Time
	TemporalAdjustment                string
}

type ErrRoutineNotFound struct{ ID string }

func (e ErrRoutineNotFound) Error() string { return fmt.Sprintf("routine %q not found", e.ID) }

type ErrRoutineRevisionConflict struct{ ID string }

func (e ErrRoutineRevisionConflict) Error() string {
	return fmt.Sprintf("routine %q changed; reload before changing an occurrence", e.ID)
}

// ErrRoutineUndoUnavailable refuses a routine delete undo whose token was
// already used, or whose routine changed after it was deleted.
type ErrRoutineUndoUnavailable struct{ Reason string }

func (e ErrRoutineUndoUnavailable) Error() string {
	return "routine delete cannot be undone: " + e.Reason
}

// ErrRoutineUndoNotFound is an undo token this workspace never issued.
type ErrRoutineUndoNotFound struct{}

func (ErrRoutineUndoNotFound) Error() string { return "routine delete undo token not found" }

type CreateRoutineInput struct {
	Title, Kind, Timezone, StartDate, EndDate      string
	Weekdays                                       []int
	StartMinute, DurationMinutes, FrequencyPerWeek int
}

type UpdateRoutineInput struct {
	CreateRoutineInput
	RoutineID        string
	ExpectedRevision int64
}

type ErrInvalidAllocation struct{ Field, Reason string }

func (e ErrInvalidAllocation) Error() string { return fmt.Sprintf("%s: %s", e.Field, e.Reason) }

type ErrInvalidCalendarData struct{ Field string }

func (e ErrInvalidCalendarData) Error() string {
	return fmt.Sprintf("stored calendar data has an invalid %s", e.Field)
}

type ErrWorkItemNotFound struct{ ID string }

func (e ErrWorkItemNotFound) Error() string { return fmt.Sprintf("work item %q not found", e.ID) }

// ErrAllocationConflict refuses a placement the day cannot take. Reason says
// why in the owner's words; it is empty only for a plain overlap.
type ErrAllocationConflict struct{ Reason string }

func (e ErrAllocationConflict) Error() string {
	if e.Reason != "" {
		return e.Reason
	}
	return "allocation overlaps an existing accepted allocation"
}

type ErrDemandExceeded struct{ WorkItemID string }

func (e ErrDemandExceeded) Error() string {
	return fmt.Sprintf("accepted planning time exceeds remaining demand for work item %q", e.WorkItemID)
}

type ErrAllocationNotFound struct{ ID string }

func (e ErrAllocationNotFound) Error() string { return fmt.Sprintf("allocation %q not found", e.ID) }

type ErrAllocationAlreadyCarried struct{ ID string }

type ErrCompletedWorkPlacement struct{ WorkItemID string }

func (e ErrCompletedWorkPlacement) Error() string {
	return fmt.Sprintf("work item %q is complete", e.WorkItemID)
}

func (e ErrAllocationAlreadyCarried) Error() string {
	return fmt.Sprintf("allocation %q was already carried forward", e.ID)
}

type ErrScheduleRevisionConflict struct{ Expected, Current int64 }

func (e ErrScheduleRevisionConflict) Error() string {
	return fmt.Sprintf("schedule changed from revision %d to %d; refresh the proposal", e.Expected, e.Current)
}

type ErrProposalNotFound struct{ ID string }

func (e ErrProposalNotFound) Error() string {
	return fmt.Sprintf("placement proposal %q not found", e.ID)
}

type ErrProposalNotFeasible struct{ ID string }

func (e ErrProposalNotFeasible) Error() string {
	return fmt.Sprintf("placement proposal %q is not feasible", e.ID)
}

type ErrProposalAlreadyApplied struct{ ID string }

func (e ErrProposalAlreadyApplied) Error() string {
	return fmt.Sprintf("placement proposal %q was already applied", e.ID)
}

type ErrStaleProposalDemand struct{ WorkItemID string }

func (e ErrStaleProposalDemand) Error() string {
	return fmt.Sprintf("remaining effort for work item %q changed; refresh the proposal", e.WorkItemID)
}

type ErrStaleProposalConstraints struct{ LocalDate string }

func (e ErrStaleProposalConstraints) Error() string {
	return fmt.Sprintf("schedule constraints for %s changed; refresh the proposal", e.LocalDate)
}
