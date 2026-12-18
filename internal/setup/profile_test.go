package setup

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreq"
	"github.com/vrooli/vrooli/internal/onboardinghandoff"
	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"
	"github.com/vrooli/vrooli/internal/scenario"
)

func TestResolveProfileCanonicalizesAliases(t *testing.T) {
	for _, alias := range []string{"presence", "bridge-node", "managed-connection", " Minimal "} {
		profile, err := ResolveProfile(alias)
		if err != nil {
			t.Fatalf("ResolveProfile(%q): %v", alias, err)
		}
		if profile.Name != ProfileMinimal {
			t.Fatalf("ResolveProfile(%q).Name = %q, want %q", alias, profile.Name, ProfileMinimal)
		}
	}
	if _, err := ResolveProfile("staging"); err == nil || !strings.Contains(err.Error(), "supported: development, minimal, production") {
		t.Fatalf("unknown profile error = %v", err)
	}
}

func TestMinimalProfileIsLowResourceNodePosture(t *testing.T) {
	opts := Options{Profile: "presence"}
	if err := applyProfile(&opts); err != nil {
		t.Fatalf("applyProfile: %v", err)
	}
	if opts.Profile != ProfileMinimal {
		t.Fatalf("canonical profile = %q", opts.Profile)
	}
	if opts.Environment != "minimal" || opts.Resources != setupNone || opts.Scenarios != setupNone {
		t.Fatalf("selectors = env:%q resources:%q scenarios:%q", opts.Environment, opts.Resources, opts.Scenarios)
	}
	if opts.Onboarding != onboardinghandoff.ModeNone {
		t.Fatalf("onboarding = %q, want %q", opts.Onboarding, onboardinghandoff.ModeNone)
	}
	if !opts.skipGeneratedPackages() || !opts.skipScenarioCLIs() {
		t.Fatal("minimal profile must skip generated packages and scenario CLI refresh")
	}
	if got := opts.bootstrapTools(); !slices.Equal(got, []string{"git"}) {
		t.Fatalf("bootstrap tools = %v, want [git]", got)
	}
}

func TestProfileDoesNotOverwriteExplicitSelectors(t *testing.T) {
	opts := Options{Profile: "minimal", Environment: "production", Resources: "postgres", Scenarios: "web-console"}
	if err := applyProfile(&opts); err != nil {
		t.Fatalf("applyProfile: %v", err)
	}
	if opts.Environment != "production" || opts.Resources != "postgres" || opts.Scenarios != "web-console" {
		t.Fatalf("explicit selectors overwritten: %+v", opts)
	}
	if !opts.skipGeneratedPackages() || !opts.skipScenarioCLIs() {
		t.Fatal("profile-owned phase policy must remain in force")
	}
}

func TestDefaultOptionsKeepLegacyGitAndGoBootstrapTools(t *testing.T) {
	opts := Options{}
	if got := opts.bootstrapTools(); !slices.Equal(got, []string{"git", "go"}) {
		t.Fatalf("default bootstrap tools = %v, want [git go]", got)
	}
	if opts.skipGeneratedPackages() || opts.skipScenarioCLIs() {
		t.Fatal("default posture must preserve existing setup phases")
	}
}

func TestProfilesAreSortedAndIncludeToolFloors(t *testing.T) {
	profiles := Profiles()
	if len(profiles) != 3 {
		t.Fatalf("profile count = %d, want 3", len(profiles))
	}
	names := make([]string, 0, len(profiles))
	for _, profile := range profiles {
		names = append(names, profile.Name)
		if len(profile.BootstrapTools) == 0 {
			t.Fatalf("profile %q has no bootstrap tool floor", profile.Name)
		}
	}
	if !slices.Equal(names, []string{ProfileDevelopment, ProfileMinimal, ProfileProduction}) {
		t.Fatalf("profile order = %v", names)
	}
}

func TestMinimalProfileSetupSkipsHeavyPhasesAndGo(t *testing.T) {
	svc := stubSetupDeps(t)
	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)

	svc.deps.currentHost = func() vrooliruntime.Host { return vrooliruntime.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }
	var resolvedOpts hostreq.ResolveOptions
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		resolvedOpts = opts
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: environment}, nil
	}
	svc.deps.ensureRequirements = func(opts vrooliruntime.EnsureOptions, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: opts.Environment}, nil
	}
	var bootstrapTools []string
	svc.deps.ensureBootstrapTools = func(_ string, _ vrooliruntime.EnsureOptions, tools []string) error {
		bootstrapTools = append([]string(nil), tools...)
		return nil
	}
	manager := &stubCLIInstallManager{}
	svc.deps.newCLIInstallManager = func(root, home string) (cliInstallManager, error) { return manager, nil }
	svc.deps.onboardingPortCommandRunner = func(context.Context, string, ...string) ([]byte, error) {
		t.Fatal("minimal profile must not start the onboarding scenario")
		return nil, nil
	}

	stdout := &strings.Builder{}
	if err := svc.RunSetupWithOptions(root, home, Options{Profile: "presence"}, stdout, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions(minimal): %v", err)
	}
	if resolvedOpts.Environment != "minimal" || resolvedOpts.Resources != "none" || resolvedOpts.Scenarios != "none" {
		t.Fatalf("resolved options = %+v", resolvedOpts)
	}
	if !slices.Equal(bootstrapTools, []string{"git"}) {
		t.Fatalf("bootstrap tools = %v, want [git]", bootstrapTools)
	}
	if len(manager.ensuredScenarios) != 0 || manager.installAllScenarioCalls != 0 {
		t.Fatalf("minimal profile built scenario CLIs: ensured=%v all=%d", manager.ensuredScenarios, manager.installAllScenarioCalls)
	}
	out := stdout.String()
	for _, expected := range []string{
		"Checking bootstrap tools (git)...",
		"Skipping repository package generation (profile=minimal)",
		"Skipping scenario CLI preparation for this profile",
		"Skipping scenario and resource CLI refresh (profile=minimal)",
	} {
		if !strings.Contains(out, expected) {
			t.Fatalf("minimal setup output missing %q:\n%s", expected, out)
		}
	}
	if strings.Contains(out, "Generating repository packages") {
		t.Fatalf("minimal setup must not generate repository packages:\n%s", out)
	}
}
