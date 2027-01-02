package work

import (
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"
	"personal-planner/internal/module"
)

var Endpoints = append([]module.EndpointDescriptor{
	{ID: "work_prerequisites", Path: workconnect.WorkServiceGetWorkPrerequisitesProcedure, Method: "POST", Summary: "Read work prerequisites", Description: "Lists the revisioned prerequisite set and its observed release conditions.", Category: "work"},
	{ID: "work_set_prerequisites", Path: workconnect.WorkServiceSetWorkPrerequisitesProcedure, Method: "POST", Summary: "Replace work prerequisites", Description: "Stores a revisioned finish-to-start set after cycle and ownership validation.", Category: "work"},
	{ID: "work_session_policy", Path: workconnect.WorkServiceGetWorkSessionPolicyProcedure, Method: "POST", Summary: "Read a work item's session policy", Description: "Returns saved session defaults and their current edit revision.", Category: "work"},
	{ID: "work_set_session_policy", Path: workconnect.WorkServiceSetWorkSessionPolicyProcedure, Method: "POST", Summary: "Save or clear a work item's session policy", Description: "Replaces session defaults for active native work when the supplied revision matches.", Category: "work"},
	{ID: "work_list", Path: workconnect.WorkServiceListWorkItemsProcedure, Method: "POST", Summary: "List work items", Description: "Returns work items ordered newest-first.", Category: "work"},
	{ID: "work_create", Path: workconnect.WorkServiceCreateWorkItemProcedure, Method: "POST", Summary: "Create work item", Description: "Captures a work item with explicit remaining effort.", Category: "work"},
	{ID: "work_get", Path: workconnect.WorkServiceGetWorkItemProcedure, Method: "POST", Summary: "Get work item", Description: "Returns one work item by id.", Category: "work"},
	{ID: "work_capture", Path: workconnect.WorkServiceCaptureWorkProcedure, Method: "POST", Summary: "Capture work", Description: "Creates work and, when a day is given, its timed or date-only reservation in one transaction; returns an undo token.", Category: "work"},
	{ID: "work_update", Path: workconnect.WorkServiceUpdateWorkItemProcedure, Method: "POST", Summary: "Edit a work item", Description: "Changes title, notes, kind, due date or goal at the revision the owner saw. Source-managed work is read-only.", Category: "work"},
	{ID: "work_set_estimate", Path: workconnect.WorkServiceSetWorkEstimateProcedure, Method: "POST", Summary: "Re-estimate work", Description: "Replaces remaining effort and records the reason in history.", Category: "work"},
	{ID: "work_complete", Path: workconnect.WorkServiceCompleteWorkProcedure, Method: "POST", Summary: "Complete work", Description: "Marks work done, advances linked milestones and returns an undo token.", Category: "work"},
	{ID: "work_reopen", Path: workconnect.WorkServiceReopenWorkProcedure, Method: "POST", Summary: "Reopen work", Description: "Reverses the latest completion including the milestones it closed.", Category: "work"},
	{ID: "work_snooze", Path: workconnect.WorkServiceSnoozeWorkProcedure, Method: "POST", Summary: "Put work off", Description: "Moves work to a later day (date-only) or to Someday, releasing unstarted reservations; returns an undo token.", Category: "work"},
	{ID: "work_drop", Path: workconnect.WorkServiceDropWorkProcedure, Method: "POST", Summary: "Let work go", Description: "Cancels work, keeps it in history and releases unstarted reservations; returns an undo token.", Category: "work"},
	{ID: "work_undo", Path: workconnect.WorkServiceUndoWorkCommandProcedure, Method: "POST", Summary: "Undo a work command", Description: "Reverses a capture, completion, snooze, drop or triage while the work is unchanged since.", Category: "work"},
	{ID: "work_replace_steps", Path: workconnect.WorkServiceReplaceWorkStepsProcedure, Method: "POST", Summary: "Replace a task's steps", Description: "Stores the full ordered checklist at the revision the owner saw.", Category: "work"},
	{ID: "work_set_step_done", Path: workconnect.WorkServiceSetWorkStepDoneProcedure, Method: "POST", Summary: "Check or uncheck a step", Description: "Toggles one checklist step.", Category: "work"},
	{ID: "work_history", Path: workconnect.WorkServiceListWorkHistoryProcedure, Method: "POST", Summary: "List a task's history", Description: "Returns estimate changes, snoozes, reschedules, actuals, completions and owner decisions, newest first.", Category: "work"},
}, lifecycleEndpoints...)
