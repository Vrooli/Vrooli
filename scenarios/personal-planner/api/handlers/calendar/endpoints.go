package calendar

import (
	c "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	"personal-planner/internal/module"
)

var legacyEventREST = &module.RESTException{
	Reason: module.RESTReasonThirdPartyShape,
	Note:   "The calendar recovery client and browser acceptance runner consume this JSON HTTP method/status contract.",
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "calendar_events", Path: "/api/v1/calendar/events", Method: "GET", Summary: "List native events", Description: "Lists timed and date-only events overlapping an inclusive local civil-date range.", Category: "calendar", RESTException: legacyEventREST},
	{ID: "calendar_event_create", Path: "/api/v1/calendar/events", Method: "POST", Summary: "Create native event", Description: "Creates a timed or date-only event with idempotent retry recovery and durable identity.", Category: "calendar", RESTException: legacyEventREST},
	{ID: "calendar_event_get", Path: "/api/v1/calendar/events/{eventID}", Method: "GET", Summary: "Read native event", Description: "Reads a durable event by identity and returns its current revision.", Category: "calendar", RESTException: legacyEventREST},
	{ID: "calendar_event_update", Path: "/api/v1/calendar/events/{eventID}", Method: "PUT", Summary: "Update native event", Description: "Updates a durable event only at its expected current revision.", Category: "calendar", RESTException: legacyEventREST},
	{ID: "calendar_event_status", Path: "/api/v1/calendar/event-commands/{idempotencyKey}", Method: "GET", Summary: "Resolve event create outcome", Description: "Looks up the durable event created by an idempotency key after an uncertain response.", Category: "calendar", RESTException: legacyEventREST},
	{ID: "calendar_connect_list_events", Path: c.CalendarServiceListEventsProcedure, Method: "POST", Summary: "List native events through Connect", Description: "Lists native calendar events over the generated CalendarService contract.", Category: "calendar"},
	{ID: "calendar_connect_get_event", Path: c.CalendarServiceGetEventProcedure, Method: "POST", Summary: "Read native event through Connect", Description: "Reads one durable event identity and its current revision over Connect.", Category: "calendar"},
	{ID: "calendar_connect_event_status", Path: c.CalendarServiceGetEventCommandStatusProcedure, Method: "POST", Summary: "Resolve event create outcome through Connect", Description: "Reads the durable event and its current revision by the create command's idempotency key.", Category: "calendar"},
	{ID: "calendar_connect_create_event", Path: c.CalendarServiceCreateEventProcedure, Method: "POST", Summary: "Create native event through Connect", Description: "Creates a native event with idempotent retry recovery over Connect.", Category: "calendar"},
	{ID: "calendar_connect_update_event", Path: c.CalendarServiceUpdateEventProcedure, Method: "POST", Summary: "Update native event through Connect", Description: "Updates a durable event at its expected revision over Connect.", Category: "calendar"},
	{ID: "calendar_connect_set_event_canceled", Path: c.CalendarServiceSetEventCanceledProcedure, Method: "POST", Summary: "Cancel or restore a native event", Description: "Changes calendar visibility at the expected revision and retains the durable event and command identity.", Category: "calendar"},
	{ID: "calendar_today", Path: c.CalendarServiceListTodayAllocationsProcedure, Method: "POST", Summary: "List accepted allocations", Description: "Lists accepted allocations for the current local day and reports measured planned capacity.", Category: "calendar"},
	{ID: "calendar_range", Path: c.CalendarServiceListAllocationsProcedure, Method: "POST", Summary: "List accepted allocation range", Description: "Lists accepted allocations for an explicit inclusive local-date range.", Category: "calendar"},
	{ID: "calendar_create", Path: c.CalendarServiceCreateAllocationProcedure, Method: "POST", Summary: "Place work on the calendar", Description: "Assigns effort to a date or reserves a non-overlapping timed session.", Category: "calendar"},
	{ID: "calendar_preview", Path: c.CalendarServicePreviewAllocationProcedure, Method: "POST", Summary: "Preview placement", Description: "Calculates the next open placement without changing accepted schedule state.", Category: "calendar"},
	{ID: "calendar_apply_proposal", Path: c.CalendarServiceApplyAllocationProposalProcedure, Method: "POST", Summary: "Apply placement proposal", Description: "Atomically applies a still-current placement proposal with an idempotency key.", Category: "calendar"},
	{ID: "calendar_preview_schedule", Path: c.CalendarServicePreviewScheduleProcedure, Method: "POST", Summary: "Preview a multi-item schedule", Description: "Builds a deterministic proposal for up to 200 selected items within 28 local days without changing accepted schedule state.", Category: "calendar"},
	{ID: "calendar_start_schedule_preview", Path: c.CalendarServiceStartSchedulePreviewProcedure, Method: "POST", Summary: "Queue a larger schedule preview", Description: "Prepares up to 1,000 selected items over 90 local days with durable progress. Does not accept proposed allocations.", Category: "calendar"},
	{ID: "calendar_get_schedule_preview_job", Path: c.CalendarServiceGetSchedulePreviewJobProcedure, Method: "POST", Summary: "Read background proposal progress", Description: "Reads one private workspace proposal job by ID or resumes the latest job.", Category: "calendar"},
	{ID: "calendar_cancel_schedule_preview_job", Path: c.CalendarServiceCancelSchedulePreviewJobProcedure, Method: "POST", Summary: "Cancel a background schedule preview or discard its completed draft", Description: "Cancels queued or running work, or discards a completed proposal that has not been accepted.", Category: "calendar"},
	{ID: "calendar_apply_schedule", Path: c.CalendarServiceApplyScheduleProposalProcedure, Method: "POST", Summary: "Apply a multi-item schedule proposal", Description: "Atomically applies all or selected feasible changes in a current multi-item schedule proposal.", Category: "calendar"},
	{ID: "calendar_change_allocation", Path: c.CalendarServiceChangeAllocationProcedure, Method: "POST", Summary: "Change accepted work", Description: "Moves, splits, or cancels an allocation at its expected revision with idempotent retry.", Category: "calendar"},
	{ID: "calendar_undo_proposal", Path: c.CalendarServiceUndoProposalProcedure, Method: "POST", Summary: "Undo an accepted proposal", Description: "Compensates unchanged accepted allocations atomically, or returns the intervening allocations for explicit review.", Category: "calendar"},
	{ID: "calendar_carry_forward", Path: c.CalendarServiceCarryForwardAllocationProcedure, Method: "POST", Summary: "Carry unfinished work forward", Description: "Preserves the original accepted placement as history and creates one new accepted placement on a selected date.", Category: "calendar"},
	{ID: "calendar_list_routines", Path: c.CalendarServiceListRoutinesProcedure, Method: "POST", Summary: "List routines", Description: "Lists active fixed and flexible routine definitions.", Category: "calendar"},
	{ID: "calendar_create_routine", Path: c.CalendarServiceCreateRoutineProcedure, Method: "POST", Summary: "Create routine", Description: "Creates a timezone-aware fixed or flexible routine definition.", Category: "calendar"},
	{ID: "calendar_routine_occurrences", Path: c.CalendarServiceListRoutineOccurrencesProcedure, Method: "POST", Summary: "List routine occurrences", Description: "Expands routine demand across a bounded local-date range.", Category: "calendar"},
	{ID: "calendar_skip_routine_occurrence", Path: c.CalendarServiceSkipRoutineOccurrenceProcedure, Method: "POST", Summary: "Skip routine occurrence", Description: "Skips one generated routine occurrence without changing the series definition.", Category: "calendar"},
	{ID: "calendar_reschedule_routine_occurrence", Path: c.CalendarServiceRescheduleRoutineOccurrenceProcedure, Method: "POST", Summary: "Reschedule routine occurrence", Description: "Moves one generated routine occurrence without changing the series definition.", Category: "calendar"},
}
