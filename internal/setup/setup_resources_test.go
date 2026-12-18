//nolint:goconst // test data deliberately reuses stable command fixtures.
package setup

import (
	"context"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/resources"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	testresource "github.com/vrooli/vrooli/internal/resources/resourcestest"
	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"
	"github.com/vrooli/vrooli/internal/scenario"
	testscenario "github.com/vrooli/vrooli/internal/scenario/scenariotest"
	"github.com/vrooli/vrooli/internal/testenv"
)

func TestDockerIsDemandedOnlyBySelectedContainerResources(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testresource.WriteResourceManifest(t, root, "native", testresource.ResourceManifest(
		"native",
		testresource.WithResourceDriver("external-cli"),
		testresource.WithResourceBinary("native-server"),
	))
	testresource.WriteResourceManifest(t, root, "containerized", testresource.ResourceManifest(
		"containerized",
		testresource.WithResourceDriver("managed-service"),
		testresource.WithResourceComposeFile("docker-compose.yml"),
		testresource.WithResourceRuntime(manifestpkg.ResourceRuntime{Image: "fixture:1.0.0"}),
	))
	manifest, err := resources.NewController(root, home).ResourceManifest("containerized")
	if err != nil {
		t.Fatalf("load container fixture: %v", err)
	}
	if manifest.Driver != "managed-service" {
		t.Fatalf("container fixture driver = %q", manifest.Driver)
	}

	originalEnsure := ensureContainerRuntimeFn
	t.Cleanup(func() { ensureContainerRuntimeFn = originalEnsure })
	ensures := 0
	ensureContainerRuntimeFn = func(string, vrooliruntime.EnsureOptions) (vrooliruntime.ItemStatus, error) {
		ensures++
		return vrooliruntime.ItemStatus{}, errors.New("daemon unavailable")
	}
	if err := preflightDockerResources(root, home, nil, Options{}); err != nil {
		t.Fatalf("empty selection: %v", err)
	}
	if err := preflightDockerResources(root, home, []string{"native"}, Options{}); err != nil {
		t.Fatalf("native resource: %v", err)
	}
	if ensures != 0 {
		t.Fatalf("container runtime ensured %d times without a container resource", ensures)
	}
	err = preflightDockerResources(root, home, []string{"containerized"}, Options{})
	if err == nil || !strings.Contains(err.Error(), "selected resources require Docker (containerized)") {
		t.Fatalf("container resource error = %v", err)
	}
	if ensures != 1 {
		t.Fatalf("container runtime ensures = %d, want 1", ensures)
	}
}

func TestMaybeInstallResourcesContinuesAfterOptionalFailure(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testkitgo.WriteRepoContract(t, root, "scenarios")
	testscenario.WriteProjectService(t, root, testscenario.ProjectServiceManifest(
		testscenario.WithDependencies(scenario.Dependencies{Resources: map[string]scenario.Dependency{
			"optional-a": {Enabled: true},
			"required-a": {Enabled: true, Required: true},
		}}),
	))

	var calls []string
	svc := stubSetupDeps(t)
	svc.deps.resourceController = func(root, home string) resourceRunner {
		return resourceRunnerFunc(func(name string, args []string, stdout, stderr io.Writer) error {
			calls = append(calls, name)
			if name == "optional-a" {
				return errors.New("unsupported host target")
			}
			return nil
		})
	}

	degraded, err := svc.maybeInstallResources(root, home, Options{Resources: "optional-a,required-a"}, io.Discard, io.Discard)
	if err != nil {
		t.Fatalf("maybeInstallResources: %v", err)
	}
	if !reflect.DeepEqual(degraded, []string{"optional-a"}) {
		t.Fatalf("degraded resources = %#v, want [optional-a]", degraded)
	}
	if !reflect.DeepEqual(calls, []string{"optional-a", "required-a"}) {
		t.Fatalf("resource calls = %#v, want both resources", calls)
	}
}

func TestDefaultSetupDefersEnabledOptionalResources(t *testing.T) {
	testenv.IsolateStorage(t)
	root := t.TempDir()
	home := testenv.RuntimeHome(t)
	testenv.SetIdentityEnv(t, map[string]string{"HOME": home})
	testkitgo.WriteRepoContract(t, root, "scenarios")
	testscenario.WriteProjectService(t, root, testscenario.ProjectServiceManifest(
		testscenario.WithDependencies(scenario.Dependencies{Resources: map[string]scenario.Dependency{
			"optional-a": {Enabled: true},
			"required-a": {Enabled: true, Required: true},
		}}),
	))

	var calls []string
	svc := stubSetupDeps(t)
	svc.deps.resourceController = func(root, home string) resourceRunner {
		return resourceRunnerFunc(func(name string, args []string, stdout, stderr io.Writer) error {
			calls = append(calls, name)
			return nil
		})
	}

	if _, err := svc.maybeInstallResources(root, home, Options{}, io.Discard, io.Discard); err != nil {
		t.Fatalf("default resource setup: %v", err)
	}
	if !reflect.DeepEqual(calls, []string{"required-a"}) {
		t.Fatalf("default setup installed %v, want required resources only", calls)
	}
	state, err := operatorstate.New(operatorstate.Config{RepoRoot: root}).Load(context.Background())
	if err != nil {
		t.Fatalf("read operator state after clean default: %v", err)
	}
	if len(state.Resources) != 0 {
		t.Fatalf("clean default materialized resource defaults into operator state: %#v", state.Resources)
	}

	calls = nil
	if _, err := svc.maybeInstallResources(root, home, Options{Resources: resourcesEnabled}, io.Discard, io.Discard); err != nil {
		t.Fatalf("explicit enabled resource setup: %v", err)
	}
	if !slices.Contains(calls, "optional-a") || !slices.Contains(calls, "required-a") {
		t.Fatalf("explicit enabled setup installed %v, want both fixture resources", calls)
	}
}

