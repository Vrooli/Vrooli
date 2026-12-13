//nolint:goconst // test data deliberately reuses stable scenario fixtures.
package scenario

import (
	"path/filepath"
	"strings"
	"testing"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
)

func TestSandboxEnvFromEnv(t *testing.T) {
	t.Setenv("VROOLI_SANDBOX_ID", "sandbox-123")
	t.Setenv("VROOLI_SANDBOX_MERGED", "/tmp/merged")
	t.Setenv("VROOLI_SANDBOX_SCOPE", "scenarios/alpha")

	env := SandboxEnvFromEnv()
	if env.ID != "sandbox-123" || env.Merged != "/tmp/merged" || env.Scope != "scenarios/alpha" {
		t.Fatalf("SandboxEnvFromEnv = %+v", env)
	}
}

func TestScenarioInScope(t *testing.T) {
	root := newScenarioRepoFixture(t)

	tests := []struct {
		name     string
		scenario string
		scope    string
		want     bool
	}{
		{name: "whole repo", scenario: "alpha", scope: "", want: true},
		{name: "scenarios root", scenario: "alpha", scope: "scenarios", want: true},
		{name: "specific scenario", scenario: "alpha", scope: "scenarios/alpha/api", want: true},
		{name: "different scenario", scenario: "alpha", scope: "scenarios/beta", want: false},
		{name: "outside scenarios", scenario: "alpha", scope: "packages/shared", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ScenarioInScope(root, tc.scenario, tc.scope); got != tc.want {
				t.Fatalf("ScenarioInScope(%q, %q) = %v, want %v", tc.scenario, tc.scope, got, tc.want)
			}
		})
	}
}

func TestResolveMergedPath(t *testing.T) {
	root := newScenarioRepoFixture(t)

	merged := "/tmp/sandbox/merged"
	if got := ResolveMergedPath(root, "alpha", "scenarios/alpha", merged); got != merged {
		t.Fatalf("exact scope path = %q", got)
	}
	if got := ResolveMergedPath(root, "alpha", "scenarios", merged); got != filepath.Join(merged, "alpha") {
		t.Fatalf("scenarios scope path = %q", got)
	}
	if got := ResolveMergedPath(root, "alpha", "", merged); got != filepath.Join(merged, "scenarios", "alpha") {
		t.Fatalf("root scope path = %q", got)
	}
}

func TestScenarioInScopeUsesContractDefinedScopePrefix(t *testing.T) {
	root := newScenarioRepoFixture(t, testkitgo.WithScenarioDir("apps"))

	if !ScenarioInScope(root, "alpha", "apps/alpha/api") {
		t.Fatal("expected contract-defined app scope to match scenario")
	}
	if ScenarioInScope(root, "alpha", "scenarios/alpha") {
		t.Fatal("unexpected legacy scenarios/ scope match under apps contract")
	}
}

func TestResolveMergedPathUsesContractDefinedScenarioDir(t *testing.T) {
	root := newScenarioRepoFixture(t, testkitgo.WithScenarioDir("apps"))

	merged := "/tmp/sandbox/merged"
	if got := ResolveMergedPath(root, "alpha", "", merged); got != filepath.Join(merged, "apps", "alpha") {
		t.Fatalf("root scope path = %q", got)
	}
	if got := ResolveMergedPath(root, "alpha", "apps", merged); got != filepath.Join(merged, "alpha") {
		t.Fatalf("apps scope path = %q", got)
	}
	if got := ResolveMergedPath(root, "alpha", "apps/alpha", merged); got != merged {
		t.Fatalf("exact app scope path = %q", got)
	}
}

func TestDiscoverIncludesSandboxOnlyScenario(t *testing.T) {
	root := t.TempDir()
	writeScenarioService(t, root, "alpha", "Canonical alpha")

	merged := t.TempDir()
	writeScenarioServiceAtPath(t, filepath.Join(merged, "alpha"), "Sandbox alpha")
	writeScenarioServiceAtPath(t, filepath.Join(merged, "beta"), "Sandbox beta")

	scenarios, err := Discover(root, SandboxEnv{Merged: merged, Scope: "scenarios"})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(scenarios) != 2 {
		t.Fatalf("scenario count = %d, want 2", len(scenarios))
	}
	if scenarios[0].Slug != "alpha" || scenarios[1].Slug != "beta" {
		t.Fatalf("scenario slugs = %q, %q", scenarios[0].Slug, scenarios[1].Slug)
	}
	if scenarios[0].Manifest.Service.Description != "Sandbox alpha" {
		t.Fatalf("alpha description = %q", scenarios[0].Manifest.Service.Description)
	}
}

func TestLoadUsesSandboxScenarioWhenInScope(t *testing.T) {
	root := t.TempDir()
	writeScenarioService(t, root, "alpha", "Canonical alpha")

	merged := t.TempDir()
	writeScenarioServiceAtPath(t, merged, "Sandbox alpha")

	loaded, err := Load(root, "alpha", SandboxEnv{Merged: merged, Scope: "scenarios/alpha"})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !loaded.Redirected {
		t.Fatalf("expected sandbox redirect")
	}
	if loaded.Manifest.Service.Description != "Sandbox alpha" {
		t.Fatalf("description = %q", loaded.Manifest.Service.Description)
	}
}

