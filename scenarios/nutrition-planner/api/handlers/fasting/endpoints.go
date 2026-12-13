package fasting

import (
	connect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/fasting/fasting_v1connect"
	"nutrition-planner/internal/module"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "fasting_list_schedules", Path: connect.FastingServiceListSchedulesProcedure, Method: "POST", Summary: "List fasting schedules", Category: "fasting"},
	{ID: "fasting_create_schedule", Path: connect.FastingServiceCreateScheduleProcedure, Method: "POST", Summary: "Create a fasting schedule", Category: "fasting"},
	{ID: "fasting_update_schedule", Path: connect.FastingServiceUpdateScheduleProcedure, Method: "POST", Summary: "Update or pause a fasting schedule", Category: "fasting"},
	{ID: "fasting_list_occurrences", Path: connect.FastingServiceListOccurrencesProcedure, Method: "POST", Summary: "Expand fasting schedules over a bounded date range", Category: "fasting"},
}
