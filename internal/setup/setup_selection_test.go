//nolint:goconst // test data deliberately reuses stable command fixtures.
package setup

import (
	"io"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreq"
	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"
	"github.com/vrooli/vrooli/internal/scenario"
	testscenario "github.com/vrooli/vrooli/internal/scenario/scenariotest"
	"github.com/vrooli/vrooli/internal/testenv"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/setup/v1"
)

func TestRunSetupPassesScenarioSelectionToResolver(t *testing.T) {
	svc := stubSetupDeps(t)

	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)

	svc.deps.currentHost = func() vrooliruntime.Host { return vrooliruntime.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }

	var captured hostreq.ResolveOptions
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		captured = opts
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: environment}, nil
	}
	svc.deps.ensureRequirements = func(opts vrooliruntime.EnsureOptions, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: opts.Environment}, nil
	}
	svc.deps.markComplete = func(string, string) error { return nil }

	if err := svc.RunSetupWithOptions(root, home, Options{Scenarios: "alpha,beta", Resources: "none", DryRun: true}, io.Discard, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions: %v", err)
	}
	if captured.Scenarios != "alpha,beta" {
		t.Fatalf("captured.Scenarios = %q", captured.Scenarios)
	}
}

func TestRunSetupSelectionHandoffSuppliesResolverSelectors(t *testing.T) {
	svc := stubSetupDeps(t)

	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)

	svc.deps.currentHost = func() vrooliruntime.Host { return vrooliruntime.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }
	var captured hostreq.ResolveOptions
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		captured = opts
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: environment}, nil
	}
	svc.deps.ensureRequirements = func(opts vrooliruntime.EnsureOptions, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: opts.Environment}, nil
	}
	svc.deps.markComplete = func(string, string) error { return nil }

	selection := &setupv1.Selection{SchemaVersion: "v1", Scenarios: []string{"alpha", "beta"}, OptionalResources: []string{"redis"}}
	if err := svc.RunSetupWithOptions(root, home, Options{Selection: selection, DryRun: true}, io.Discard, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions: %v", err)
	}
	if captured.Scenarios != "alpha,beta" || captured.Resources != "redis" {
		t.Fatalf("captured resolver selectors = scenarios %q resources %q", captured.Scenarios, captured.Resources)
	}
}

func TestRunSetupCleanDefaultResolvesOnlyRequiredResources(t *testing.T) {
	testenv.IsolateStorage(t)
	root := t.TempDir()
	home := testenv.RuntimeHome(t)
	projectScenario := writeProjectFixtureWithServiceManifest(t, root, testscenario.ProjectServiceManifest(
		testscenario.WithDependencies(scenario.Dependencies{Resources: map[string]scenario.Dependency{
			"optional-a": {Enabled: true},
			"required-a": {Enabled: true, Required: true},
		}}),
	))

	svc := stubSetupDeps(t)
	svc.deps.currentHost = func() vrooliruntime.Host { return vrooliruntime.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(string) (scenario.Scenario, error) { return projectScenario, nil }
	var captured hostreq.ResolveOptions
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		captured = opts
		return hostreq.Resolution{}, nil
	}
	svc.deps.ensureRequirements = func(opts vrooliruntime.EnsureOptions, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: opts.Environment}, nil
	}

	if err := svc.RunSetupWithOptions(root, home, Options{DryRun: true}, io.Discard, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions: %v", err)
	}
	if captured.Resources != "required-a" {
		t.Fatalf("default resource selector = %q, want required-a", captured.Resources)
	}
}
