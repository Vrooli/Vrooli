// Package module defines the domain-module seam: each feature in the API
// (notes, health, …) returns a Module from its handlers package, and main.go
// passes the slice into server.New. The server iterates and calls Mount on
// each — there is no central routes.go, no per-domain field on server.Deps,
// and no manual editing of .vrooli/endpoints.json.
//
// The endpoint descriptor types are the fleet-wide canonical shapes defined
// once in github.com/vrooli/api-core/endpoints and re-exported here as type
// aliases, so every construction site (EndpointDescriptor{…}, RESTReasonOpsProbe,
// …) stays unchanged while the shape lives in exactly one place. Only the
// mux-coupled Module seam is local to the scenario.
package module

import (
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/endpoints"
)

// Module is the contract every API feature exposes to the server.
//
//   - Name is for diagnostics ("notes", "health", "tasks"). Free-form;
//     server does not interpret it.
//   - Mount registers the module's routes (and any subrouter middleware)
//     on the production router. Called once during server.New.
//   - Endpoints describes each route in machine-readable form for the
//     codegen pipeline that emits .vrooli/endpoints.json.
type Module struct {
	Name      string
	Mount     func(r *mux.Router)
	Endpoints []EndpointDescriptor
}

// Canonical endpoint-descriptor types, re-exported from api-core/endpoints.
type (
	EndpointDescriptor = endpoints.EndpointDescriptor
	RESTReason         = endpoints.RESTReason
	RESTException      = endpoints.RESTException
	RESTProtoPayloads  = endpoints.RESTProtoPayloads
	RESTPayload        = endpoints.RESTPayload
	Schema             = endpoints.Schema
	ErrorDesc          = endpoints.ErrorDesc
	Example            = endpoints.Example
)

// Canonical REST-exception reasons, re-exported from api-core/endpoints.
const (
	RESTReasonMultipartUpload = endpoints.RESTReasonMultipartUpload
	RESTReasonWebhookReceiver = endpoints.RESTReasonWebhookReceiver
	RESTReasonThirdPartyShape = endpoints.RESTReasonThirdPartyShape
	RESTReasonOpsProbe        = endpoints.RESTReasonOpsProbe
	RESTReasonBrowserSurface  = endpoints.RESTReasonBrowserSurface
)

// REST payload constructors return fresh values so endpoint descriptors never
// share mutable payload pointers. Native Planner handlers encode Go structs
// and files directly, so their payloads do not claim protojson; only errors
// written through httpx use the shared ErrorEnvelope proto message.
func BodylessPayload() RESTPayload {
	return RESTPayload{Transport: "none", Conformance: "none"}
}

func ManualJSONPayload() RESTPayload {
	return RESTPayload{Transport: "json", Conformance: "none"}
}

func ErrorEnvelopePayload() RESTPayload {
	return RESTPayload{
		ProtoFullName: "vrooli.personal_planner.v1.shared.ErrorEnvelope",
		Transport:     "json",
		Conformance:   "protojson",
	}
}

func FilePayload(contentType string) RESTPayload {
	return RESTPayload{Transport: contentType, Conformance: "none"}
}

// NewRESTException builds a fresh exception and payload set for one endpoint
// role. Callers own the reason and note; the request, response, and error
// payloads are explicit so each endpoint keeps its actual transport semantics.
func NewRESTException(reason RESTReason, note string, request, response, errorPayload RESTPayload) *RESTException {
	return &RESTException{
		Reason: reason,
		Note:   note,
		ProtoPayloads: &RESTProtoPayloads{
			Request:  request,
			Response: response,
			Error:    errorPayload,
		},
	}
}
