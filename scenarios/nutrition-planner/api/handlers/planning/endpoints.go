package planning

import (
	connect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning/planning_v1connect"
	"nutrition-planner/internal/module"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "planning_generate", Path: connect.PlanningServiceGeneratePlanProcedure, Method: "POST", Summary: "Generate a deterministic dinner plan draft", Category: "planning"},
	{ID: "planning_get_plan", Path: connect.PlanningServiceGetPlanProcedure, Method: "POST", Summary: "Read persisted plan occurrences for a date range", Category: "planning"},
	{ID: "planning_apply", Path: connect.PlanningServiceApplyPlanProcedure, Method: "POST", Summary: "Apply a plan draft with optimistic concurrency", Category: "planning"},
	{ID: "planning_swap_preview", Path: connect.PlanningServicePreviewSwapProcedure, Method: "POST", Summary: "Preview a scoped meal swap", Category: "planning"},
	{ID: "planning_meal_move_preview", Path: connect.PlanningServicePreviewMealMoveProcedure, Method: "POST", Summary: "Review moving scheduled meals before saving", Category: "planning"},
	{ID: "planning_meal_portions_preview", Path: connect.PlanningServicePreviewMealPortionsProcedure, Method: "POST", Summary: "Review the effects of resizing a saved meal", Category: "planning"},
	{ID: "planning_prepared_coverage", Path: connect.PlanningServiceGetPreparedCoverageProcedure, Method: "POST", Summary: "Read measured portion coverage for planned meals", Category: "planning"},
	{ID: "planning_prepared_repair_preview", Path: connect.PlanningServicePreviewPreparedRepairProcedure, Method: "POST", Summary: "Preview a measured portion shortfall repair", Category: "planning"},
	{ID: "planning_explore_recipes", Path: connect.PlanningServiceExploreRecipesProcedure, Method: "POST", Summary: "Discover saved recipes through shared eligibility", Category: "planning"},
	{ID: "planning_shopping_preview", Path: connect.PlanningServiceGetShoppingPreviewProcedure, Method: "POST", Summary: "Read an honest plan-derived shopping preview", Category: "shopping"},
	{ID: "planning_shopping_acquisitions", Path: connect.PlanningServiceListShoppingAcquisitionsProcedure, Method: "POST", Summary: "Read confirmed purchase history and linked stock evidence", Category: "shopping"},
	{ID: "planning_shopping_pdf", Path: connect.PlanningServiceExportGroceriesPDFProcedure, Method: "POST", Summary: "Export the selected grocery checklist as a printable PDF", Category: "shopping"},
	{ID: "planning_shopping_checked", Path: connect.PlanningServiceSetShoppingCheckedProcedure, Method: "POST", Summary: "Persist checklist state without changing inventory", Category: "shopping"},
	{ID: "planning_shopping_pickup", Path: connect.PlanningServiceSetShoppingPickupProcedure, Method: "POST", Summary: "Stage an exact picked-up quantity without changing inventory", Category: "shopping"},
	{ID: "planning_shopping_have_this", Path: connect.PlanningServiceSetShoppingHaveThisProcedure, Method: "POST", Summary: "Persist a qualitative pantry assertion without quantity", Category: "shopping"},
	{ID: "planning_shopping_confirm_purchases", Path: connect.PlanningServiceConfirmShoppingPurchasesProcedure, Method: "POST", Summary: "Confirm reviewed actual purchases atomically", Category: "shopping"},
	{ID: "planning_shopping_recover_purchase", Path: connect.PlanningServiceRecoverShoppingPurchaseProcedure, Method: "POST", Summary: "Undo or correct a recorded purchase review", Category: "shopping"},
	{ID: "planning_shopping_purchase_correction_preview", Path: connect.PlanningServicePreviewShoppingPurchaseCorrectionProcedure, Method: "POST", Summary: "Preview stock effects of a purchase correction", Category: "shopping"},
	{ID: "planning_shopping_manual_add", Path: connect.PlanningServiceAddManualShoppingItemProcedure, Method: "POST", Summary: "Add a manual grocery item to the workspace list", Category: "shopping"},
	{ID: "planning_shopping_manual_remove", Path: connect.PlanningServiceSetManualShoppingItemRemovedProcedure, Method: "POST", Summary: "Remove or restore a manual grocery item", Category: "shopping"},
	{ID: "planning_shopping_aisles_set", Path: connect.PlanningServiceSetShoppingAislesProcedure, Method: "POST", Summary: "Save grocery aisle order or assign a grocery line", Category: "shopping"},
	{ID: "planning_feedback_record", Path: connect.PlanningServiceRecordFeedbackProcedure, Method: "POST", Summary: "Record explicit meal feedback", Category: "feedback"},
	{ID: "planning_feedback_undo", Path: connect.PlanningServiceUndoFeedbackProcedure, Method: "POST", Summary: "Undo explicit meal feedback", Category: "feedback"},
	{ID: "planning_meal_preference_record", Path: connect.PlanningServiceRecordMealPreferenceProcedure, Method: "POST", Summary: "Record an optional meal reason or an explicit preference", Category: "feedback"},
	{ID: "planning_meal_preferences_get", Path: connect.PlanningServiceGetMealPreferencesProcedure, Method: "POST", Summary: "Inspect active meal preferences and rotation breaks", Category: "feedback"},
	{ID: "planning_meal_preferences_update", Path: connect.PlanningServiceUpdateMealPreferencesProcedure, Method: "POST", Summary: "Configure the rotation break or reset learned preferences", Category: "feedback"},
	{ID: "planning_swap_undo_preview", Path: connect.PlanningServicePreviewPlanUndoProcedure, Method: "POST", Summary: "Review the scoped effects of reversing a saved swap", Category: "planning"},
	{ID: "planning_swap_undo", Path: connect.PlanningServiceUndoPlanSwapProcedure, Method: "POST", Summary: "Reverse a reviewed saved swap when affected evidence is unchanged", Category: "planning"},
}
