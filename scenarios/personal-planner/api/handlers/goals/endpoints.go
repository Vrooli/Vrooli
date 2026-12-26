package goals

import (
	gc "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/goals/goals_v1connect"
	"personal-planner/internal/module"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "goals_list", Path: gc.GoalsServiceListGoalsProcedure, Method: "POST", Summary: "List goals", Description: "Lists active and historical goals.", Category: "goals"},
	{ID: "goals_create", Path: gc.GoalsServiceCreateGoalProcedure, Method: "POST", Summary: "Create goal", Description: "Creates an outcome-oriented goal.", Category: "goals"},
	{ID: "goals_update_progress", Path: gc.GoalsServiceUpdateGoalProgressProcedure, Method: "POST", Summary: "Update goal progress", Description: "Records explicit goal progress.", Category: "goals"},
	{ID: "goals_list_milestones", Path: gc.GoalsServiceListMilestonesProcedure, Method: "POST", Summary: "List goal milestones", Description: "Lists milestones for a goal.", Category: "goals"},
	{ID: "goals_create_milestone", Path: gc.GoalsServiceCreateMilestoneProcedure, Method: "POST", Summary: "Create goal milestone", Description: "Creates a measurable goal milestone.", Category: "goals"},
	{ID: "goals_update", Path: gc.GoalsServiceUpdateGoalProcedure, Method: "POST", Summary: "Update goal", Description: "Changes a goal's title, purpose, weekly pace or colour at its revision.", Category: "goals"},
	{ID: "goals_complete", Path: gc.GoalsServiceCompleteGoalProcedure, Method: "POST", Summary: "Finish goal", Description: "Marks a goal finished and keeps the owner's lesson.", Category: "goals"},
	{ID: "goals_set_target_date", Path: gc.GoalsServiceSetGoalTargetDateProcedure, Method: "POST", Summary: "Move goal target date", Description: "Changes a goal's target date with a recorded reason.", Category: "goals"},
	{ID: "goals_target_date_history", Path: gc.GoalsServiceListGoalTargetDateHistoryProcedure, Method: "POST", Summary: "List goal target date history", Description: "Lists every target date change for a goal, oldest first.", Category: "goals"},
	{ID: "goals_list_outlooks", Path: gc.GoalsServiceListGoalOutlooksProcedure, Method: "POST", Summary: "List goal outlooks", Description: "Forecasts when each goal lands at its pace and whether it meets its target.", Category: "goals"},
	{ID: "goals_get_outlook", Path: gc.GoalsServiceGetGoalOutlookProcedure, Method: "POST", Summary: "Get goal outlook", Description: "Forecasts one goal's landing, explains why it moved, and previews a different pace.", Category: "goals"},
	{ID: "goals_update_milestone_status", Path: gc.GoalsServiceUpdateMilestoneStatusProcedure, Method: "POST", Summary: "Update milestone status", Description: "Marks a goal milestone open or complete.", Category: "goals"},
}
