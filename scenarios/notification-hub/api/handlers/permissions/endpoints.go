package permissions

import (
	"net/http"

	connectv1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/permissions/permissionsv1connect"
	"notification-hub/internal/module"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "permissions_get_policy", Path: connectv1.PermissionPolicyServiceGetPolicyProcedure, Method: http.MethodPost, Summary: "Read the Notification Hub permission catalog, active grants and change history", Category: "permissions"},
	{ID: "permissions_update_policy", Path: connectv1.PermissionPolicyServiceUpdatePolicyProcedure, Method: http.MethodPost, Summary: "Update Notification Hub permissions using an expected policy revision", Category: "permissions"},
	{ID: "permissions_set_protection_suspension", Path: connectv1.PermissionPolicyServiceSetProtectionSuspensionProcedure, Method: http.MethodPost, Summary: "Set or end a bounded Notification Hub testing window as the owner", Category: "permissions"},
	{ID: "permissions_request_change", Path: connectv1.PermissionPolicyServiceRequestChangeProcedure, Method: http.MethodPost, Summary: "Submit a Portfolio Steward permission proposal for owner approval", Category: "permissions"},
	{ID: "permissions_apply_approved_change", Path: connectv1.PermissionPolicyServiceApplyApprovedChangeProcedure, Method: http.MethodPost, Summary: "Apply a permission proposal after its exact owner approval ask is approved", Category: "permissions"},
}
