package phasecacheidentity

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"test-genie/internal/orchestrator/workspace"
)

func TestConfiguredGoModuleDependencyChangesComposedInputIdentity(t *testing.T) {
	repoRoot := t.TempDir()
	scenarioDir := filepath.Join(repoRoot, "scenarios", "demo")
	apiDir := filepath.Join(scenarioDir, "api")
	sharedDir := filepath.Join(repoRoot, "packages", "shared")
	write := func(path, contents string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(scenarioDir, ".vrooli", "testing.json"), `{"phases":{"unit":{"external_inputs":[{"name":"api","path":"scenarios/demo/api","inputs":["go.mod","go.sum"],"go_module":true}]}}}`)
	write(filepath.Join(apiDir, "go.mod"), "module example.test/demo/api\n\ngo 1.26.0\n\nrequire example.test/shared v0.0.0\n\nreplace example.test/shared => ../../../packages/shared\n")
	write(filepath.Join(apiDir, "go.sum"), "")
	write(filepath.Join(apiDir, "main.go"), "package api\nimport _ \"example.test/shared\"\n")
	write(filepath.Join(sharedDir, "go.mod"), "module example.test/shared\n\ngo 1.26.0\n")
	sharedSource := filepath.Join(sharedDir, "source.go")
	write(sharedSource, "package shared\nconst Value = 1\n")
	env := workspace.Environment{ScenarioDir: scenarioDir, PhysicalAppRoot: repoRoot}
	digest := func() string {
		t.Helper()
		dependencies, configuration, err := configuredExternalInputs(env, "unit")
		if err != nil {
			t.Fatal(err)
		}
		value, err := inputManifestIdentity(context.Background(), scenarioDir, []string{"**"}, dependencies, configuration)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	before := digest()
	write(sharedSource, "package shared\nconst Value = 2\n")
	after := digest()
	if before == after {
		t.Fatal("local replacement edit did not change the configured cache dependency identity")
	}
}
