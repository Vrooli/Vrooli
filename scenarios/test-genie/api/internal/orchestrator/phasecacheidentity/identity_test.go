package phasecacheidentity

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"test-genie/internal/orchestrator/phasecache"
	"test-genie/internal/orchestrator/phases"
	"test-genie/internal/orchestrator/providerreadiness"
	workspacepkg "test-genie/internal/orchestrator/workspace"
)

func TestProviderBuildChangeInvalidatesCachedPassAndFailure(t *testing.T) {
	for _, status := range []string{"passed", "failed"} {
		t.Run(status, func(t *testing.T) {
			scenarioDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(scenarioDir, "input.txt"), []byte("stable"), 0o644); err != nil {
				t.Fatal(err)
			}
			env := workspacepkg.Environment{
				ScenarioName: "demo", ScenarioDir: scenarioDir, PhaseCacheRoot: filepath.Join(t.TempDir(), "cache"),
				DescriptorSnapshotDigest: "descriptor:v1", ExecutionConfigurationDigest: "config:v1",
			}
			phase := phases.Definition{
				Name: "api", ProviderScenario: "api-health",
				Determinism: phases.Determinism{Default: "file-determined", Inputs: []string{"**"}},
			}
			oldReady := map[string]providerreadiness.Outcome{
				"api": {Phase: "api", ProviderScenario: "api-health", Ready: true, Status: providerreadiness.OutcomeReady,
					SpecVersion: "1", BuildRevision: "old-build", BinaryModifiedAt: "2026-10-17T00:00:00Z", FreshnessDigest: "old-inputs"},
			}
			currentReady := map[string]providerreadiness.Outcome{
				"api": {Phase: "api", ProviderScenario: "api-health", Ready: true, Status: providerreadiness.OutcomeReady,
					SpecVersion: "1", BuildRevision: "new-build", BinaryModifiedAt: "2026-10-18T00:00:00Z", FreshnessDigest: "new-inputs"},
			}
			oldIdentity, ok := Identity(env, phase, oldReady)
			if !ok {
				t.Fatal("old provider build should have a cache identity")
			}
			if err := phasecache.New(env.PhaseCacheRoot).Save(phasecache.Key(oldIdentity), "old-run", phases.ExecutionResult{Name: "api", Status: status}); err != nil {
				t.Fatal(err)
			}
			lookup := Load("", env, "new-run", filepath.Join(t.TempDir(), "api.log"), phase, currentReady)
			if lookup.Found {
				t.Fatalf("%s result from old provider build was reused", status)
			}
		})
	}
}

func TestProviderPhaseWithoutLiveBuildIdentityIsNotCacheable(t *testing.T) {
	scenarioDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(scenarioDir, "input.txt"), []byte("stable"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := workspacepkg.Environment{
		ScenarioName: "demo", ScenarioDir: scenarioDir, PhaseCacheRoot: filepath.Join(t.TempDir(), "cache"),
		DescriptorSnapshotDigest: "descriptor:v1", ExecutionConfigurationDigest: "config:v1",
	}
	phase := phases.Definition{
		Name: "api", ProviderScenario: "api-health",
		Determinism: phases.Determinism{Default: "file-determined", Inputs: []string{"**"}},
	}
	for _, readiness := range []map[string]providerreadiness.Outcome{
		nil,
		{"api": {Phase: "api", ProviderScenario: "api-health", Ready: true, Status: providerreadiness.OutcomeReady, SpecVersion: "1"}},
	} {
		if _, ok := Identity(env, phase, readiness); ok {
			t.Fatalf("provider phase got cache identity without live build evidence: %+v", readiness)
		}
		if lookup := Load("", env, "current-run", filepath.Join(t.TempDir(), "api.log"), phase, readiness); lookup.Found {
			t.Fatalf("provider phase reused cache without live build evidence: %+v", readiness)
		}
	}
}

func TestDeclaredExternalCacheDependencyChangesIdentityAndMutationCheck(t *testing.T) {
	repoRoot := t.TempDir()
	scenarioDir := filepath.Join(repoRoot, "scenarios", "demo")
	dependencyDir := filepath.Join(repoRoot, "packages", "shared")
	if err := os.MkdirAll(filepath.Join(scenarioDir, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dependencyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	config := `{"phases":{"unit":{"external_inputs":[{"name":"shared","path":"packages/shared","inputs":["**"]}]}}}`
	if err := os.WriteFile(filepath.Join(scenarioDir, ".vrooli", "testing.json"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	dependencyFile := filepath.Join(dependencyDir, "source.go")
	if err := os.WriteFile(dependencyFile, []byte("package shared\nconst Value = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := workspacepkg.Environment{
		ScenarioName: "demo", ScenarioDir: scenarioDir, PhysicalAppRoot: repoRoot,
		PhaseCacheRoot:           filepath.Join(t.TempDir(), "cache"),
		DescriptorSnapshotDigest: "descriptor:v1", ExecutionConfigurationDigest: "config:v1",
	}
	phase := phases.Definition{
		Name: "unit", Determinism: phases.Determinism{Default: "file-determined", Inputs: []string{"**"}},
	}
	before, ok := Identity(env, phase, nil)
	if !ok {
		t.Fatal("declared external dependency should produce a cache identity")
	}
	lookup := Lookup{Identity: before, IdentityValid: true}
	if err := os.WriteFile(dependencyFile, []byte("package shared\nconst Value = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	after, ok := Identity(env, phase, nil)
	if !ok {
		t.Fatal("changed external dependency should still produce an identity")
	}
	if before.ScopedInputDigest == after.ScopedInputDigest {
		t.Fatal("external source edit did not change the phase input identity")
	}
	if InputsMatch(env, phase, lookup) {
		t.Fatal("post-run identity check ignored an external source edit")
	}
}

func TestDeclaredExternalCacheDependencyFailsClosedWhenUnavailableOrEscaping(t *testing.T) {
	for _, dependencyPath := range []string{"packages/missing", "../outside"} {
		t.Run(dependencyPath, func(t *testing.T) {
			repoRoot := t.TempDir()
			scenarioDir := filepath.Join(repoRoot, "scenarios", "demo")
			if err := os.MkdirAll(filepath.Join(scenarioDir, ".vrooli"), 0o755); err != nil {
				t.Fatal(err)
			}
			config := fmt.Sprintf(`{"phases":{"unit":{"external_inputs":[{"name":"shared","path":%q,"inputs":["**"]}]}}}`, dependencyPath)
			if err := os.WriteFile(filepath.Join(scenarioDir, ".vrooli", "testing.json"), []byte(config), 0o644); err != nil {
				t.Fatal(err)
			}
			env := workspacepkg.Environment{
				ScenarioName: "demo", ScenarioDir: scenarioDir, PhysicalAppRoot: repoRoot,
				DescriptorSnapshotDigest: "descriptor:v1", ExecutionConfigurationDigest: "config:v1",
			}
			phase := phases.Definition{
				Name: "unit", Determinism: phases.Determinism{Default: "file-determined", Inputs: []string{"**"}},
			}
			if _, ok := Identity(env, phase, nil); ok {
				t.Fatal("unavailable or escaping dependency must disable cache identity")
			}
		})
	}
}
