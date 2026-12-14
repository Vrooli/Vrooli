package workspace

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPhaseExternalInputsReturnsValidatedRepositoryRelativeRoots(t *testing.T) {
	repoRoot := t.TempDir()
	scenarioDir := filepath.Join(repoRoot, "scenarios", "demo")
	dependencyDir := filepath.Join(repoRoot, "scenarios", "gateway", "api")
	for _, dir := range []string{filepath.Join(scenarioDir, ".vrooli"), dependencyDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	config := `{"phases":{"unit":{"external_inputs":[{"name":"gateway-api","path":"scenarios/gateway/api","inputs":["**/*.go","go.mod"]}]}}}`
	if err := os.WriteFile(filepath.Join(scenarioDir, ".vrooli", "testing.json"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	inputs, err := PhaseExternalInputs(scenarioDir, repoRoot, "unit")
	if err != nil {
		t.Fatal(err)
	}
	if len(inputs) != 1 || inputs[0].GetName() != "gateway-api" || inputs[0].GetPath() != "scenarios/gateway/api" {
		t.Fatalf("external roots = %#v", inputs)
	}
	if !reflect.DeepEqual(inputs[0].GetInputs(), []string{"**/*.go", "go.mod"}) {
		t.Fatalf("input globs = %v", inputs[0].GetInputs())
	}
}

func TestPhaseExternalInputsIncludesLocalGoModuleClosure(t *testing.T) {
	repoRoot := t.TempDir()
	scenarioDir := filepath.Join(repoRoot, "scenarios", "demo")
	moduleDir := filepath.Join(scenarioDir, "api")
	sharedDir := filepath.Join(repoRoot, "packages", "shared")
	for _, dir := range []string{filepath.Join(scenarioDir, ".vrooli"), moduleDir, sharedDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		filepath.Join(moduleDir, "go.mod"):                    "module demo\n\ngo 1.20\n\nrequire shared v0.0.0\nreplace shared => ../../../packages/shared\n",
		filepath.Join(moduleDir, "main.go"):                   "package demo\nimport \"shared\"\nvar _ = shared.Value\n",
		filepath.Join(sharedDir, "go.mod"):                    "module shared\n\ngo 1.20\n",
		filepath.Join(sharedDir, "shared.go"):                 "package shared\nfunc Value() int { return 1 }\n",
		filepath.Join(scenarioDir, ".vrooli", "testing.json"): `{"phases":{"unit":{"external_inputs":[{"name":"demo-api","path":"scenarios/demo/api","inputs":["go.mod","go.sum"],"go_module":true}]}}}`,
	}
	for path, body := range files {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	inputs, err := PhaseExternalInputs(scenarioDir, repoRoot, "unit")
	if err != nil {
		t.Fatal(err)
	}
	var foundShared bool
	for _, input := range inputs {
		if input.GetPath() == "packages/shared" && strings.Contains(strings.Join(input.GetFiles(), " "), "shared.go") {
			foundShared = true
		}
	}
	if !foundShared {
		t.Fatalf("local Go module source missing from forwarded inputs: %+v", inputs)
	}
}

func TestPhaseExternalInputsRejectsRepositoryEscape(t *testing.T) {
	repoRoot := t.TempDir()
	scenarioDir := filepath.Join(repoRoot, "scenarios", "demo")
	if err := os.MkdirAll(filepath.Join(scenarioDir, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	config := `{"phases":{"unit":{"external_inputs":[{"name":"outside","path":"../outside","inputs":["**"]}]}}}`
	if err := os.WriteFile(filepath.Join(scenarioDir, ".vrooli", "testing.json"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := PhaseExternalInputs(scenarioDir, repoRoot, "unit"); err == nil {
		t.Fatal("expected repository escape to be rejected")
	}
}
