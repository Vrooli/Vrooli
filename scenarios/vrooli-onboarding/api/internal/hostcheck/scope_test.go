package hostcheck

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/projectstate"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
)

// [REQ:ONB-HOST-SCOPE-PARITY]
// Use the actual manifests a newly joined computer sees, without running
// tools, reading an operator's settings or inspecting its safeguards.
func TestProductionJoinHostScope(t *testing.T) {
	root, home := testutil.Checkout(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("VROOLI_ENVIRONMENT", "")
	if err := projectstate.MarkBootstrapComplete(home, root, "production"); err != nil {
		t.Fatal(err)
	}
	state := installation.Settings{Scenarios: map[string]operatorstate.ScenarioChoice{
		"system-monitor":         {Mode: operatorstate.ModeAlwaysOn},
		"scenario-authenticator": {Mode: operatorstate.ModeAlwaysOn},
		"vrooli-bridge":          {Mode: operatorstate.ModeAlwaysOn},
	}}
	apps, err := installation.AppsFor(root, state)
	if err != nil {
		t.Fatal(err)
	}
	closure, err := installation.ClosureOf(root, apps, state)
	if err != nil {
		t.Fatal(err)
	}
	ready, err := ForReadiness(root, state, closure)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"protoc", "protoc-gen-es", "cloudflared"} {
		if slices.Contains(hostNames(ready.Tools), name) {
			t.Errorf("production join includes development tool %q", name)
		}
	}
	if !slices.ContainsFunc(ready.Safeguards, func(item Item) bool {
		return item.Name == "emergency_watchdog" && item.Required
	}) {
		t.Fatal("the required watchdog disappeared from readiness")
	}

	t.Setenv("VROOLI_ENVIRONMENT", "development")
	setup, err := For(root, state, closure)
	if err != nil {
		t.Fatal(err)
	}
	if tools := hostNames(setup.Tools); !slices.Contains(tools, "protoc") || slices.Contains(tools, "cloudflared") {
		t.Fatalf("explicit development setup should require protoc but exclude develop-only tools, got %v", tools)
	}
}

// [REQ:ONB-HOST-SCOPE-PARITY]
func TestHostScopeUsesTheAppliedResourcesAndReadinessPhase(t *testing.T) {
	root, _ := testutil.ProjectScope(t)
	t.Setenv("VROOLI_ENVIRONMENT", "minimal")
	testutil.AppFile(t, root, "alpha", `"resources":{
		"off":{"required":true,"enabled":false},
		"ignored":{"required":true,"startup_policy":"ignore"},
		"extra":{"required":false},
		"needed":{"required":true}
	}`)
	for _, name := range []string{"off", "ignored", "extra", "shared", "chosen"} {
		testutil.Write(t, filepath.Join(root, "resources", name, "resource.json"),
			`{"hostTools":[{"name":"`+name+`","required":true}]}`)
	}
	testutil.Write(t, filepath.Join(root, "resources", "needed", "resource.json"), `{
		"dependencies":["shared"],
		"hostTools":[{"name":"minimal","environments":["minimal"],"required":true},{"name":"not-here","environments":["production"],"required":true}],
		"hostSafeguards":[{"name":"check","when":["readiness"],"required":true}]
	}`)
	state := installation.Settings{Resources: map[string]operatorstate.EnabledChoice{"chosen": {Enabled: boolPointer(true)}}}
	apps := []installation.App{{Name: "alpha", Mode: operatorstate.ModeAlwaysOn}}
	closure, err := installation.ClosureOf(root, apps, state)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := For(root, state, closure)
	if err != nil {
		t.Fatal(err)
	}
	requireSameNames(t, "setup tools", hostNames(setup.Tools), []string{"chosen", "jq", "minimal", "shared"})
	requireSameNames(t, "setup safeguards", hostNames(setup.Safeguards), []string{"workspace_sandbox_userns"})
	ready, err := ForReadiness(root, state, closure)
	if err != nil {
		t.Fatal(err)
	}
	requireSameNames(t, "readiness tools", hostNames(ready.Tools), hostNames(setup.Tools))
	requireSameNames(t, "readiness safeguards", hostNames(ready.Safeguards), []string{"check", "workspace_sandbox_userns"})
	if !ready.Safeguards[0].Required || ready.Safeguards[0].Status != NotKnown {
		t.Fatalf("missing required check should still block readiness: %+v", ready.Safeguards[0])
	}
}
