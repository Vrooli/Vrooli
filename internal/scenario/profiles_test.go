//nolint:goconst // test data deliberately reuses stable scenario fixtures.
package scenario

import (
	"slices"
	"strings"
	"testing"
)

func TestSelectProfileUsesOnlyOwnerDeclaredComponentsAndPorts(t *testing.T) {
	manifest := ServiceManifest{
		Ports: map[string]Port{
			"api": {EnvVar: "API_PORT", Range: "15000-19999"},
			"ui":  {EnvVar: "UI_PORT", Range: "20000-24999"},
		},
		Components: map[string]Component{
			"api":     {Role: "api", Run: ComponentRun{Port: "api", Env: map[string]string{"AUDIO_ENABLE_LAB_API": "false"}}},
			"ui":      {Role: "ui", Run: ComponentRun{Port: "ui"}},
			"lab-api": {Role: "api", Run: ComponentRun{Port: "api", Env: map[string]string{"AUDIO_ENABLE_LAB_API": "true"}}},
		},
		Lifecycle: Lifecycle{Health: &HealthConfig{
			Endpoints: HealthEndpoints{API: "/health", UI: "/health"},
			Checks: []HealthCheck{
				{Name: "api_endpoint", Target: "http://localhost:${API_PORT}/health", Critical: true},
				{Name: "ui_endpoint", Target: "http://localhost:${UI_PORT}/health"},
			},
		}},
		Profiles: map[string]ComponentProfile{
			"default": {Components: []string{"api", "ui"}, Ports: []string{"api", "ui"}},
			"lab":     {Components: []string{"lab-api"}, Ports: []string{"api"}},
		},
	}
	if err := manifest.ValidateProfiles(); err != nil {
		t.Fatalf("ValidateProfiles: %v", err)
	}
	item := Scenario{Slug: "audio-tools", Manifest: manifest}

	product, err := item.SelectProfile("live")
	if err != nil {
		t.Fatalf("SelectProfile(live): %v", err)
	}
	if product.Profile != "default" || len(product.Manifest.Components) != 2 || len(product.Manifest.Ports) != 2 {
		t.Fatalf("product profile = %q, components=%v ports=%v", product.Profile, mapKeys(product.Manifest.Components), mapKeys(product.Manifest.Ports))
	}

	lab, err := item.SelectProfile("lab")
	if err != nil {
		t.Fatalf("SelectProfile(lab): %v", err)
	}
	if lab.Profile != "lab" || len(lab.Manifest.Components) != 1 || lab.Manifest.Components["lab-api"].Run.Env["AUDIO_ENABLE_LAB_API"] != "true" {
		t.Fatalf("lab profile = %q, components=%v", lab.Profile, mapKeys(lab.Manifest.Components))
	}
	if len(lab.Manifest.Ports) != 1 || lab.Manifest.Ports["api"].EnvVar != "API_PORT" {
		t.Fatalf("lab ports = %v, want only API_PORT", mapKeys(lab.Manifest.Ports))
	}
	if lab.Manifest.HealthConfig().Endpoints.UI != "" || len(lab.Manifest.HealthConfig().Checks) != 1 || lab.Manifest.HealthConfig().Checks[0].Name != "api_endpoint" {
		t.Fatalf("lab profile retained unrelated health checks: %+v", lab.Manifest.HealthConfig())
	}
	if _, err := item.SelectProfile("arbitrary"); err == nil || !strings.Contains(err.Error(), "no declared component profile") {
		t.Fatalf("undeclared profile error = %v", err)
	}
	if _, err := lab.SelectProfile("other"); err == nil {
		t.Fatal("reselecting an already narrowed profile must fail")
	}
}

