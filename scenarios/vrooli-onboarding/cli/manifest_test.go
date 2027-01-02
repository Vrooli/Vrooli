package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	_ "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/auth"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
)

//go:embed manifest.json
var onboardingCLIManifest []byte

type manifestGroup struct {
	Name     string            `json:"name"`
	Commands []manifestCommand `json:"commands"`
	Groups   []manifestGroup   `json:"groups"`
}

type manifestCommand struct {
	Name       string          `json:"name"`
	Binding    json.RawMessage `json:"binding"`
	Governance struct {
		Effect string `json:"effect"`
	} `json:"governance"`
}

// A value on the command line is kept by the shell and seen by every program.
func TestNoCommandTakesAKeyAsAnArgument(t *testing.T) {
	manifest, err := cliapp.ParseManifest(onboardingCLIManifest)
	if err != nil {
		t.Fatal(err)
	}
	group := manifest.FindGroup("credentials")
	if group == nil {
		t.Fatal("the credentials group is missing")
	}
	for _, command := range group.Commands {
		for _, flag := range command.Flags {
			if flag.Name == "value" {
				t.Errorf("credentials %s takes --value", command.Name)
			}
		}
	}
}

func TestCredentialsManifestUsesTypedServiceBindings(t *testing.T) {
	var manifest struct {
		Groups []manifestGroup `json:"groups"`
	}
	if err := json.Unmarshal(onboardingCLIManifest, &manifest); err != nil {
		t.Fatal(err)
	}
	for _, group := range manifest.Groups {
		if group.Name != "credentials" {
			continue
		}
		want := map[string]string{"provision": "ProvisionCredential", "doctor": "DiagnoseCredentials"}
		for _, command := range group.Commands {
			var binding struct{ Kind, Service, Method string }
			if err := json.Unmarshal(command.Binding, &binding); err != nil {
				t.Fatal(err)
			}
			if binding.Kind != "connect-rpc" || binding.Service != "CredentialsService" || binding.Method != want[command.Name] {
				t.Fatalf("credentials %s binding = %+v", command.Name, binding)
			}
		}
		return
	}
	t.Fatal("credentials manifest group not found")
}

func TestCLIManifestDeclaresGovernanceForEveryCommand(t *testing.T) {
	var manifest struct {
		Name   string          `json:"name"`
		Groups []manifestGroup `json:"groups"`
	}
	if err := json.Unmarshal(onboardingCLIManifest, &manifest); err != nil {
		t.Fatalf("manifest JSON: %v", err)
	}
	if manifest.Name != appName {
		t.Fatalf("manifest name = %q, want %q", manifest.Name, appName)
	}
	var visit func([]manifestGroup, string)
	visit = func(groups []manifestGroup, prefix string) {
		for _, group := range groups {
			path := group.Name
			if prefix != "" {
				path = prefix + " " + path
			}
			for _, command := range group.Commands {
				if len(command.Binding) == 0 {
					t.Errorf("%s %s has no binding", path, command.Name)
				}
				if command.Governance.Effect == "" {
					t.Errorf("%s %s has no governance effect", path, command.Name)
				}
			}
			visit(group.Groups, path)
		}
	}
	visit(manifest.Groups, "")
}

func TestCLIManifestMatchesGeneratedProtoSurface(t *testing.T) {
	if err := validateManifestProtoParity(onboardingCLIManifest); err != nil {
		t.Fatal(err)
	}
}

func TestCLIManifestProtoParityHasTeeth(t *testing.T) {
	mutated := bytes.Replace(onboardingCLIManifest, []byte(`"method": "GetReadiness"`), []byte(`"method": "MissingReadiness"`), 1)
	if string(mutated) == string(onboardingCLIManifest) {
		t.Fatal("test fixture did not mutate a manifest binding")
	}
	if err := validateManifestProtoParity(mutated); err == nil {
		t.Fatal("expected a nonexistent Connect method to fail manifest parity")
	}
}

func validateManifestProtoParity(raw []byte) error {
	manifest, err := cliapp.ParseManifest(raw)
	if err != nil {
		return err
	}
	available := map[string]bool{}
	protoregistry.GlobalFiles.RangeFiles(func(file protoreflect.FileDescriptor) bool {
		if !strings.HasPrefix(string(file.Package()), "vrooli.vrooli_onboarding.v1.") {
			return true
		}
		services := file.Services()
		for i := 0; i < services.Len(); i++ {
			service := services.Get(i)
			for j := 0; j < service.Methods().Len(); j++ {
				available[string(service.Name())+"."+string(service.Methods().Get(j).Name())] = true
			}
		}
		return true
	})
	commands := map[string]bool{}
	var walk func([]cliapp.ManifestGroup, string) error
	walk = func(groups []cliapp.ManifestGroup, prefix string) error {
		for _, group := range groups {
			path := group.Name
			if prefix != "" {
				path = prefix + "/" + path
			}
			for _, command := range group.Commands {
				if command.Binding.Kind != "connect-rpc" {
					if command.Architecture == nil || (command.Architecture.Exception == nil && command.Architecture.Primitive == "") {
						return fmt.Errorf("%s/%s has no Connect binding or architecture declaration", path, command.Name)
					}
					continue
				}
				key := command.Binding.BindingKey()
				if !available[key] {
					return fmt.Errorf("%s/%s references unknown generated RPC %s", path, command.Name, key)
				}
				commands[key] = true
			}
			if err := walk(group.Groups, path); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(manifest.Groups, ""); err != nil {
		return err
	}
	omitted := map[string]bool{}
	for _, entry := range manifest.Omitted {
		key := entry.Service + "." + entry.Method
		if !available[key] {
			return fmt.Errorf("omitted entry references unknown generated RPC %s", key)
		}
		if commands[key] {
			return fmt.Errorf("generated RPC %s is both commanded and omitted", key)
		}
		omitted[key] = true
	}
	for key := range available {
		if !commands[key] && !omitted[key] {
			return fmt.Errorf("generated RPC %s has neither a CLI command nor an omitted entry", key)
		}
	}
	return nil
}
