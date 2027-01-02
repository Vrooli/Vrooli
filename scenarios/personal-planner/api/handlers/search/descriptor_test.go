package search

import (
	"testing"

	"personal-planner/internal/module"
)

func TestSearchDescriptorDeclaresActualTransportRoles(t *testing.T) {
	if len(Endpoints) != 1 {
		t.Fatalf("search endpoint descriptors = %d, want 1", len(Endpoints))
	}
	endpoint := Endpoints[0]
	if endpoint.RESTException == nil || endpoint.RESTException.ProtoPayloads == nil {
		t.Fatalf("search_workspace_titles has RESTException without proto_payloads")
	}
	payloads := endpoint.RESTException.ProtoPayloads
	if payloads.Request.Transport != "json" || payloads.Request.Conformance != "none" || payloads.Request.ProtoFullName != "" {
		t.Errorf("search request=%+v, want native json/none", payloads.Request)
	}
	if payloads.Response.Transport != "json" || payloads.Response.Conformance != "none" || payloads.Response.ProtoFullName != "" {
		t.Errorf("search response=%+v, want native json/none", payloads.Response)
	}
	wantError := module.RESTPayload{
		ProtoFullName: "vrooli.personal_planner.v1.shared.ErrorEnvelope",
		Transport:     "json",
		Conformance:   "protojson",
	}
	if payloads.Error != wantError {
		t.Errorf("search error=%+v, want %+v", payloads.Error, wantError)
	}
}