func TestProfilesRequireDefaultAndExactComponentPortContract(t *testing.T) {
	base := ServiceManifest{
		Ports:      map[string]Port{"api": {EnvVar: "API_PORT"}},
		Components: map[string]Component{"api": {Role: "api", Run: ComponentRun{Port: "api"}}},
	}
	for name, profiles := range map[string]map[string]ComponentProfile{
		"missing default":   {"lab": {Components: []string{"api"}, Ports: []string{"api"}}},
		"unknown component": {"default": {Components: []string{"missing"}}},
		"omitted port":      {"default": {Components: []string{"api"}}},
		"unused port":       {"default": {Components: []string{"api"}, Ports: []string{"api"}}, "lab": {Components: []string{"api"}, Ports: []string{"api", "missing"}}},
	} {
		t.Run(name, func(t *testing.T) {
			candidate := base
			candidate.Profiles = profiles
			if err := candidate.ValidateProfiles(); err == nil {
				t.Fatal("expected invalid profile declaration")
			}
		})
	}
}

func TestGoSourceIdentitySymbolIsRestrictedToGoBuildsAndSafeSymbols(t *testing.T) {
	for name, build := range map[string]ComponentBuild{
		"valid module symbol":  {Kind: "go_module", SourceIdentitySymbol: "audio-tools/internal/buildidentity.SourceIdentity"},
		"dotted module domain": {Kind: "go_module", SourceIdentitySymbol: "example.com/audio-tools/buildidentity.SourceIdentity"},
		"non-Go builder":       {Kind: "pnpm_vite", SourceIdentitySymbol: "example.BuildID"},
		"linker arguments":     {Kind: "go_module", SourceIdentitySymbol: "example.BuildID -X evil.Value=x"},
	} {
		t.Run(name, func(t *testing.T) {
			manifest := ServiceManifest{Components: map[string]Component{"api": {Build: build}}}
			if name == "valid module symbol" || name == "dotted module domain" {
				if err := manifest.ValidateProfiles(); err != nil {
					t.Fatalf("valid source identity symbol rejected: %v", err)
				}
				return
			}
			if err := manifest.ValidateProfiles(); err == nil {
				t.Fatal("invalid source identity declaration accepted")
			}
		})
	}
}

func TestComponentGoBuildTagsAreValidated(t *testing.T) {
	for name, tc := range map[string]struct {
		kind string
		tags []string
		ok   bool
	}{
		"valid":               {kind: "go_module", tags: []string{"audio_lab", "integration2"}, ok: true},
		"non-Go builder":      {kind: "pnpm_vite", tags: []string{"audio_lab"}},
		"invalid punctuation": {kind: "go_module", tags: []string{"audio-lab"}},
		"duplicate":           {kind: "go_module", tags: []string{"audio_lab", "audio_lab"}},
	} {
		t.Run(name, func(t *testing.T) {
			manifest := ServiceManifest{Components: map[string]Component{"api": {Build: ComponentBuild{Kind: tc.kind, Tags: tc.tags}}}}
			err := manifest.ValidateProfiles()
			if tc.ok && err != nil {
				t.Fatalf("valid build tags rejected: %v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("invalid build tags accepted")
			}
		})
	}
}

func TestSelectProfileLeavesUnprofiledVariantsUnchanged(t *testing.T) {
	item := Scenario{
		Slug: "legacy",
		Manifest: ServiceManifest{
			Ports:      map[string]Port{"api": {EnvVar: "API_PORT"}},
			Components: map[string]Component{"api": {Role: "api", Run: ComponentRun{Port: "api"}}},
		},
	}
	got, err := item.SelectProfile("shadow")
	if err != nil {
		t.Fatalf("SelectProfile(shadow): %v", err)
	}
	if got.Variant != "shadow" || got.Profile != "" || len(got.Manifest.Components) != 1 || len(got.Manifest.Ports) != 1 {
		t.Fatalf("unprofiled variant changed: variant=%q profile=%q components=%v ports=%v", got.Variant, got.Profile, mapKeys(got.Manifest.Components), mapKeys(got.Manifest.Ports))
	}
}

func mapKeys[T any](values map[string]T) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
