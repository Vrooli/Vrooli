package setupcontract

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

func TestResolveCanonicalizesAliases(t *testing.T) {
	for _, alias := range []string{"presence", "bridge-node", "managed-connection", " Minimal "} {
		profile, err := Resolve(alias)
		if err != nil {
			t.Fatalf("Resolve(%q): %v", alias, err)
		}
		if profile.Name != ProfileMinimal {
			t.Fatalf("Resolve(%q).Name = %q, want %q", alias, profile.Name, ProfileMinimal)
		}
	}
	if _, err := Resolve("staging"); err == nil || !strings.Contains(err.Error(), "supported: development, minimal, production") {
		t.Fatalf("unknown profile error = %v", err)
	}
}

func TestProfilesAreSortedAndIncludeToolFloors(t *testing.T) {
	profiles := All()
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

// A fresh Node installation does not supply pnpm. Full profiles must be
// able to build a UI even when the first consumer arrives after setup.
func TestProfilesThatGeneratePackagesBringTheToolsForIt(t *testing.T) {
	for _, profile := range All() {
		if profile.SkipGeneratedPackages {
			continue
		}
		for _, tool := range []string{"go", "node", "pnpm"} {
			if !slices.Contains(profile.BootstrapTools, tool) {
				t.Errorf("%s generates packages without %s: %v", profile.Name, tool, profile.BootstrapTools)
			}
		}
	}
}

func TestMinimalProfileIsLowResourceNodePosture(t *testing.T) {
	profile, err := Resolve("presence")
	if err != nil {
		t.Fatal(err)
	}
	if profile.Environment != EnvironmentMinimal || profile.Resources != "none" || profile.Scenarios != "none" || profile.Onboarding != OnboardingNone {
		t.Fatalf("minimal profile = %+v", profile)
	}
	if !profile.SkipGeneratedPackages || !profile.SkipScenarioCLIs || !profile.SkipResourceArtifacts {
		t.Fatalf("minimal profile must skip heavy phases and managed-service resource artifacts: %+v", profile)
	}
	if !slices.Equal(profile.BootstrapTools, []string{"git"}) {
		t.Fatalf("bootstrap tools = %v, want [git]", profile.BootstrapTools)
	}
}

func TestProfilesExposeAliasesAndSingleSourceHelp(t *testing.T) {
	var minimalAliases []string
	for _, profile := range All() {
		if profile.Name == ProfileMinimal {
			minimalAliases = append([]string(nil), profile.Aliases...)
		}
	}
	if !slices.Equal(minimalAliases, []string{"bridge-node", "managed-connection", "presence"}) {
		t.Fatalf("minimal aliases = %v", minimalAliases)
	}
	description := FlagDescription()
	for _, want := range []string{"development|minimal|production", "bridge-node, managed-connection, presence"} {
		if !strings.Contains(description, want) {
			t.Fatalf("FlagDescription missing %q: %s", want, description)
		}
	}
	var rendered bytes.Buffer
	if err := RenderProfiles(&rendered, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rendered.String(), `"aliases": [`) || !strings.Contains(rendered.String(), `"presence"`) {
		t.Fatalf("profiles JSON missing aliases: %s", rendered.String())
	}
	if !slices.Equal(Environments(), []string{"development", "production", "minimal"}) {
		t.Fatalf("environments = %v", Environments())
	}
	if ValidEnvironment("production") == false || ValidEnvironment("staging") {
		t.Fatal("ValidEnvironment rejected or accepted the wrong value")
	}
}

func TestSelectionVersionContract(t *testing.T) {
	if SelectionSchemaVersion != "v1" {
		t.Fatalf("SelectionSchemaVersion = %q", SelectionSchemaVersion)
	}
	if err := ValidateSelectionVersion(" v1 "); err != nil {
		t.Fatalf("current selection version rejected: %v", err)
	}
	for _, version := range []string{"", "v99"} {
		if err := ValidateSelectionVersion(version); err == nil || !strings.Contains(err.Error(), "unsupported setup selection schema version") {
			t.Fatalf("selection version %q error = %v", version, err)
		}
	}
}

func TestAccountSetupPreservesToolFloorWithoutHostActivation(t *testing.T) {
	for _, name := range []string{ProfileDevelopment, ProfileProduction} {
		p, err := ResolveAccount(name)
		if err != nil || p.Name != name || p.Environment != name || !slices.Equal(p.BootstrapTools, FullToolFloor()) ||
			p.Resources != "none" || p.Scenarios != "none" || p.Onboarding != OnboardingNone ||
			!p.SkipScenarioCLIs || !p.SkipGeneratedPackages || p.SkipResourceArtifacts {
			t.Fatalf("account %s: %+v, %v", name, p, err)
		}
		p.BootstrapTools[0] = "mutated"
		ordinary, err := Resolve(name)
		if err != nil || !slices.Equal(ordinary.BootstrapTools, FullToolFloor()) || ordinary.Resources != "" ||
			ordinary.SkipGeneratedPackages || ordinary.SkipScenarioCLIs {
			t.Fatalf("ordinary %s changed: %+v, %v", name, ordinary, err)
		}
	}
	for _, name := range []string{"", "unknown", ProfileMinimal, "bridge-node"} {
		if _, err := ResolveAccount(name); err == nil {
			t.Errorf("accepted account setup for %q", name)
		}
	}
}
