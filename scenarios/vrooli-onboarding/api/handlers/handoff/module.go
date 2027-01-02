// Package handoff serves the choices for another computer to the parts of Vrooli that set it up.
package handoff

import (
	"connectrpc.com/connect"
	selectionconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/selection/selectionv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/handoff"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/module"
)

func Module(service handoff.Service, targetInterceptors ...connect.Interceptor) module.Module {
	interceptors := []connect.Interceptor{authz.MutationInterceptor()}
	interceptors = append(interceptors, targetInterceptors...)
	path, handler := selectionconnect.NewSelectionServiceHandler(NewConnectHandler(service), connect.WithCodec(&strictJSONCodec{name: "json"}), connect.WithCodec(&strictJSONCodec{name: "json; charset=utf-8"}), connect.WithInterceptors(interceptors...))
	return module.Connect("handoff", path, handler, Endpoints)
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "handoff", Path: selectionconnect.SelectionServiceCreateHandoffProcedure, Method: "POST", Summary: "Create onboarding handoff", Category: "handoff"},
	{ID: "handoff_get", Path: selectionconnect.SelectionServiceGetHandoffProcedure, Method: "POST", Summary: "Resolve onboarding handoff", Category: "handoff"},
	{ID: "handoff_rest", Path: "/api/v2/handoff", Method: "POST", Summary: "Create bridge onboarding handoff", Category: "handoff",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonThirdPartyShape,
			Note:   "Bridge sends and receives its own JSON envelope. The service checks the same authorization and selection as the Connect procedure.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "json", Conformance: "external_shape"},
				Response: module.RESTPayload{Transport: "json", Conformance: "external_shape"},
				Error:    module.RESTPayload{Transport: "json", Conformance: "external_shape"},
			},
		},
	},
}
