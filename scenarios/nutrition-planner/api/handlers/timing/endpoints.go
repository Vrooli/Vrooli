package timing

import (
	connect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/timing/timing_v1connect"

	"nutrition-planner/internal/module"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "timing_get_meal_timing", Path: connect.TimingServiceGetMealTimingProcedure, Method: "POST", Summary: "Learned meal, cooking and prep time windows", Category: "timing"},
	{ID: "timing_list_planner_blocks", Path: connect.TimingServiceListPlannerBlocksProcedure, Method: "POST", Summary: "Prep and cook blocks requested from Personal Planner and who reminds about each", Category: "timing"},
	{ID: "timing_sync_planner_blocks", Path: connect.TimingServiceSyncPlannerBlocksProcedure, Method: "POST", Summary: "Reconcile prep and cook blocks with Personal Planner now", Category: "timing"},
	{ID: "timing_get_reminder_settings", Path: connect.TimingServiceGetReminderSettingsProcedure, Method: "POST", Summary: "Reminder categories, time zone and delivery state", Category: "timing"},
	{ID: "timing_update_reminder_settings", Path: connect.TimingServiceUpdateReminderSettingsProcedure, Method: "POST", Summary: "Change reminder categories, lead times or time zone", Category: "timing"},
}
