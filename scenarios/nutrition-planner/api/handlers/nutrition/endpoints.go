package nutrition

import (
	connect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/nutrition/nutrition_v1connect"
	"nutrition-planner/internal/module"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "nutrition_list_activities", Path: connect.NutritionServiceListActivitiesProcedure, Method: "POST", Summary: "List activities for a day", Category: "nutrition"},
	{ID: "nutrition_record_activity", Path: connect.NutritionServiceRecordActivityProcedure, Method: "POST", Summary: "Record or update an activity", Category: "nutrition"},
	{ID: "nutrition_delete_activity", Path: connect.NutritionServiceDeleteActivityProcedure, Method: "POST", Summary: "Delete an activity", Category: "nutrition"},
	{ID: "nutrition_list_targets", Path: connect.NutritionServiceListTargetsProcedure, Method: "POST", Summary: "List nutrition targets", Category: "nutrition"},
	{ID: "nutrition_create_target", Path: connect.NutritionServiceCreateTargetProcedure, Method: "POST", Summary: "Create a nutrition target", Category: "nutrition"},
	{ID: "nutrition_ensure_planned_targets", Path: connect.NutritionServiceEnsurePlannedTargetsProcedure, Method: "POST", Summary: "Fill missing daily reference targets", Category: "nutrition"},
	{ID: "nutrition_get_target", Path: connect.NutritionServiceGetTargetProcedure, Method: "POST", Summary: "Get a nutrition target revision", Category: "nutrition"},
	{ID: "nutrition_evaluate_scope", Path: connect.NutritionServiceEvaluateScopeProcedure, Method: "POST", Summary: "Evaluate an explicit intake scope", Category: "nutrition"},
	{ID: "nutrition_list_intakes", Path: connect.NutritionServiceListIntakesProcedure, Method: "POST", Summary: "List recorded intake events", Category: "nutrition"},
	{ID: "nutrition_record_intake", Path: connect.NutritionServiceRecordIntakeProcedure, Method: "POST", Summary: "Record or correct an intake event", Category: "nutrition"},
	{ID: "nutrition_get_coverage", Path: connect.NutritionServiceGetCoverageProcedure, Method: "POST", Summary: "Evaluate daily meal and intake coverage", Category: "nutrition"},
	{ID: "nutrition_get_recipe_coverage", Path: connect.NutritionServiceGetRecipeCoverageProcedure, Method: "POST", Summary: "Evaluate pinned recipe portions", Category: "nutrition"},
	{ID: "nutrition_set_meal_intake", Path: connect.NutritionServiceSetMealIntakeProcedure, Method: "POST", Summary: "Record, correct, or undo a meal portion", Category: "nutrition"},
	{ID: "nutrition_record_prepared_intake", Path: connect.NutritionServiceRecordPreparedIntakeProcedure, Method: "POST", Summary: "Record eaten portions from a measured prepared batch", Category: "nutrition"},
	{ID: "nutrition_undo_prepared_intake", Path: connect.NutritionServiceUndoPreparedIntakeProcedure, Method: "POST", Summary: "Reverse one prepared intake and restore its portions", Category: "nutrition"},
}
