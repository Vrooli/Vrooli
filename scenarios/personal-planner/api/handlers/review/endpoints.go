package review

import (
	"github.com/vrooli/api-core/endpoints"
	gc "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review/review_v1connect"
	"personal-planner/internal/module"
)

func deliverySettingsREST(request module.RESTPayload) *module.RESTException {
	return &module.RESTException{
		Reason: endpoints.RESTReasonBrowserSurface,
		Note:   "Private Settings browser controls for opting in to reminder delivery and viewing current acceptance status.",
		ProtoPayloads: &module.RESTProtoPayloads{
			Request:  request,
			Response: module.RESTPayload{Transport: "json", Conformance: "external_shape"},
			Error:    module.RESTPayload{Transport: "json", Conformance: "external_shape"},
		},
	}
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "review_learning", Path: gc.ReviewServiceGetLearningReviewProcedure, Method: "POST", Summary: "Read evidence-linked learning", Description: "Compares confirmed completed-work evidence and shows any currently qualified reserve offer.", Category: "review"},
	{ID: "review_learning_record_evidence", Path: gc.ReviewServiceRecordLearningEvidenceProcedure, Method: "POST", Summary: "Confirm comparable learning evidence", Description: "Links a completed work item to its confirmed full actual or marks changed scope.", Category: "review"},
	{ID: "review_learning_decide", Path: gc.ReviewServiceDecideLearningAdjustmentProcedure, Method: "POST", Summary: "Decide an evidence-linked reserve adjustment", Description: "Dismisses the offer or explicitly applies it to current future planning settings at their revision.", Category: "review"},
	{ID: "review_daily", Path: gc.ReviewServiceGetDailySummaryProcedure, Method: "POST", Summary: "Get daily review", Description: "Summarizes recorded focus and honest coverage for a local day.", Category: "review"},
	{ID: "review_weekly", Path: gc.ReviewServiceGetWeeklySummaryProcedure, Method: "POST", Summary: "Get weekly review", Description: "Summarizes planned time, recorded focus, and honest coverage across a local week.", Category: "review"},
	{ID: "review_reflection", Path: gc.ReviewServiceGetReflectionProcedure, Method: "POST", Summary: "Read review reflection", Description: "Reads the optional reflection for a local day.", Category: "review"},
	{ID: "review_save_reflection", Path: gc.ReviewServiceSaveReflectionProcedure, Method: "POST", Summary: "Save review reflection", Description: "Saves an optional reflection for a local day.", Category: "review"},
	{ID: "review_delivery_settings", Path: deliveryPreferencesPath, Method: "GET", Summary: "Read private notification delivery settings and status", Category: "review", RESTException: deliverySettingsREST(module.RESTPayload{Transport: "none", Conformance: "none"})},
	{ID: "review_save_delivery_settings", Path: deliveryPreferencesPath, Method: "PUT", Summary: "Save notification delivery choices for the linked owner", Category: "review", RESTException: deliverySettingsREST(module.RESTPayload{Transport: "json", Conformance: "external_shape"})},
}
