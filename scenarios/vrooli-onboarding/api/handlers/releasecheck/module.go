package releasecheckhandler

import (
	"connectrpc.com/connect"
	managedv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/managed/managedv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/module"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/releasecheck"
)

func Module(service *releasecheck.Service, targetInterceptors ...connect.Interceptor) module.Module {
	interceptors := []connect.Interceptor{authz.MutationInterceptor()}
	interceptors = append(interceptors, targetInterceptors...)
	path, handler := managedv1connect.NewReleaseServiceHandler(NewConnectHandler(service), connect.WithInterceptors(interceptors...))
	return module.Connect("releasecheck", path, handler, Endpoints)
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "release_check", Path: managedv1connect.ReleaseServiceCheckReleaseProcedure, Method: "POST", Summary: "Check a configured release location for a stable signed release", Description: "Explicitly resolves metadata for one signed stable exact release from a server-configured source id for the local target and managed or full setup profile. Advice only: never installs, elevates, changes trust or replaces exact review and confirmation. No ordinary status call performs this check.", Category: "host"},
}
