//nolint:goconst // test data deliberately reuses stable command fixtures.
package setup

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreqkit"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/hostreq"
	hostreqspec "github.com/vrooli/vrooli/internal/hostreqspec"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	testresource "github.com/vrooli/vrooli/internal/resources/resourcestest"
	"github.com/vrooli/vrooli/internal/scenario"
	testscenario "github.com/vrooli/vrooli/internal/scenario/scenariotest"
)

func TestRunSetupDryRunUsesApplyPlanningAndSkipsMutations(t *testing.T) {
	svc := stubSetupDeps(t)

	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)

	svc.deps.currentHost = func() hostreqkit.Host {
		return hostreqkit.Host{OS: "linux", PackageManager: "apt-get", SupportsSetup: true, SupportsDevelop: true}
	}
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		return hostreq.Resolution{
			Tools: []hostreqspec.ResolvedRequirement{
				{Name: "tmux", Kind: hostreqspec.KindTool, Required: true},
			},
		}, nil
	}
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (hostreqkit.Report, error) {
		return reportFromResolution(environment, resolution, false), nil
	}

	ensureCalls := 0
	svc.deps.ensureRequirements = func(opts hostreqkit.EnsureOptions, resolution hostreq.Resolution) (hostreqkit.Report, error) {
		ensureCalls++
		if !opts.DryRun {
			t.Fatal("expected dry-run setup to preserve DryRun=true")
		}
		if !opts.AutoInstall {
			t.Fatal("expected dry-run setup to use runtime apply planning")
		}
		return reportFromResolution(opts.Environment, resolution, true), nil
	}

	markCompleteCalled := false
	svc.deps.markComplete = func(string, string, string) error {
		markCompleteCalled = true
		return nil
	}

	resourceInstallCalls := 0
	svc.deps.resourceController = func(root, home string) resourceRunner {
		return resourceRunnerFunc(func(name string, args []string, stdout, stderr io.Writer) error {
			resourceInstallCalls++
			return nil
		})
	}

	stdout := &strings.Builder{}
	if err := svc.RunSetupWithOptions(root, home, Options{DryRun: true, Resources: "redis", Scenarios: "alpha"}, stdout, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions: %v", err)
	}
	if ensureCalls != 1 {
		t.Fatalf("ensureRequirements calls = %d, want 1", ensureCalls)
	}
	if markCompleteCalled {
		t.Fatal("did not expect markCompleteFn during dry-run")
	}
	if resourceInstallCalls != 0 {
		t.Fatalf("resource install calls = %d, want 0", resourceInstallCalls)
	}
	if _, err := os.Stat(filepath.Join(root, "data")); !os.IsNotExist(err) {
		t.Fatalf("expected dry-run to avoid creating data dir, err=%v", err)
	}
	if !strings.Contains(stdout.String(), "Needs operator input") {
		t.Fatalf("stdout missing pending group:\n%s", stdout.String())
	}
	if !strings.Contains(stdout.String(), "tmux") {
		t.Fatalf("stdout missing tmux line:\n%s", stdout.String())
	}
	if !strings.Contains(stdout.String(), "Dry-run mode skips git configuration, resource installation, and setup completion markers") {
		t.Fatalf("stdout missing dry-run skip note:\n%s", stdout.String())
	}
}

func TestRunSetupDryRunSkipsOnboarding(t *testing.T) {
	svc := stubSetupDeps(t)

	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)

	svc.deps.currentHost = func() hostreqkit.Host { return hostreqkit.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (hostreqkit.Report, error) {
		return hostreqkit.Report{Environment: environment}, nil
	}
	svc.deps.ensureRequirements = func(opts hostreqkit.EnsureOptions, resolution hostreq.Resolution) (hostreqkit.Report, error) {
		return hostreqkit.Report{Environment: opts.Environment}, nil
	}

	onboardingCalls := 0
	svc.deps.openOnboardingURL = func(url string) error {
		onboardingCalls++
		return nil
	}
	svc.deps.osExecutable = func() (string, error) { return "/bin/true", nil }
	svc.deps.onboardingPortCommandRunner = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return []byte("41234\n"), nil
	}
	writeOnboardingScenarioFixture(t, root)

	if err := svc.RunSetupWithOptions(root, home, Options{DryRun: true, Resources: "none"}, io.Discard, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions: %v", err)
	}
	if onboardingCalls != 0 {
		t.Fatalf("onboarding calls = %d, want 0", onboardingCalls)
	}
}

