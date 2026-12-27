package main

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
)

func TestEveryDeclaredCLICommandHasAnEndpoint(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", ".vrooli", "endpoints.json"))
	if err != nil {
		t.Fatal(err)
	}
	var contract struct {
		CLICommands []struct {
			Name       string `json:"name"`
			EndpointID string `json:"endpoint_id"`
		} `json:"cli_commands"`
		Endpoints []struct {
			ID string `json:"id"`
		} `json:"endpoints"`
	}
	if err := json.Unmarshal(data, &contract); err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, endpoint := range contract.Endpoints {
		ids[endpoint.ID] = true
	}
	for _, command := range contract.CLICommands {
		if command.EndpointID == "" || !ids[command.EndpointID] {
			t.Errorf("%s has no registered endpoint", command.Name)
		}
	}
}

func TestEveryCliSurfaceRouteHasACommand(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "api", "internal", "server", "testdata", "route-surface.json"))
	if err != nil {
		t.Fatal(err)
	}
	var contract struct {
		Routes []struct {
			Method   string   `json:"method"`
			Path     string   `json:"path"`
			Surfaces []string `json:"surfaces"`
		} `json:"routes"`
	}
	if err := json.Unmarshal(data, &contract); err != nil {
		t.Fatal(err)
	}
	source := strings.Builder{}
	_, _ = source.WriteString(boundMethods(t))
	// A command that is more than one call names its procedures in its own code.
	err = filepath.WalkDir("domains", func(path string, _ fs.DirEntry, walkErr error) error {
		if walkErr != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return walkErr
		}
		body, readErr := os.ReadFile(path)
		_, _ = source.Write(body)
		return readErr
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range contract.Routes {
		if !slices.Contains(route.Surfaces, "cli") {
			continue
		}
		if route.Path == "/health" {
			continue
		} // cli-core owns the status probe.
		if !strings.Contains(source.String(), route.Path) {
			t.Errorf("CLI surface route %s %s has no command reference", route.Method, route.Path)
		}
	}
}

// boundMethods lists the full names of every method the manifest binds to a command.
func boundMethods(t *testing.T) string {
	t.Helper()
	manifest, err := cliapp.ParseManifest(onboardingCLIManifest)
	if err != nil {
		t.Fatal(err)
	}
	bound := map[string]bool{}
	for _, group := range manifest.Groups {
		for _, command := range group.Commands {
			bound[command.Binding.Service+"/"+command.Binding.Method] = true
		}
	}
	var names strings.Builder
	protoregistry.GlobalFiles.RangeFiles(func(file protoreflect.FileDescriptor) bool {
		for i := range file.Services().Len() {
			service := file.Services().Get(i)
			for j := range service.Methods().Len() {
				if method := string(service.Methods().Get(j).Name()); bound[string(service.Name())+"/"+method] {
					_, _ = names.WriteString("/" + string(service.FullName()) + "/" + method + "\n")
				}
			}
		}
		return true
	})
	return names.String()
}
