package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/agentcatalog"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/resources/testkit"
)

func TestManagedUpdateDelegatesToControlPlane(t *testing.T) {
	dir := t.TempDir()
	argsPath := filepath.Join(dir, "args")
	stub := filepath.Join(dir, "vrooli")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$CODEX_UPDATE_ARGS\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("CODEX_UPDATE_ARGS", argsPath)
	command := managedUpdateCommand(cliapp.Command{Name: "update"})
	if command.Description != "Update Codex through Vrooli's managed harness lifecycle" {
		t.Fatalf("description = %q", command.Description)
	}
	if err := command.Run(nil); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(got)) != "resource\nupdate\ncodex" {
		t.Fatalf("delegated arguments = %q", got)
	}
	if err := command.Run([]string{"--force"}); err == nil || !strings.Contains(err.Error(), "vrooli resource update codex") {
		t.Fatalf("unexpected argument error = %v", err)
	}
}

func TestDeliveryModelPolicyHasOnlyOperatorAuthorizedTargets(t *testing.T) {
	catalog, err := agentcatalog.ReadCodingRoleCatalog("codex", "../model-policy.json")
	if err != nil {
		t.Fatal(err)
	}
	for roleName, models := range map[string][]string{"code.delivery": {"gpt-6.1-terra"}, "judgment.supervision": {"gpt-6.1-terra"}, "code.research": {"gpt-6-luna"}, "code.fallback": {"gpt-6.2-sol"}} {
		role, ok := catalog.Roles[roleName]
		if !ok || role.Model != models[0] || role.CanonicalModel != "codex/"+models[0] || len(role.Fallbacks) != len(models)-1 || len(role.Models) != len(models) || role.Challenger != nil {
			t.Fatalf("%s must have only the authorized ordered models: %+v", roleName, role)
		}
		for index, model := range models {
			selection := role.Models[index]
			if selection.Model != model || selection.Source != "codex-subscription" || selection.Effort == nil || *selection.Effort != "medium" {
				t.Fatalf("%s candidate %d must use %s subscription/medium: %+v", roleName, index, model, selection)
			}
			if index > 0 && role.Fallbacks[index-1] != model {
				t.Fatalf("%s fallback order differs: %v", roleName, role.Fallbacks)
			}
		}
	}
	for _, model := range []string{"gpt-6-astra", "gpt-6.2-astra", "gpt-6.1-sol", "gpt-5.6-terra"} {
		if !slices.Contains(catalog.ExcludedModels, model) {
			t.Fatalf("globally prohibited model no longer excluded: %s", model)
		}
	}
	for name, role := range catalog.Roles {
		if name != "code.fallback" && role.Model == "gpt-6.2-sol" {
			t.Fatalf("ordinary role silently selected Sol: %s", name)
		}
	}
	for _, model := range []string{"gpt-6.2-sol"} {
		roles := catalog.RestrictedModels[model]
		if len(roles) != 1 || roles[0] != "code.fallback" {
			t.Fatalf("%s must remain reserved for recorded failure fallback: %v", model, roles)
		}
	}
}

func TestNewAppConfiguresResourceApp(t *testing.T) {
	h := testkit.Handlers(t)
	if h.Stdout == nil {
		t.Fatal("test harness must provide stdout")
	}
	app, err := newApp()
	if err != nil {
		t.Fatalf("newApp() error = %v", err)
	}
	if app == nil {
		t.Fatal("newApp() returned nil app")
	}
	if app.CLI == nil {
		t.Fatal("newApp() returned nil CLI")
	}
	if app.StaleChecker == nil {
		t.Fatal("newApp() returned nil stale checker")
	}
	if app.StaleChecker.SourceContextPath != ".." {
		t.Fatalf("SourceContextPath = %q, want %q", app.StaleChecker.SourceContextPath, "..")
	}
	if app.StaleChecker.ManifestSourcePath != "resource.json" {
		t.Fatalf("ManifestSourcePath = %q, want %q", app.StaleChecker.ManifestSourcePath, "resource.json")
	}
	if len(app.StaleChecker.FreshnessInputs) != 4 {
		t.Fatalf("FreshnessInputs len = %d, want 4", len(app.StaleChecker.FreshnessInputs))
	}
	if got, want := app.StaleChecker.FreshnessInputs[0], "cli/**"; got != want {
		t.Fatalf("FreshnessInputs[0] = %q, want %q", got, want)
	}
	if got, want := app.StaleChecker.FreshnessInputs[1], "resource.json"; got != want {
		t.Fatalf("FreshnessInputs[1] = %q, want %q", got, want)
	}
	if got, want := app.StaleChecker.FreshnessInputs[2], "../../packages/cli-core"; got != want {
		t.Fatalf("FreshnessInputs[2] = %q, want %q", got, want)
	}
	if got, want := app.StaleChecker.FreshnessInputs[3], "../../packages/proto/gen/.vrooli-proto-artifact.json"; got != want {
		t.Fatalf("FreshnessInputs[3] = %q, want %q", got, want)
	}
}
