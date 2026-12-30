package portability

import (
	"testing"

	"personal-planner/internal/module"
)

func TestPortabilityRESTDescriptorsDeclareActualTransportRoles(t *testing.T) {
	type roles struct {
		requestTransport    string
		requestConformance  string
		responseTransport   string
		responseConformance string
	}
	want := map[string]roles{
		"portability_export":          {"none", "none", "json", "none"},
		"portability_actuals":         {"none", "none", "text/csv", "none"},
		"portability_calendar":        {"none", "none", "text/calendar", "none"},
		"portability_preview":         {"json", "none", "json", "none"},
		"portability_restore":         {"json", "none", "json", "none"},
		"portability_export_start":    {"none", "none", "json", "none"},
		"portability_export_latest":   {"none", "none", "json", "none"},
		"portability_export_status":   {"none", "none", "json", "none"},
		"portability_export_cancel":   {"none", "none", "json", "none"},
		"portability_export_download": {"none", "none", "json", "none"},
		"portability_import_start":    {"json", "none", "json", "none"},
		"portability_import_latest":   {"none", "none", "json", "none"},
		"portability_import_status":   {"none", "none", "json", "none"},
		"portability_import_cancel":   {"none", "none", "json", "none"},
		"portability_import_apply":    {"none", "none", "json", "none"},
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
			t.Fatalf("unexpected portability REST endpoint descriptor %q", endpoint.ID)
		}
		if payloads.Request.Transport != expected.requestTransport || payloads.Request.Conformance != expected.requestConformance {
			t.Errorf("%s request=%s/%s, want %s/%s", endpoint.ID, payloads.Request.Transport, payloads.Request.Conformance, expected.requestTransport, expected.requestConformance)
		}
		if payloads.Response.Transport != expected.responseTransport || payloads.Response.Conformance != expected.responseConformance {
			t.Errorf("%s response=%s/%s, want %s/%s", endpoint.ID, payloads.Response.Transport, payloads.Response.Conformance, expected.responseTransport, expected.responseConformance)
		}
		if payloads.Request.Conformance == "protojson" || payloads.Response.Conformance == "protojson" {
			t.Errorf("%s native file/JSON request or response must not claim protojson", endpoint.ID)
		}
		if payloads.Error.ProtoFullName != "vrooli.personal_planner.v1.shared.ErrorEnvelope" ||
			payloads.Error.Transport != "json" || payloads.Error.Conformance != "protojson" {
			t.Errorf("%s error=%+v, want shared ErrorEnvelope json/protojson", endpoint.ID, payloads.Error)
		}
	}
	if len(seen) != len(want) {
		t.Fatalf("portability REST endpoint descriptors=%d, want %d", len(seen), len(want))
	}
}
