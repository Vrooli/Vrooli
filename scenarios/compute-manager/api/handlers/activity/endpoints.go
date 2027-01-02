package activity

import (
	"compute-manager/internal/module"

	activityconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/activity/activity_v1connect"
)

// Endpoints describes ActivityService.
var Endpoints = []module.EndpointDescriptor{
	{ID: "activity_list", Path: activityconnect.ActivityServiceListActivityProcedure, Method: "POST", Summary: "List what needs you and what happened", Category: "activity"},
	{ID: "activity_get_notices", Path: activityconnect.ActivityServiceGetNoticesProcedure, Method: "POST", Summary: "Read which notices are sent and where", Category: "activity"},
	{ID: "activity_set_notices", Path: activityconnect.ActivityServiceSetNoticesProcedure, Method: "POST", Summary: "Choose which notices are sent", Category: "activity"},
}
