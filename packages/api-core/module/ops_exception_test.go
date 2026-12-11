package module

import "testing"

func TestOpsRESTExceptionPayloads(t *testing.T) {
	got := OpsRESTException("operator report")
	if got.Reason != RESTReasonOpsProbe || got.Note != "operator report" {
		t.Fatalf("reason/note = %q/%q", got.Reason, got.Note)
	}
	if got.ProtoPayloads.Request.Transport != "none" || got.ProtoPayloads.Request.Conformance != "none" {
		t.Fatalf("read request payload = %+v", got.ProtoPayloads.Request)
	}
	for name, payload := range map[string]RESTPayload{
		"response": got.ProtoPayloads.Response,
		"error":    got.ProtoPayloads.Error,
	} {
		if payload.Transport != "json" || payload.Conformance != "external_shape" {
			t.Errorf("%s payload = %+v", name, payload)
		}
	}
}

func TestOpsJSONRESTExceptionPayloads(t *testing.T) {
	got := OpsJSONRESTException("operator mutation")
	if got.Reason != RESTReasonOpsProbe || got.Note != "operator mutation" {
		t.Fatalf("reason/note = %q/%q", got.Reason, got.Note)
	}
	if got.ProtoPayloads.Request.Transport != "json" || got.ProtoPayloads.Request.Conformance != "external_shape" {
		t.Fatalf("request payload = %+v", got.ProtoPayloads.Request)
	}
	if got.ProtoPayloads.Response.Transport != "json" || got.ProtoPayloads.Error.Transport != "json" {
		t.Fatalf("response/error payloads = %+v / %+v", got.ProtoPayloads.Response, got.ProtoPayloads.Error)
	}
}
