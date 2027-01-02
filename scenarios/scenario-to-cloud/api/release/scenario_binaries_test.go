package release

import (
	"os"
	"path/filepath"
	"testing"

	"scenario-to-cloud/domain"
)

func TestRuntimeScenarioIDsFollowDeclaredServiceDependencies(t *testing.T) {
	repo := t.TempDir()
	writeServiceManifest := func(scenario, body string) {
		t.Helper()
		dir := filepath.Join(repo, "scenarios", scenario, ".vrooli")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "service.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeServiceManifest("app", `{"dependencies":{"scenarios":{"gateway":{"required":true},"disabled-helper":{"enabled":false}}}}`)
	writeServiceManifest("gateway", `{"dependencies":{"scenarios":{}}}`)
	writeServiceManifest("disabled-helper", `{}`)
	writeServiceManifest("source-module", `{}`)

	in := BuildInputs{
		RepoRoot: repo,
		Manifest: domain.CloudManifest{
			Scenario:     domain.ManifestScenario{ID: "app"},
			Dependencies: domain.ManifestDependencies{Scenarios: []string{"app", "source-module"}},
			Bundle:       domain.ManifestBundle{Scenarios: []string{"app", "gateway", "source-module"}},
		},
	}
	ids, err := runtimeScenarioIDs(in)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"app", "gateway", "source-module"}
	if len(ids) != len(want) {
		t.Fatalf("runtime scenarios = %v, want %v", ids, want)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("runtime scenarios = %v, want %v", ids, want)
		}
	}
}

func TestScenarioComponentOutputFollowsServiceDeclaration(t *testing.T) {
	component := serviceComponent{Role: "ui"}
	component.Build.Dir = "ui"
	component.Build.Output = "ui/{scenario}-ui"
	got, err := scenarioComponentOutput("/repo/scenarios/app", "app", "ui", component)
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Clean("ui/app-ui") {
		t.Fatalf("output = %q", got)
	}
	defaultAPI := serviceComponent{}
	defaultAPI.Build.Kind = "go_module"
	defaultAPI.Build.Dir = "api"
	got, err = scenarioComponentOutput("/repo/scenarios/app", "app", "api", defaultAPI)
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Clean("api/app-api") {
		t.Fatalf("default output = %q", got)
	}
}
