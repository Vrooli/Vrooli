package access_test

import (
	"testing"

	"personal-planner/handlers/access"
)

func TestAccessStatusDescriptorDeclaresNativeJSONRoles(t *testing.T) {
	if len(access.Endpoints) != 1 {
		t.Fatalf("access endpoint descriptors = %d, want 1", len(access.Endpoints))
	}
	endpoint := access.Endpoints[0]
	if endpoint.RESTException == nil || endpoint.RESTException.ProtoPayloads == nil {
		t.Fatalf("access_status has RESTException without proto_payloads")
	}
	payloads := endpoint.RESTException.ProtoPayloads
	want := map[string]struct {
		transport, conformance string
	}{
		"request":  {"none", "none"},
		"response": {"json", "none"},
		"error":    {"json", "none"},
	}
	for role, payload := range map[string]struct{ transport, conformance, proto string }{
		"request":  {payloads.Request.Transport, payloads.Request.Conformance, payloads.Request.ProtoFullName},
		"response": {payloads.Response.Transport, payloads.Response.Conformance, payloads.Response.ProtoFullName},
		"error":    {payloads.Error.Transport, payloads.Error.Conformance, payloads.Error.ProtoFullName},
	} {
		expected := want[role]
		if payload.transport != expected.transport || payload.conformance != expected.conformance {
			t.Errorf("access_status %s=%s/%s, want %s/%s", role, payload.transport, payload.conformance, expected.transport, expected.conformance)
		}
		if payload.proto != "" || payload.conformance == "protojson" {
			t.Errorf("access_status %s must not claim a proto payload: %+v", role, payload)
		}
	}
}
