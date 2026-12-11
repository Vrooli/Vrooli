package module

// OpsRESTException describes a report-shaped JSON endpoint for lifecycle or
// operator callers that does not have a generated Connect method.
func OpsRESTException(note string) *RESTException {
	return &RESTException{
		Reason: RESTReasonOpsProbe,
		Note:   note,
		ProtoPayloads: &RESTProtoPayloads{
			Request:  RESTPayload{Transport: "none", Conformance: "none"},
			Response: RESTPayload{Transport: "json", Conformance: "external_shape"},
			Error:    RESTPayload{Transport: "json", Conformance: "external_shape"},
		},
	}
}

// OpsJSONRESTException is the JSON-request variant for operator mutations.
func OpsJSONRESTException(note string) *RESTException {
	result := OpsRESTException(note)
	result.ProtoPayloads.Request = RESTPayload{Transport: "json", Conformance: "external_shape"}
	return result
}