func TestRunSetupDryRunPrintsSingleGroupedResult(t *testing.T) {
	svc := stubSetupDeps(t)

	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)

	svc.deps.currentHost = func() hostreqkit.Host {
		return hostreqkit.Host{OS: "linux", PackageManager: "apt-get", SupportsSetup: true, SupportsDevelop: true}
	}
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (hostreqkit.Report, error) {
		return hostreqkit.Report{
			Environment: environment,
			Host:        hostreqkit.Host{OS: "linux", PackageManager: "apt-get"},
			Tools: []hostreqkit.ToolStatus{
				{
					Name:           "git",
					Kind:           hostreqspec.KindTool,
					Required:       true,
					ExecutionState: hostreqkit.ExecutionAlreadyPresent,
					Reasons:        []string{"repo operations"},
					Provenance: []hostreqspec.Provenance{
						{Kind: "root", Name: "vrooli", Source: ".vrooli/service.json"},
					},
				},
				{
					Name:           "tmux",
					Kind:           hostreqspec.KindTool,
					Required:       true,
					ExecutionState: hostreqkit.ExecutionPending,
					Reasons:        []string{"scenario shell tooling"},
					Provenance: []hostreqspec.Provenance{
						{Kind: "scenario", Name: "alpha", Source: "scenarios/alpha/.vrooli/service.json"},
					},
				},
			},
			Safeguards: []hostreqkit.SafeguardStatus{
				{
					Name:           "remote_session_protection",
					Kind:           hostreqspec.KindSafeguard,
					Required:       false,
					ExecutionState: hostreqkit.ExecutionNotApplicable,
					Notes:          []string{"host does not expose sysctl hooks"},
					Provenance: []hostreqspec.Provenance{
						{Kind: "root", Name: "vrooli", Source: ".vrooli/service.json"},
					},
				},
			},
		}, nil
	}
	svc.deps.ensureRequirements = func(opts hostreqkit.EnsureOptions, resolution hostreq.Resolution) (hostreqkit.Report, error) {
		return hostreqkit.Report{
			Environment: opts.Environment,
			Host:        hostreqkit.Host{OS: "linux", PackageManager: "apt-get"},
			Tools: []hostreqkit.ToolStatus{
				{
					Name:           "git",
					Kind:           hostreqspec.KindTool,
					Required:       true,
					ExecutionState: hostreqkit.ExecutionAlreadyPresent,
					Reasons:        []string{"repo operations"},
					Provenance: []hostreqspec.Provenance{
						{Kind: "root", Name: "vrooli", Source: ".vrooli/service.json"},
					},
				},
				{
					Name:           "tmux",
					Kind:           hostreqspec.KindTool,
					Required:       true,
					ExecutionState: hostreqkit.ExecutionWouldInstall,
					Notes:          []string{"dry-run: would run apt-get install -y tmux"},
					Reasons:        []string{"scenario shell tooling"},
					Provenance: []hostreqspec.Provenance{
						{Kind: "scenario", Name: "alpha", Source: "scenarios/alpha/.vrooli/service.json"},
					},
				},
			},
			Safeguards: []hostreqkit.SafeguardStatus{
				{
					Name:           "remote_session_protection",
					Kind:           hostreqspec.KindSafeguard,
					Required:       false,
					ExecutionState: hostreqkit.ExecutionNotApplicable,
					Notes:          []string{"host does not expose sysctl hooks"},
					Provenance: []hostreqspec.Provenance{
						{Kind: "root", Name: "vrooli", Source: ".vrooli/service.json"},
					},
				},
			},
		}, nil
	}
	svc.deps.markComplete = func(string, string, string) error { return nil }

	stdout := &strings.Builder{}
	if err := svc.RunSetupWithOptions(root, home, Options{Resources: "none", Scenarios: "alpha", DryRun: true}, stdout, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions: %v", err)
	}

	output := stdout.String()
	// We now render exactly one block (dry-run result), grouped.
	if strings.Contains(output, "Host requirements plan") {
		t.Fatalf("expected no plan block on dry-run; got:\n%s", output)
	}
	if strings.Count(output, "Host requirements") != 1 {
		t.Fatalf("expected one Host requirements heading, got %d:\n%s",
			strings.Count(output, "Host requirements"), output)
	}
	for _, expected := range []string{
		"Host requirements dry-run result",
		"Already present (1): git",
		"Needs operator input",
		"tmux",
		"Not applicable (1):",
		"remote_session_protection",
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("stdout missing %q:\n%s", expected, output)
		}
	}
}

