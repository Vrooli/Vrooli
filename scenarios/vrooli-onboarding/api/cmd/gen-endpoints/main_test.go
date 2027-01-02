package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/module"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/modules"
)

var manifest = filepath.Join("..", "..", "..", "cli", "manifest.json")

func TestValidateTransportRejectsUnregisteredREST(t *testing.T) {
	if err := validateTransport([]module.EndpointDescriptor{{ID: "bad", Path: "/api/v1/bad"}}); err == nil {
		t.Fatal("expected an untagged REST endpoint to be rejected")
	}
}

func TestRESTPayloadsFollowTheTransport(t *testing.T) {
	jsonBody := module.RESTPayload{Transport: "json", Conformance: "external_shape"}
	want := map[string]module.RESTProtoPayloads{
		"handoff_rest": {Request: jsonBody, Response: jsonBody, Error: jsonBody},
		"library_icon": {
			Request:  module.RESTPayload{Transport: "none", Conformance: "none"},
			Response: module.RESTPayload{Transport: "binary", Conformance: "external_shape"},
			Error:    module.RESTPayload{Transport: "text", Conformance: "external_shape"},
		},
	}
	for _, endpoint := range modules.AllEndpoints() {
		shape, ok := want[endpoint.ID]
		if !ok {
			continue
		}
		if endpoint.RESTException == nil || endpoint.RESTException.ProtoPayloads == nil || *endpoint.RESTException.ProtoPayloads != shape {
			t.Fatalf("incorrect payloads for %s", endpoint.ID)
		}
		delete(want, endpoint.ID)
	}
	if len(want) != 0 {
		t.Fatalf("missing endpoints: %v", want)
	}
	incomplete := &module.RESTException{Reason: module.RESTReasonThirdPartyShape}
	row := []module.EndpointDescriptor{{ID: "bad", Path: "/api/bad", RESTException: incomplete}}
	if validateTransport(row) == nil {
		t.Fatal("accepted a REST endpoint without payload declarations")
	}
	incomplete.ProtoPayloads = &module.RESTProtoPayloads{Request: jsonBody, Response: jsonBody}
	if validateTransport(row) == nil {
		t.Fatal("accepted a REST endpoint without an error declaration")
	}
}

func TestGenerateCheckRequiresAllModuleMetadata(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "endpoints.json")
	if err := os.WriteFile(path, []byte(`{"endpoints":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := generate(path, manifest, true); err == nil {
		t.Fatal("expected missing module endpoint metadata to fail")
	}
}

func TestGenerateWritesExactlyWhatIsServed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "endpoints.json")
	if err := os.WriteFile(path, []byte(`{"service":"demo","cli_commands":[{"name":"gone"}],"endpoints":[{"id":"gone","path":"/api/v1/gone","method":"GET"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := generate(path, manifest, false); err != nil {
		t.Fatal(err)
	}
	if err := generate(path, manifest, true); err != nil {
		t.Fatalf("a fresh catalog is stale: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var written catalog
	if err := json.Unmarshal(data, &written); err != nil {
		t.Fatal(err)
	}
	if written.Service != "demo" {
		t.Errorf("the rest of the catalog changed: %s", data[:200])
	}
	if at := slices.IndexFunc(written.CLICommands, func(command cliCommand) bool { return command.Name == "library list" }); at < 0 || written.CLICommands[at].EndpointID == "" {
		t.Errorf("commands = %+v", written.CLICommands)
	}
	if slices.ContainsFunc(written.CLICommands, func(command cliCommand) bool { return command.Name == "gone" }) {
		t.Error("a command that is not in the manifest is still listed")
	}
	if want := modules.AllEndpoints(); len(written.Endpoints) != len(want) || written.Endpoints[0].ID != want[0].ID {
		t.Errorf("catalog has %d rows, the modules serve %d", len(written.Endpoints), len(want))
	}
}

func TestACommandWithoutAnEndpointIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manifest.json")
	if err := os.WriteFile(path, []byte(`{"groups":[{"name":"old","commands":[{"name":"run","binding":{"service":"GoneService","method":"Run"}}]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := commandsFor(path, modules.AllEndpoints()); err == nil {
		t.Error("a command calls something that nobody serves")
	}
}
