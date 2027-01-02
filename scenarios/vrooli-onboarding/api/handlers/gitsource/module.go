package gitsource

import (
	"connectrpc.com/connect"
	gitsourceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/gitsource/gitsourcev1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	internal "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/gitsource"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/module"
)

// Module mounts GitSourceService with mutation authorization and the request
// proof forwarder needed for the narrow deployment-manager call.
func Module(service *internal.Service, targetInterceptors ...connect.Interceptor) module.Module {
	interceptors := []connect.Interceptor{authz.MutationInterceptor()}
	interceptors = append(interceptors, targetInterceptors...)
	path, handler := gitsourceconnect.NewGitSourceServiceHandler(NewConnectHandler(service), connect.WithInterceptors(interceptors...))
	return module.Connect("gitsource", path, internal.WithRequest(handler), Endpoints)
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "gitsource_inspect", Path: gitsourceconnect.GitSourceServiceInspectGitSourceProcedure, Method: "POST", Summary: "Inspect a Git source", Description: "Pins and inspects a Git repository without executing it. Returns the immutable revision, setup requirements and an opaque review handle. The repository locator is never returned.", Category: "library"},
	{ID: "gitsource_execute", Path: gitsourceconnect.GitSourceServiceExecuteGitSourceProcedure, Method: "POST", Summary: "Build a reviewed Git source", Description: "Builds only the exact reviewed pinned source on the deployment-manager owner. Unsigned or unverified packages never become installable.", Category: "library"},
	{ID: "gitsource_bind", Path: gitsourceconnect.GitSourceServiceBindGitSourceProcedure, Method: "POST", Summary: "Bind separately signed Git release media", Description: "Imports already-signed matching release content for the exact reviewed source, including the matching desktop startup proof when the reviewed build is a desktop candidate. The producer verifies the publisher signature, artifact and startup proof; the browser never sends paths.", Category: "library"},
	{ID: "gitsource_plan", Path: gitsourceconnect.GitSourceServicePlanGitSourceProcedure, Method: "POST", Summary: "Plan a verified Git package", Description: "Hands a verified signed package to the existing shared package planner by opaque handle and returns the existing review handle.", Category: "library"},
}
