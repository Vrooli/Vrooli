package work_test

import (
	"testing"

	"personal-planner/handlers/work"
	"personal-planner/internal/module"
)

func TestWorkLifecycleDescriptorsDeclareActualTransportRoles(t *testing.T) {
	type roles struct {
		requestTransport    string
		requestConformance  string
		responseTransport   string
		responseConformance string
	}
	want := map[string]roles{
		"work_lifecycle_list":           {"none", "none", "json", "none"},
		"work_archive":                  {"none", "none", "json", "none"},
		"work_archive_undo":             {"none", "none", "none", "none"},
		"work_permanent_delete_preview": {"none", "none", "json", "none"},
		"work_permanent_delete":         {"none", "none", "none", "none"},
	}
	seen := map[string]bool{}
	for _, endpoint := range work.Endpoints {
		if endpoint.RESTException == nil {
			continue
		}
		seen[endpoint.ID] = true
		payloads := endpoint.RESTException.ProtoPayloads
		if payloads == nil {
			t.Fatalf("%s has RESTException without proto_payloads", endpoint.ID)
		}
		expected, ok := want[endpoint.ID]
		if !ok {
			t.Fatalf("unexpected work lifecycle REST endpoint descriptor %q", endpoint.ID)
		}
		if payloads.Request.Transport != expected.requestTransport || payloads.Request.Conformance != expected.requestConformance {
			t.Errorf("%s request=%s/%s, want %s/%s", endpoint.ID, payloads.Request.Transport, payloads.Request.Conformance, expected.requestTransport, expected.requestConformance)
		}
		if payloads.Response.Transport != expected.responseTransport || payloads.Response.Conformance != expected.responseConformance {
			t.Errorf("%s response=%s/%s, want %s/%s", endpoint.ID, payloads.Response.Transport, payloads.Response.Conformance, expected.responseTransport, expected.responseConformance)
		}
		if payloads.Request.ProtoFullName != "" || payloads.Response.ProtoFullName != "" {
			t.Errorf("%s native JSON request/response must not name a proto message", endpoint.ID)
		}
		if payloads.Request.Conformance == "protojson" || payloads.Response.Conformance == "protojson" {
			t.Errorf("%s native JSON request/response must not claim protojson", endpoint.ID)
		}
		wantError := module.RESTPayload{
			ProtoFullName: "vrooli.personal_planner.v1.shared.ErrorEnvelope",
			Transport:     "json",
			Conformance:   "protojson",
		}
		if payloads.Error != wantError {
			t.Errorf("%s error=%+v, want %+v", endpoint.ID, payloads.Error, wantError)
		}
	}
	if len(seen) != len(want) {
		t.Fatalf("work lifecycle REST endpoint descriptors=%d, want %d", len(seen), len(want))
	}
}
