package review

import (
	gc "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review/review_v1connect"
	"personal-planner/internal/module"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "review_learning", Path: gc.ReviewServiceGetLearningReviewProcedure, Method: "POST", Summary: "Read evidence-linked learning", Description: "Compares confirmed completed-work evidence and shows any currently qualified reserve offer.", Category: "review"},
	{ID: "review_learning_record_evidence", Path: gc.ReviewServiceRecordLearningEvidenceProcedure, Method: "POST", Summary: "Confirm comparable learning evidence", Description: "Links a completed work item to its confirmed full actual or marks changed scope.", Category: "review"},
	{ID: "review_learning_decide", Path: gc.ReviewServiceDecideLearningAdjustmentProcedure, Method: "POST", Summary: "Decide an evidence-linked reserve adjustment", Description: "Dismisses the offer or explicitly applies it to current future planning settings at their revision.", Category: "review"},
	{ID: "review_daily", Path: gc.ReviewServiceGetDailySummaryProcedure, Method: "POST", Summary: "Get daily review", Description: "Summarizes recorded focus and honest coverage for a local day.", Category: "review"},
	{ID: "review_weekly", Path: gc.ReviewServiceGetWeeklySummaryProcedure, Method: "POST", Summary: "Get weekly review", Description: "Summarizes planned time, recorded focus, and honest coverage across a local week.", Category: "review"},
	{ID: "review_reflection", Path: gc.ReviewServiceGetReflectionProcedure, Method: "POST", Summary: "Read review reflection", Description: "Reads the optional reflection for a local day.", Category: "review"},
	{ID: "review_save_reflection", Path: gc.ReviewServiceSaveReflectionProcedure, Method: "POST", Summary: "Save review reflection", Description: "Saves an optional reflection for a local day.", Category: "review"},
	{ID: "review_close_day", Path: gc.ReviewServiceCloseDayProcedure, Method: "POST", Summary: "Close the day", Description: "Records that the owner reviewed a day and saves its optional one-line reflection.", Category: "review"},
	{ID: "review_estimate_ratios", Path: gc.ReviewServiceListEstimateRatiosProcedure, Method: "POST", Summary: "List estimate ratios", Description: "Lists each finished task's actual time against its estimate, per-kind distributions and the weekly share within ±20%.", Category: "review"},
	{ID: "review_get_estimate_padding", Path: gc.ReviewServiceGetEstimatePaddingProcedure, Method: "POST", Summary: "Read estimate padding", Description: "Reads which task kinds pad new estimates and the multiplier history supports for each.", Category: "review"},
	{ID: "review_set_estimate_padding", Path: gc.ReviewServiceSetEstimatePaddingProcedure, Method: "POST", Summary: "Choose estimate padding", Description: "Turns history-based padding of new estimates on or off per task kind.", Category: "review"},
	{ID: "review_get_weekly_priorities", Path: gc.ReviewServiceGetWeeklyPrioritiesProcedure, Method: "POST", Summary: "Read weekly priorities", Description: "Reads the up to three work items or goals chosen for a week.", Category: "review"},
	{ID: "review_set_weekly_priorities", Path: gc.ReviewServiceSetWeeklyPrioritiesProcedure, Method: "POST", Summary: "Choose weekly priorities", Description: "Replaces a week's top three work items or goals at its revision.", Category: "review"},
	{ID: "review_get_reminder_settings", Path: gc.ReviewServiceGetReminderSettingsProcedure, Method: "POST", Summary: "Read reminder settings", Description: "Reads the reminder category table, the owner's choice per category, muted apps, quiet hours and whether phone delivery through Notification Hub works.", Category: "review"},
	{ID: "review_set_reminder_settings", Path: gc.ReviewServiceSetReminderSettingsProcedure, Method: "POST", Summary: "Choose reminders", Description: "Replaces reminder choices, muted apps and quiet hours at their revision; phone delivery needs the linked owner.", Category: "review"},
	{ID: "review_list_due_reminders", Path: gc.ReviewServiceListDueRemindersProcedure, Method: "POST", Summary: "List reminders due now", Description: "Lists the reminders due now for the open app, named per item.", Category: "review"},
}
