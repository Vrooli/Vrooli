package sourceintake

import (
	"testing"

	"personal-planner/internal/module"
)

func TestSourceIntakeRESTDescriptorsDeclareActualTransportRoles(t *testing.T) {
	type roles struct {
		requestTransport    string
		requestConformance  string
		responseTransport   string
		responseConformance string
		errorTransport      string
		errorConformance    string
	}
	want := map[string]roles{
		"source_intake_retired":        {"none", "none", "json", "none", "json", "none"},
		"source_intake_activity_list":  {"none", "none", "json", "none", "json", "protojson"},
		"source_intake_activity_get":   {"none", "none", "json", "none", "json", "protojson"},
		"source_intake_activity_watch": {"json", "none", "json", "none", "json", "protojson"},
	}
	seen := map[string]bool{}
	for _, endpoint := range Endpoints {
		if endpoint.RESTException == nil {
			continue
		}
		seen[endpoint.ID] = true
		payloads := endpoint.RESTException.ProtoPayloads
		if payloads == nil {
			t.Fatalf("%s has RESTException without proto_payloads", endpoint.ID)
		}
		for role, payload := range map[string]module.RESTPayload{
			"request": payloads.Request, "response": payloads.Response, "error": payloads.Error,
		} {
			if payload.Transport == "" || payload.Conformance == "" {
				t.Fatalf("%s %s role is missing transport or conformance: %+v", endpoint.ID, role, payload)
			}
		}
		expected, ok := want[endpoint.ID]
		if !ok {
			t.Fatalf("unexpected source-intake REST endpoint descriptor %q", endpoint.ID)
		}
		if payloads.Request.Transport != expected.requestTransport || payloads.Request.Conformance != expected.requestConformance {
			t.Errorf("%s request=%s/%s, want %s/%s", endpoint.ID, payloads.Request.Transport, payloads.Request.Conformance, expected.requestTransport, expected.requestConformance)
		}
		if payloads.Response.Transport != expected.responseTransport || payloads.Response.Conformance != expected.responseConformance {
			t.Errorf("%s response=%s/%s, want %s/%s", endpoint.ID, payloads.Response.Transport, payloads.Response.Conformance, expected.responseTransport, expected.responseConformance)
		}
		if payloads.Request.Conformance == "protojson" || payloads.Response.Conformance == "protojson" {
			t.Errorf("%s native JSON request or response must not claim protojson", endpoint.ID)
		}
		if payloads.Error.Transport != expected.errorTransport || payloads.Error.Conformance != expected.errorConformance {
			t.Errorf("%s error=%s/%s, want %s/%s", endpoint.ID, payloads.Error.Transport, payloads.Error.Conformance, expected.errorTransport, expected.errorConformance)
		}
		if payloads.Error.Conformance == "protojson" && payloads.Error.ProtoFullName != "vrooli.personal_planner.v1.shared.ErrorEnvelope" {
			t.Errorf("%s protojson error must use shared ErrorEnvelope, got %q", endpoint.ID, payloads.Error.ProtoFullName)
		}
		if payloads.Error.Conformance != "protojson" && payloads.Error.ProtoFullName != "" {
			t.Errorf("%s native JSON error must not name a proto message, got %q", endpoint.ID, payloads.Error.ProtoFullName)
		}
	}
	if len(seen) != len(want) {
		t.Fatalf("source-intake REST endpoint descriptors=%d, want %d", len(seen), len(want))
	}
}
