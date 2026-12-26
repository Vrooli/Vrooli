package thirdpartyrest

import "github.com/vrooli/api-core/module"

// JSON describes the device-control JSON envelope used while owner-specific
// request and response shapes remain outside generated Connect contracts.
func JSON(method string) *module.RESTException {
	request := module.RESTPayload{Transport: "none", Conformance: "none"}
	if method == "POST" || method == "PUT" || method == "PATCH" {
		request = module.RESTPayload{Transport: "json", Conformance: "external_shape"}
	}
	return &module.RESTException{
		Reason: module.RESTReasonThirdPartyShape,
		Note:   "Scenario-owned JSON projection remains REST until its proto envelope is published.",
		ProtoPayloads: &module.RESTProtoPayloads{
			Request:  request,
			Response: module.RESTPayload{Transport: "json", Conformance: "external_shape"},
			Error:    module.RESTPayload{Transport: "json", Conformance: "external_shape"},
		},
	}
}
