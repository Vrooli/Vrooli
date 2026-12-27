package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"testing"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/modules"
)

type routeSurfaceEntry struct {
	Method         string   `json:"method"`
	Path           string   `json:"path"`
	Surfaces       []string `json:"surfaces"`
	InternalReason string   `json:"internal_reason"`
}

func TestEveryRegisteredRouteIsInTheSurfaceContract(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "route-surface.json"))
	if err != nil {
		t.Fatal(err)
	}
	var contract struct {
		Routes []routeSurfaceEntry `json:"routes"`
	}
	if err := json.Unmarshal(data, &contract); err != nil {
		t.Fatal(err)
	}
	contractRoutes := map[string]routeSurfaceEntry{}
	for _, route := range contract.Routes {
		key := route.Method + " " + route.Path
		if _, exists := contractRoutes[key]; exists {
			t.Fatalf("duplicate route contract entry %s", key)
		}
		contractRoutes[key] = route
		if len(route.Surfaces) == 0 && route.InternalReason == "" {
			t.Errorf("%s has no surface and no internal_reason", key)
		}
	}

	source, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	pattern := regexp.MustCompile(`Handle(?:Func)?\("([^"]+)"[^\n]*\)\.Methods\("([A-Z]+)"\)`)
	registered := map[string]bool{}
	for _, match := range pattern.FindAllStringSubmatch(string(source), -1) {
		registered[match[2]+" "+match[1]] = true
	}
	for _, endpoint := range modules.AllEndpoints() {
		registered[endpoint.Method+" "+endpoint.Path] = true
	}
	if len(registered) != len(contractRoutes) {
		t.Fatalf("registered route count = %d, contract count = %d; registered=%v contract=%v", len(registered), len(contractRoutes), sortedKeys(registered), sortedEntryKeys(contractRoutes))
	}
	for key := range registered {
		if _, ok := contractRoutes[key]; !ok {
			t.Errorf("registered route missing from contract: %s", key)
		}
	}
	for key := range contractRoutes {
		if !registered[key] {
			t.Errorf("contract route is not registered: %s", key)
		}
	}
}

func TestEveryOnboardingProcedureHasExplicitAuthorizationClassification(t *testing.T) {
	for _, entry := range modules.AllProtoFiles() {
		services := entry.File.Services()
		for serviceIndex := 0; serviceIndex < services.Len(); serviceIndex++ {
			service := services.Get(serviceIndex)
			methods := service.Methods()
			for methodIndex := 0; methodIndex < methods.Len(); methodIndex++ {
				procedure := "/" + string(service.FullName()) + "/" + string(methods.Get(methodIndex).Name())
				if _, ok := authz.ClassifyProcedure(procedure); !ok {
					t.Errorf("procedure %s has no explicit authorization classification", procedure)
				}
			}
		}
	}
}

func sortedKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sortedEntryKeys(values map[string]routeSurfaceEntry) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
