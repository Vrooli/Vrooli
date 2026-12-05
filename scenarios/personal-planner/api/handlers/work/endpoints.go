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
	{ID: "work_today_plan", Path: workconnect.WorkServiceGetTodayPlanProcedure, Method: "POST", Summary: "Get today's plan", Description: "Projects captured work into a deterministic day plan and capacity summary.", Category: "work"},
}, lifecycleEndpoints...)
