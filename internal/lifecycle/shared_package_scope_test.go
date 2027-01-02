package lifecycle

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	repocontracttest "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/packagegov"
	packagefixture "github.com/vrooli/vrooli/internal/packagegov/packagegovtest"
	"github.com/vrooli/vrooli/internal/scenario"
)

func TestComponentSetupScopesGeneratedFileDependencies(t *testing.T) {
	fixture := repocontracttest.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	// This fixture is outside the checkout. Make build identity independent of
	// whatever Git metadata happens to exist above the test's temporary root.
	if err := os.WriteFile(filepath.Join(fixture.Root, ".vrooli", "repo-contract.json"), []byte(`{"build.go_flags":{"develop":["-trimpath","-buildvcs=false"],"distribution":["-trimpath","-buildvcs=false"],"scenario":["-trimpath","-buildvcs=false"]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	const library = "generated-ui"
	const module = "@vrooli/" + library
	packagefixture.WritePackageManifest(t, fixture.Root, library, packagefixture.PackageManifest(
		library,
		packagefixture.WithPackageModuleIdentifiers(module),
		packagefixture.WithPackageGeneratedOutputs(packagegov.GeneratedOutput{
			Name: "runtime", Identifiers: []string{module},
			Consumers: []packagegov.ConsumerClass{packagegov.ConsumerScenarioUI, packagegov.ConsumerTemplateUI, packagegov.ConsumerScenarioTest},
		}),
		packagefixture.WithPackageBuildCommands(packagegov.CommandSpec{
			Name: "build", Run: []string{"sh", "-c", `printf 'owner scenario=%s\n' "$1"; exit 42`, "sh", "{scenario}"},
			Outputs: []string{"dist/index.js"},
		}),
	))
	packagefixture.WritePackageManifest(t, fixture.Root, "contract", packagefixture.PackageManifest(
		"contract",
		packagefixture.WithPackageKind(packagegov.KindSchemaOrContract),
		packagefixture.WithPackageGeneratedOutputs(packagegov.GeneratedOutput{Name: "native-contract"}),
		packagefixture.WithPackageGenerateCommands(packagegov.CommandSpec{
			Name: "generate", Run: []string{"sh", "-c", `printf contract > generated.txt`},
			Outputs: []string{"generated.txt"},
		}),
	))
	packagefixture.WriteScenarioUIPackageManifest(t, fixture.Root, "fixture", packagefixture.NodePackageManifest{
		Name: "fixture-ui", Dependencies: map[string]string{module: "file:../../../packages/" + library},
	})
	apiDir := filepath.Join(fixture.Root, "scenarios", "fixture", "api")
	if err := os.MkdirAll(apiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, source := range map[string]string{"go.mod": "module fixture-api\n\ngo 1.25.0\n", "main.go": "package main\nfunc main() {}\n"} {
		if err := os.WriteFile(filepath.Join(apiDir, name), []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	item := scenario.Scenario{
		Slug: "fixture", Path: filepath.Dir(apiDir),
		Manifest: scenario.ServiceManifest{Components: map[string]scenario.Component{
			"api": {Role: "api", Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api", Output: "api/fixture-api"}},
			"ui":  {Role: "ui", Build: scenario.ComponentBuild{Kind: "pnpm_vite", Dir: "ui"}},
		}},
	}
	runner := newLifecycleRunnerForTest(t, fixture.Root, fixture.Home, nil)

	t.Run("native repair continues when the UI owner fails", func(t *testing.T) {
		var output bytes.Buffer
		if _, err := runner.ExecutePhaseDetailed(item, phasesSetup, map[string]string{"VROOLI_SETUP_COMPONENTS": "api"}, &output, &output); err != nil {
			t.Fatalf("native setup failed: %v\ncomponent output:\n%s", err, output.String())
		}
		if _, err := os.Stat(filepath.Join(apiDir, "fixture-api")); err != nil {
			t.Fatalf("native build did not publish its executable: %v", err)
		}
		if _, err := os.Stat(filepath.Join(fixture.Root, "packages", "contract", "generated.txt")); err != nil {
			t.Fatalf("native build skipped repository-generated contract: %v", err)
		}
	})

	t.Run("declared UI consumer runs and enforces its owner", func(t *testing.T) {
		var output bytes.Buffer
		_, err := runner.ExecutePhaseDetailed(item, phasesSetup, nil, &output, &output)
		var buildErr *SharedPackageProvisioningError
		if !errors.As(err, &buildErr) || buildErr.PackageName != module {
			t.Fatalf("full setup error = %v, want scoped owner failure", err)
		}
		if !strings.Contains(output.String(), "owner scenario=fixture") {
			t.Fatalf("owner did not receive its requesting scenario: %s", &output)
		}
	})

	t.Run("project preflight still enforces its owner", func(t *testing.T) {
		var output bytes.Buffer
		var buildErr *SharedPackageProvisioningError
		err := ProvisionGeneratedPackages(fixture.Root, fixture.Home, &output, &output)
		if !errors.As(err, &buildErr) || buildErr.PackageName != library {
			t.Fatalf("project preflight error = %v, want repository owner failure", err)
		}
	})

	t.Run("authored setup retains the repository preflight", func(t *testing.T) {
		withHook := item
		withHook.Manifest.Lifecycle.Setup.Steps = []scenario.PhaseStep{{Name: "fixture-hook", Exec: []string{"true"}}}
		_, err := runner.ExecutePhaseDetailed(withHook, phasesSetup, map[string]string{"VROOLI_SETUP_COMPONENTS": "api"}, io.Discard, io.Discard)
		var buildErr *SharedPackageProvisioningError
		if !errors.As(err, &buildErr) || buildErr.PackageName != library {
			t.Fatalf("authored setup error = %v, want repository owner failure", err)
		}
	})
}
