package thirdpartyrest

import (
	"testing"

	"github.com/vrooli/api-core/module"
)

func TestJSONDeclaresMethodSpecificRequestAndExternalResponses(t *testing.T) {
	for _, tc := range []struct {
		method    string
		transport string
	}{
		{method: "GET", transport: "none"},
		{method: "POST", transport: "json"},
		{method: "PUT", transport: "json"},
		{method: "PATCH", transport: "json"},
		{method: "DELETE", transport: "none"},
	} {
		got := JSON(tc.method)
		if got.Reason != module.RESTReasonThirdPartyShape {
			t.Errorf("%s reason = %q", tc.method, got.Reason)
		}
		if got.ProtoPayloads.Request.Transport != tc.transport {
			t.Errorf("%s request transport = %q, want %q", tc.method, got.ProtoPayloads.Request.Transport, tc.transport)
		}
		if got.ProtoPayloads.Request.Conformance != map[string]string{"none": "none", "json": "external_shape"}[tc.transport] {
			t.Errorf("%s request conformance = %q", tc.method, got.ProtoPayloads.Request.Conformance)
		}
		for name, payload := range map[string]module.RESTPayload{
			"response": got.ProtoPayloads.Response,
			"error":    got.ProtoPayloads.Error,
		} {
			if payload.Transport != "json" || payload.Conformance != "external_shape" {
				t.Errorf("%s %s payload = %+v", tc.method, name, payload)
			}
		}
	}
}
