package calendar

import "context"

type Repository interface {
	ListToday(context.Context, string) (Today, error)
	ListRange(context.Context, string, string) (DateRange, error)
	Create(context.Context, CreateInput) (Allocation, error)
	Preview(context.Context, PreviewInput) (PlacementProposal, error)
	ApplyProposal(context.Context, ApplyProposalInput) (Allocation, error)
	PreviewSchedule(context.Context, SchedulePreviewInput) (ScheduleProposal, error)
	ApplyScheduleProposal(context.Context, ApplyScheduleProposalInput) ([]Allocation, error)
	CarryForward(context.Context, CarryForwardInput) (Allocation, error)
	ChangeAllocation(context.Context, ChangeAllocationInput) ([]Allocation, error)
	PreviewMove(context.Context, PreviewMoveInput) (AllocationMoveProposal, error)
	ApplyMove(context.Context, ApplyMoveInput) (Allocation, error)
	UndoMove(context.Context, UndoMoveInput) (UndoMoveResult, error)
	UndoProposal(context.Context, UndoProposalInput) (UndoProposalResult, error)
	WorkItem(context.Context, string) (Allocation, error)
	ListRoutines(context.Context) ([]Routine, error)
	CreateRoutine(context.Context, CreateRoutineInput) (Routine, error)
	ListRoutineOccurrences(context.Context, string, string) ([]RoutineOccurrence, error)
	SkipRoutineOccurrence(context.Context, string, string, int64) error
	RescheduleRoutineOccurrence(context.Context, string, string, int, int64) error
	UpdateRoutine(context.Context, UpdateRoutineInput) (Routine, error)
	EndRoutine(context.Context, string, int64, string) (Routine, error)
	DeleteRoutine(context.Context, string, int64) (string, error)
	UndoDeleteRoutine(context.Context, string) (Routine, error)
	ListSources(context.Context, []AppSource) ([]CalendarSource, error)
	UpdateSource(context.Context, UpdateSourceInput, []AppSource) (CalendarSource, error)
	ListFeed(context.Context, string, string) (Feed, error)
	ListDayCapacity(context.Context, string, string) (DayCapacityRange, error)
	SuggestSlots(context.Context, SuggestSlotsInput) (SlotSuggestionSet, error)
}