func TestRunSetupDryRunResolvesRootScenarioAndResourceDeclarations(t *testing.T) {
	svc := stubSetupDeps(t)

	root := t.TempDir()
	home := t.TempDir()
	projectManifest := testscenario.ProjectServiceManifest(
		testscenario.WithDependencies(scenario.Dependencies{
			Resources: map[string]scenario.Dependency{"redis": {Enabled: false}},
		}),
	)
	projectManifest.HostTools = []hostreqspec.Declaration{
		{Name: "git", Required: true, Reason: "repo operations"},
		{Name: "docker", Required: true, Reason: "container runtime"},
	}
	projectScenario := writeProjectFixtureWithServiceManifest(t, root, projectManifest)
	testscenario.WriteScenarioService(t, root, "alpha", testscenario.ScenarioServiceManifest(
		"alpha",
		testscenario.WithLifecycle(scenario.Lifecycle{}),
	))
	alphaPath := scenario.ServicePath(root, "alpha")
	alphaManifest, err := scenario.ReadService(alphaPath)
	if err != nil {
		t.Fatalf("ReadService(%s): %v", alphaPath, err)
	}
	alphaManifest.HostTools = []hostreqspec.Declaration{
		{Name: "tmux", Required: true, Reason: "scenario shell tooling"},
	}
	alphaManifest.HostSafeguards = []hostreqspec.Declaration{
		{Name: "remote_session_protection", Required: true, Reason: "protect remote sessions"},
	}
	testkitgo.WriteJSON(t, alphaPath, alphaManifest)
	testresource.WriteResourceManifest(t, root, "redis", testresource.ResourceManifest(
		"redis",
		testresource.WithResourceDriver("external-cli"),
		testresource.WithResourceBinary("redis-server"),
		testresource.WithResourcePlatforms(manifestpkg.ResourcePlatforms{
			Linux:   "supported",
			MacOS:   "partial",
			Windows: "unsupported",
		}),
		testresource.WithResourceHostTools(
			hostreqspec.Declaration{Name: "sqlite", Required: false, Reason: "resource cache introspection", Manual: true},
		),
	))

	svc.deps.currentHost = func() hostreqkit.Host {
		return hostreqkit.Host{OS: "linux", PackageManager: "apt-get", SupportsSetup: true, SupportsDevelop: true}
	}
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }

	var plannedResolution hostreq.Resolution
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (hostreqkit.Report, error) {
		return reportFromResolution(environment, resolution, false), nil
	}
	svc.deps.ensureRequirements = func(opts hostreqkit.EnsureOptions, resolution hostreq.Resolution) (hostreqkit.Report, error) {
		plannedResolution = resolution
		return reportFromResolution(opts.Environment, resolution, true), nil
	}

	stdout := &strings.Builder{}
	if err := svc.RunSetupWithOptions(root, home, Options{Resources: "redis", Scenarios: "alpha", DryRun: true}, stdout, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions: %v", err)
	}

	if len(plannedResolution.Tools) != 6 {
		t.Fatalf("tool count = %d, want 6", len(plannedResolution.Tools))
	}
	for _, tool := range []string{"node", "pnpm"} {
		if req := findResolvedRequirement(plannedResolution.Tools, tool); req == nil || !req.Required {
			t.Fatalf("repository package generation requires %s, got %+v", tool, req)
		}
	}
	if findResolvedRequirement(plannedResolution.Tools, "git") == nil {
		t.Fatal("expected root git declaration")
	}
	if findResolvedRequirement(plannedResolution.Tools, "docker") != nil {
		t.Fatal("did not expect Docker in global setup requirements")
	}
	if findResolvedRequirement(plannedResolution.Tools, "go") == nil {
		t.Fatal("expected bootstrap Go declaration")
	}
	if findResolvedRequirement(plannedResolution.Tools, "tmux") == nil {
		t.Fatal("expected scenario tmux declaration")
	}
	if findResolvedRequirement(plannedResolution.Tools, "sqlite") == nil {
		t.Fatal("expected resource sqlite declaration")
	}
	if findResolvedRequirement(plannedResolution.Safeguards, "remote_session_protection") == nil {
		t.Fatal("expected scenario safeguard declaration")
	}

	output := stdout.String()
	for _, expected := range []string{
		"Already present",
		"git",
		"go",
		"tmux",
		"remote_session_protection",
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("stdout missing %q:\n%s", expected, output)
		}
	}
}

func TestRunSetupDryRunSkipsResourceInstallEvenWhenResourcesSelected(t *testing.T) {
	svc := stubSetupDeps(t)

	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)

	svc.deps.currentHost = func() hostreqkit.Host { return hostreqkit.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (hostreqkit.Report, error) {
		return hostreqkit.Report{Environment: environment}, nil
	}
	svc.deps.ensureRequirements = func(opts hostreqkit.EnsureOptions, resolution hostreq.Resolution) (hostreqkit.Report, error) {
		return hostreqkit.Report{Environment: opts.Environment}, nil
	}

	resourceInstallCalls := 0
	svc.deps.resourceController = func(root, home string) resourceRunner {
		return resourceRunnerFunc(func(name string, args []string, stdout, stderr io.Writer) error {
			resourceInstallCalls++
			return nil
		})
	}

	if err := svc.RunSetupWithOptions(root, home, Options{Resources: "redis,postgres", DryRun: true}, io.Discard, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions: %v", err)
	}
	if resourceInstallCalls != 0 {
		t.Fatalf("resource install calls = %d, want 0", resourceInstallCalls)
	}
}