func TestDefaultSetupIncludesOnlyExplicitOptionalResourceChoices(t *testing.T) {
	testenv.IsolateStorage(t)
	root := t.TempDir()
	home := testenv.RuntimeHome(t)
	testenv.SetIdentityEnv(t, map[string]string{"HOME": home})
	testkitgo.WriteRepoContract(t, root, "scenarios")
	testscenario.WriteProjectService(t, root, testscenario.ProjectServiceManifest(
		testscenario.WithDependencies(scenario.Dependencies{Resources: map[string]scenario.Dependency{
			"default-optional":    {Enabled: true},
			"explicit-optional":   {Enabled: true},
			"disabled-optional":   {Enabled: true},
			"required-by-default": {Enabled: true, Required: true},
		}}),
	))

	controller := resources.NewController(root, home)
	if err := controller.SetEnabled("explicit-optional", true); err != nil {
		t.Fatalf("enable explicit optional resource: %v", err)
	}
	if err := controller.SetEnabled("disabled-optional", false); err != nil {
		t.Fatalf("disable optional resource: %v", err)
	}

	want := []string{"explicit-optional", "required-by-default"}
	svc := stubSetupDeps(t)
	for attempt := 1; attempt <= 2; attempt++ {
		var calls []string
		svc.deps.resourceController = func(root, home string) resourceRunner {
			return resourceRunnerFunc(func(name string, args []string, stdout, stderr io.Writer) error {
				calls = append(calls, name)
				return nil
			})
		}
		if _, err := svc.maybeInstallResources(root, home, Options{}, io.Discard, io.Discard); err != nil {
			t.Fatalf("default setup attempt %d: %v", attempt, err)
		}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("default setup attempt %d installed %v, want %v", attempt, calls, want)
		}
	}
}

func TestMaybeInstallResourcesStillBlocksRequiredFailure(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testkitgo.WriteRepoContract(t, root, "scenarios")
	testscenario.WriteProjectService(t, root, testscenario.ProjectServiceManifest(
		testscenario.WithDependencies(scenario.Dependencies{Resources: map[string]scenario.Dependency{
			"required-a": {Enabled: true, Required: true},
			"optional-a": {Enabled: true},
		}}),
	))

	svc := stubSetupDeps(t)
	svc.deps.resourceController = func(root, home string) resourceRunner {
		return resourceRunnerFunc(func(name string, args []string, stdout, stderr io.Writer) error {
			if name == "required-a" {
				return errors.New("required resource failed")
			}
			return nil
		})
	}

	if _, err := svc.maybeInstallResources(root, home, Options{Resources: "required-a,optional-a"}, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "required resource failed") {
		t.Fatalf("maybeInstallResources error = %v, want required failure", err)
	}
}

func TestPreflightSelectedContainerResourceUsesRuntimeProviderLadder(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testresource.WriteResourceManifest(t, root, "containerized", testresource.ResourceManifest(
		"containerized",
		testresource.WithResourceDriver("managed-service"),
		testresource.WithResourceRuntime(manifestpkg.ResourceRuntime{Image: "fixture:1.0.0"}),
	))

	original := ensureContainerRuntimeFn
	t.Cleanup(func() { ensureContainerRuntimeFn = original })
	calls := 0
	ensureContainerRuntimeFn = func(name string, opts vrooliruntime.EnsureOptions) (vrooliruntime.ItemStatus, error) {
		calls++
		if name != "docker" || !opts.AutoInstall {
			t.Fatalf("provider ensure call = name %q opts %#v", name, opts)
		}
		return vrooliruntime.ItemStatus{Installed: true, SelectedProvider: "colima", ExecutionState: "applied"}, nil
	}
	if err := preflightDockerResources(root, home, []string{"containerized"}, Options{SudoMode: "ask"}); err != nil {
		t.Fatalf("preflightDockerResources: %v", err)
	}
	if calls != 1 {
		t.Fatalf("provider ensure calls = %d, want 1", calls)
	}
}
