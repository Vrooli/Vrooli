package domains

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
)

func TestPermissionDecisionListAndReadUseSharedRegistryPrimitives(t *testing.T) {
	data, err := os.ReadFile("../manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Groups []struct {
			Name     string `json:"name"`
			Commands []struct {
				Name    string `json:"name"`
				Binding struct {
					Kind    string `json:"kind"`
					Service string `json:"service"`
					Method  string `json:"method"`
				} `json:"binding"`
				Governance struct {
					Effect string `json:"effect"`
				} `json:"governance"`
				Architecture struct {
					Primitive string `json:"primitive"`
				} `json:"architecture"`
			} `json:"commands"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	var permissions *struct {
		Name     string `json:"name"`
		Commands []struct {
			Name    string `json:"name"`
			Binding struct {
				Kind    string `json:"kind"`
				Service string `json:"service"`
				Method  string `json:"method"`
			} `json:"binding"`
			Governance struct {
				Effect string `json:"effect"`
			} `json:"governance"`
			Architecture struct {
				Primitive string `json:"primitive"`
			} `json:"architecture"`
		} `json:"commands"`
	}
	for i := range manifest.Groups {
		if manifest.Groups[i].Name == "permissions" {
			permissions = &manifest.Groups[i]
			break
		}
	}
	if permissions == nil {
		t.Fatal("permissions command group missing")
	}
	for _, want := range []struct{ name, method string }{{"list", "ListPermissions"}, {"read", "ReadPermission"}} {
		found := false
		for _, command := range permissions.Commands {
			if command.Name == want.name {
				found = true
				if command.Binding.Kind != "connect-rpc" || command.Binding.Service != "PermissionRegistryService" || command.Binding.Method != want.method || command.Governance.Effect != "read" || command.Architecture.Primitive != "proto_list" {
					t.Fatalf("permissions %s route diverged from shared read registry: %+v", want.name, command)
				}
			}
		}
		if !found {
			t.Fatalf("permissions %s command missing", want.name)
		}
	}
	_, nested, err := LoadManifestGroups(&cliapp.ScenarioApp{}, data)
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range nested {
		if group.Name == "permissions" {
			return
		}
	}
	t.Fatal("permissions commands did not load into the shared CLI surface")
}
