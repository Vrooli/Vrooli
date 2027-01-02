package diagnostics

import "nutrition-planner/internal/module"

var Endpoints = []module.EndpointDescriptor{{
	ID: "diagnostics_report", Path: "/api/v1/diagnostics", Method: "GET",
	Summary: "Report scoped operational and data-health findings", Category: "operations",
	RESTException: &module.RESTException{
		Reason: module.RESTReasonOpsProbe,
		Note:   "Anonymous workspace data-health report scoped to the server-derived local owner.",
		ProtoPayloads: &module.RESTProtoPayloads{
			Request:  module.RESTPayload{Transport: "query", Conformance: "external_shape"},
			Response: module.RESTPayload{Transport: "json", Conformance: "external_shape"},
			Error:    module.RESTPayload{Transport: "text", Conformance: "external_shape"},
		},
	},
}, {
	ID: "calendar_target", Path: "/api/v1/calendar-target", Method: "GET",
	Summary: "Resolve the optional browser destination for meal calendar links", Category: "operations",
	RESTException: &module.RESTException{
		Reason: module.RESTReasonOpsProbe,
		Note:   "Read-only integration availability probe for the browser handoff.",
		ProtoPayloads: &module.RESTProtoPayloads{
			Request:  module.RESTPayload{Transport: "none", Conformance: "none"},
			Response: module.RESTPayload{Transport: "json", Conformance: "external_shape"},
			Error:    module.RESTPayload{Transport: "none", Conformance: "none"},
		},
	},
}}
