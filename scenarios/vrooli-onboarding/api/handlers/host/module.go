package host

import (
	"connectrpc.com/connect"
	hostv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/host/hostv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/host"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/module"
)

func Module(service host.Service, targetInterceptors ...connect.Interceptor) module.Module {
	interceptors := []connect.Interceptor{authz.MutationInterceptor()}
	interceptors = append(interceptors, targetInterceptors...)
	path, handler := hostv1connect.NewHostServiceHandler(NewConnectHandler(service), connect.WithInterceptors(interceptors...))
	return module.Connect("host", path, handler, Endpoints)
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "host_requirements", Path: hostv1connect.HostServiceListHostRequirementsProcedure, Method: "POST", Summary: "List host requirements", Description: "Returns typed host tools and safeguards for a selected target.", Category: "host"},
	{ID: "host_catalog", Path: hostv1connect.HostServiceListHostCatalogProcedure, Method: "POST", Summary: "List optional host setup catalog", Description: "Returns the searchable optional host setup list with truthful states, costs, risks and supported operations.", Category: "host"},
	{ID: "host_portable_media_plan", Path: hostv1connect.HostServicePlanPortableMediaProcedure, Method: "POST", Summary: "Review portable FFmpeg plan", Description: "Builds the read-only reviewed install or explicit removal plan for the optional portable FFmpeg and FFprobe pair.", Category: "host"},
	{ID: "host_portable_media_apply", Path: hostv1connect.HostServiceApplyPortableMediaProcedure, Method: "POST", Summary: "Apply reviewed portable FFmpeg plan", Description: "Applies one explicitly approved portable FFmpeg install or separately reviewed removal digest.", Category: "host"},
	{ID: "host_portable_media_recheck", Path: hostv1connect.HostServiceRecheckPortableMediaProcedure, Method: "POST", Summary: "Recheck portable FFmpeg", Description: "Independently rechecks the installed portable FFmpeg and FFprobe pair.", Category: "host"},
	{ID: "host_account_tool_plan", Path: hostv1connect.HostServicePlanAccountToolProcedure, Method: "POST", Summary: "Review optional account tool plan", Description: "Builds the read-only reviewed plan for one optional approved tool in the local account. Changes nothing.", Category: "host"},
	{ID: "host_account_tool_apply", Path: hostv1connect.HostServiceApplyAccountToolProcedure, Method: "POST", Summary: "Apply reviewed optional account tool plan", Description: "Applies one explicitly approved optional account tool plan with the exact reviewed digest.", Category: "host"},
	{ID: "host_patch_safeguard_config", Path: hostv1connect.HostServicePatchHostSafeguardConfigProcedure, Method: "POST", Summary: "Patch safeguard configuration", Description: "Commits one typed safeguard configuration value.", Category: "host"},
	{ID: "host_set_recipient", Path: hostv1connect.HostServiceSetNotificationRecipientProcedure, Method: "POST", Summary: "Set notification recipient", Description: "Commits the notification recipient for the selected host.", Category: "host"},
}