func TestLoadUsesContractDefinedScenarioLayout(t *testing.T) {
	root := newScenarioRepoFixture(t, testkitgo.WithScenarioDir("apps"))
	writeScenarioServiceUnderBase(t, filepath.Join(root, "apps"), "alpha", "Contract alpha")

	loaded, err := Load(root, "alpha", SandboxEnv{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if want := filepath.Join(root, "apps", "alpha"); loaded.Path != want {
		t.Fatalf("loaded path = %q, want %q", loaded.Path, want)
	}
	if want := filepath.Join(root, "apps", "alpha", ".vrooli", "service.json"); loaded.ServicePath != want {
		t.Fatalf("loaded service path = %q, want %q", loaded.ServicePath, want)
	}
}

func TestLoadFallsBackToCanonicalScenarioWhenSandboxPathMissing(t *testing.T) {
	root := t.TempDir()
	writeScenarioService(t, root, "alpha", "Canonical alpha")

	loaded, err := Load(root, "alpha", SandboxEnv{Merged: t.TempDir(), Scope: "scenarios/alpha"})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded.Redirected {
		t.Fatalf("expected canonical path when sandbox scenario is missing")
	}
	if loaded.Manifest.Service.Description != "Canonical alpha" {
		t.Fatalf("description = %q", loaded.Manifest.Service.Description)
	}
}

func TestLoadMissingScenarioReturnsNotFound(t *testing.T) {
	root := t.TempDir()

	if _, err := Load(root, "missing", SandboxEnv{}); err != ErrNotFound {
		t.Fatalf("Load missing scenario error = %v, want %v", err, ErrNotFound)
	}
}

func TestResolveScenarioPathIgnoresOutOfScopeSandbox(t *testing.T) {
	root := t.TempDir()
	writeScenarioService(t, root, "alpha", "Canonical alpha")

	merged := t.TempDir()
	writeScenarioServiceAtPath(t, merged, "Sandbox alpha")

	path, redirected := ResolveScenarioPath(root, "alpha", SandboxEnv{
		Merged: merged,
		Scope:  "packages/shared",
	})
	if redirected {
		t.Fatalf("expected out-of-scope sandbox to be ignored")
	}
	if want := filepath.Join(root, "scenarios", "alpha"); path != want {
		t.Fatalf("ResolveScenarioPath = %q, want %q", path, want)
	}
}

func TestDiscoverUsesContractDefinedScenarioBase(t *testing.T) {
	root := newScenarioRepoFixture(t, testkitgo.WithScenarioDir("apps"))
	writeScenarioServiceUnderBase(t, filepath.Join(root, "apps"), "alpha", "Contract alpha")
	writeScenarioServiceUnderBase(t, filepath.Join(root, "apps"), "beta", "Contract beta")

	scenarios, err := Discover(root, SandboxEnv{})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(scenarios) != 2 {
		t.Fatalf("scenario count = %d, want 2", len(scenarios))
	}
	if scenarios[0].Path != filepath.Join(root, "apps", "alpha") {
		t.Fatalf("alpha path = %q", scenarios[0].Path)
	}
	if scenarios[1].Path != filepath.Join(root, "apps", "beta") {
		t.Fatalf("beta path = %q", scenarios[1].Path)
	}
}

func TestScenarioPathHelpersUseInjectedContractResolver(t *testing.T) {
	original := contractPaths
	t.Cleanup(func() {
		contractPaths = original
	})

	contractPaths = fakeScenarioContractPaths{
		baseDir:     "/repo/apps",
		scenarioDir: "/repo/apps/alpha",
		servicePath: "/repo/apps/alpha/.custom/service.json",
	}

	if got := scenarioBaseDir("/repo"); got != "/repo/apps" {
		t.Fatalf("scenarioBaseDir = %q", got)
	}
	if got := scenarioRootPath("/repo", "alpha"); got != "/repo/apps/alpha" {
		t.Fatalf("scenarioRootPath = %q", got)
	}
	if got := scenarioServicePath("/repo", "alpha", "/repo/apps/alpha"); got != "/repo/apps/alpha/.custom/service.json" {
		t.Fatalf("scenarioServicePath = %q", got)
	}
}

func TestRepoContractPathsFallbacksWithoutContract(t *testing.T) {
	root := t.TempDir()
	resolver := repoContractPaths{}

	if got, want := resolver.ScenarioBaseDir(root), filepath.Join(root, "scenarios"); got != want {
		t.Fatalf("ScenarioBaseDir = %q, want %q", got, want)
	}
	if got, want := resolver.ScenarioRootPath(root, "alpha"), filepath.Join(root, "scenarios", "alpha"); got != want {
		t.Fatalf("ScenarioRootPath = %q, want %q", got, want)
	}
	if got, want := resolver.ScenarioServicePath(root, "alpha", filepath.Join(root, "scenarios", "alpha")), filepath.Join(root, "scenarios", "alpha", ".vrooli", "service.json"); got != want {
		t.Fatalf("ScenarioServicePath = %q, want %q", got, want)
	}
}

func TestScanSandboxScenarioNamesRespectsScope(t *testing.T) {
	root := newScenarioRepoFixture(t)

	merged := t.TempDir()
	writeScenarioServiceAtPath(t, merged, "Scoped alpha")

	names, err := scanSandboxScenarioNames(root, SandboxEnv{Merged: merged, Scope: "scenarios/alpha"})
	if err != nil {
		t.Fatalf("scanSandboxScenarioNames: %v", err)
	}
	if got := strings.Join(names, ","); got != "alpha" {
		t.Fatalf("sandbox names = %q, want alpha", got)
	}

	names, err = scanSandboxScenarioNames(root, SandboxEnv{Merged: merged, Scope: "packages/shared"})
	if err != nil {
		t.Fatalf("scanSandboxScenarioNames unrelated scope: %v", err)
	}
	if len(names) != 0 {
		t.Fatalf("expected unrelated sandbox scope to contribute no scenarios, got %v", names)
	}
}

func TestScanSandboxScenarioNamesSupportsRepoRootScope(t *testing.T) {
	root := newScenarioRepoFixture(t)

	merged := t.TempDir()
	writeScenarioServiceAtPath(t, filepath.Join(merged, "scenarios", "alpha"), "Sandbox alpha")

	names, err := scanSandboxScenarioNames(root, SandboxEnv{Merged: merged, Scope: ""})
	if err != nil {
		t.Fatalf("scanSandboxScenarioNames repo scope: %v", err)
	}
	if got := strings.Join(names, ","); got != "alpha" {
		t.Fatalf("sandbox names = %q, want alpha", got)
	}
}

func TestScanSandboxScenarioNamesUsesContractDefinedScenarioDir(t *testing.T) {
	root := newScenarioRepoFixture(t, testkitgo.WithScenarioDir("apps"))

	merged := t.TempDir()
	writeScenarioServiceAtPath(t, filepath.Join(merged, "apps", "alpha"), "Sandbox alpha")

	names, err := scanSandboxScenarioNames(root, SandboxEnv{Merged: merged, Scope: ""})
	if err != nil {
		t.Fatalf("scanSandboxScenarioNames repo scope: %v", err)
	}
	if got := strings.Join(names, ","); got != "alpha" {
		t.Fatalf("sandbox names = %q, want alpha", got)
	}
}

func TestDiscoverReportContinuesAfterInvalidScenario(t *testing.T) {
	root := newScenarioRepoFixture(t)
	writeScenarioService(t, root, "alpha", "Valid alpha")
	testkitgo.WriteFile(t, filepath.Join(root, "scenarios", "broken", ".vrooli", "service.json"), `{
  "service": {"name": "broken"},
  "cli": {
    "enabled": true,
    "command": "broken",
    "adapter": {"kind": "go_module", "module_path": "cli"}
  }
}`)

	report, err := DiscoverReport(root, SandboxEnv{})
	if err != nil {
		t.Fatalf("DiscoverReport: %v", err)
	}
	if len(report.Items) != 1 || report.Items[0].Slug != "alpha" {
		t.Fatalf("items = %#v", report.Items)
	}
	if len(report.Failures) != 1 {
		t.Fatalf("failures = %#v", report.Failures)
	}
	if report.Failures[0].Name != "broken" || report.Failures[0].Kind != "scenario" {
		t.Fatalf("failure = %#v", report.Failures[0])
	}
}

func TestDiscoverIgnoresDirectoriesOutsideScenarioSlugContract(t *testing.T) {
	root := newScenarioRepoFixture(t)
	writeScenarioService(t, root, "alpha", "Valid alpha")
	writeScenarioServiceAtPath(t, filepath.Join(root, "scenarios", ".alpha-book-facts.abc123"), "Scratch worktree")

	items, err := Discover(root, SandboxEnv{})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(items) != 1 || items[0].Slug != "alpha" {
		t.Fatalf("discovered scenarios = %#v, want only alpha", items)
	}
}

func TestDiscoverIgnoresInvalidScenarioInSandboxScope(t *testing.T) {
	root := t.TempDir()
	writeScenarioService(t, root, "alpha", "Canonical alpha")

	merged := t.TempDir()
	writeScenarioServiceAtPath(t, filepath.Join(merged, ".alpha-book-facts.abc123"), "Scratch worktree")
	items, err := Discover(root, SandboxEnv{Merged: merged, Scope: "scenarios/.alpha-book-facts.abc123"})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(items) != 1 || items[0].Slug != "alpha" {
		t.Fatalf("discovered scenarios = %#v, want only canonical alpha", items)
	}
}

func TestLoadRejectsNamesOutsideScenarioSlugContract(t *testing.T) {
	root := t.TempDir()
	writeScenarioServiceAtPath(t, filepath.Join(root, "scenarios", ".alpha-book-facts.abc123"), "Scratch worktree")
	if _, err := Load(root, ".alpha-book-facts.abc123", SandboxEnv{}); err != ErrNotFound {
		t.Fatalf("Load hidden scratch scenario error = %v, want %v", err, ErrNotFound)
	}
}
