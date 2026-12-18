package scenario

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestArtifactHealthChecksRejectInvalidBindings(t *testing.T) {
	for _, tc := range []struct {
		name, check, target string
		duplicate           bool
	}{
		{"unknown", "missing", "http://localhost:${LISTENER}/health", false},
		{"ambiguous implicit", "", "http://localhost:${LISTENER}/health", true},
		{"ambiguous explicit", "proof", "http://localhost:${LISTENER}/health", true},
		{"query only", "proof", "http://localhost:10001/health?arg=${LISTENER}", false},
		{"wrong listener", "proof", "http://localhost:${OTHER}/health", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			check := HealthCheck{Name: "proof", Target: tc.target}
			h := &HealthConfig{Checks: []HealthCheck{check}}
			if tc.duplicate {
				h.Checks = append(h.Checks, check)
			}
			m := ServiceManifest{Ports: map[string]Port{"transfer": {EnvVar: "LISTENER"}}, Health: h,
				Components: map[string]Component{"relay": {Run: ComponentRun{Port: "transfer", ArtifactHealthCheck: tc.check}, Build: ComponentBuild{SourceIdentitySymbol: "main.Build"}}}}
			if _, err := m.ArtifactHealthChecks(); err == nil {
				t.Fatal("invalid artifact binding accepted")
			}
		})
	}
}

func TestRepositoryArtifactHealthBindings(t *testing.T) {
	files, err := filepath.Glob("../../scenarios/*/.vrooli/service.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("manifest glob: %v", err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var manifest ServiceManifest
		if err := json.Unmarshal(data, &manifest); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		needed := false
		for _, c := range manifest.Components {
			needed = needed || c.Build.SourceIdentitySymbol != "" || c.Run.ArtifactHealthCheck != ""
		}
		if !needed {
			continue
		}
		variants := []string{"live"}
		for name := range manifest.Profiles {
			if name != "default" {
				variants = append(variants, name)
			}
		}
		for _, variant := range variants {
			item, err := (Scenario{Manifest: manifest}).SelectProfile(variant)
			if err != nil {
				t.Fatalf("%s/%s: %v", file, variant, err)
			}
			if _, err := item.Manifest.ArtifactHealthChecks(); err != nil {
				t.Fatalf("%s/%s: %v", file, variant, err)
			}
		}
	}
}

func TestArtifactHealthExplicitChoiceWithoutBuilderConvention(t *testing.T) {
	m := ServiceManifest{
		Components: map[string]Component{"relay": {Run: ComponentRun{Port: "transfer", ArtifactHealthCheck: "identity"}}},
		Ports:      map[string]Port{"transfer": {EnvVar: "TRANSFER_SOCKET"}},
		Health: &HealthConfig{Checks: []HealthCheck{
			{Name: "alive", Target: "http://localhost:$TRANSFER_SOCKET/alive"},
			{Name: "identity", Target: "http://localhost:$TRANSFER_SOCKET/ready"},
		}},
	}
	got, err := m.ArtifactHealthChecks()
	if err != nil || len(got) != 1 || got[1] != "relay" {
		t.Fatalf("bindings=%v err=%v", got, err)
	}
	m.Components["other"] = m.Components["relay"]
	if _, err := m.ArtifactHealthChecks(); err == nil {
		t.Fatal("one sample accepted for two components")
	}
}
