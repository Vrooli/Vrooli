package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/modules"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"
)

// Check the procedure names in the public reference against the served modules.
// A method described under the wrong service is just as hard to call as one
// that is missing from the reference.
func TestConnectReference(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "reference", "api-endpoints.md"))
	if err != nil {
		t.Fatal(err)
	}
	served := map[string]bool{}
	for _, e := range modules.AllEndpoints() {
		service, method, ok := strings.Cut(strings.TrimPrefix(e.Path, "/"), "/")
		if ok && strings.HasSuffix(service, "Service") {
			served[service[strings.LastIndexByte(service, '.')+1:]+"/"+method] = true
		}
	}
	for _, line := range strings.Split(string(data), "\n") {
		columns := strings.Split(line, "|")
		if len(columns) != 5 {
			continue
		}
		service := strings.Trim(columns[1], " `")
		if service == "Service" || !strings.HasSuffix(service, "Service") {
			continue
		}
		for _, procedure := range strings.Split(columns[2], ",") {
			name := service + "/" + strings.Trim(procedure, " `")
			if !served[name] {
				t.Errorf("unknown or duplicate procedure %s in api-endpoints.md", name)
			}
			delete(served, name)
		}
	}
	for name := range served {
		t.Errorf("missing %s in api-endpoints.md", name)
	}
}

// TestEndpointContract keeps the checked-in public declaration honest in both
// directions. It is intentionally router-derived rather than a second list of
// hand-authored paths, so adding a route without updating the contract fails.
func TestEndpointContract(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", ".vrooli", "endpoints.json"))
	if err != nil {
		t.Fatal(err)
	}
	var declared struct {
		CLICommands []struct {
			Name       string `json:"name"`
			EndpointID string `json:"endpoint_id"`
		} `json:"cli_commands"`
		Endpoints []struct {
			ID     string `json:"id"`
			Path   string `json:"path"`
			Method string `json:"method"`
			CLI    *struct {
				Command string `json:"command"`
			} `json:"cli_mapping"`
		} `json:"endpoints"`
	}
	if err := json.Unmarshal(data, &declared); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	ids := map[string]bool{}
	for _, endpoint := range declared.Endpoints {
		want[endpoint.Method+" "+endpoint.Path] = true
		ids[endpoint.ID] = true
		if endpoint.CLI != nil && endpoint.CLI.Command != "" {
			found := false
			for _, command := range declared.CLICommands {
				if (command.Name == endpoint.CLI.Command || "vrooli-onboarding "+command.Name == endpoint.CLI.Command || strings.TrimPrefix(endpoint.CLI.Command, "vrooli-onboarding ") == command.Name) && command.EndpointID == endpoint.ID {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("endpoint %s cli_mapping %q has no matching cli command", endpoint.ID, endpoint.CLI.Command)
			}
		}
	}
	for _, command := range declared.CLICommands {
		if command.EndpointID == "" || !ids[command.EndpointID] {
			t.Errorf("CLI command %q references unknown endpoint_id %q", command.Name, command.EndpointID)
		}
	}
	got := map[string]bool{}
	err = New(fakecomputer.Auth()).router.Walk(func(route *mux.Route, _ *mux.Router, _ []*mux.Route) error {
		path, pathErr := route.GetPathTemplate()
		methods, methodErr := route.GetMethods()
		if pathErr != nil || methodErr != nil {
			return nil
		}
		for _, method := range methods {
			got[method+" "+path] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range modules.AllEndpoints() {
		got[endpoint.Method+" "+endpoint.Path] = true
	}
	var missing, extra []string
	for key := range want {
		if !got[key] {
			missing = append(missing, key)
		}
	}
	for key := range got {
		if !want[key] {
			extra = append(extra, key)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 || len(extra) > 0 {
		t.Fatalf("endpoint contract drift: missing=%v extra=%v", missing, extra)
	}
}
