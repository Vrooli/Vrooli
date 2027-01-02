package capabilities

import (
	"testing"

	capabilityregistry "github.com/vrooli/vrooli/packages/capability-registry-go"
)

// Renting and ending work without every other app but Bridge, so the lifecycle
// must neither start nor wait for them. Each says what is lost without it.
func TestOnlyBridgeIsNeededToStart(t *testing.T) {
	registry := NewRegistry()
	if registry == nil {
		t.Fatal("the manifest was not read")
	}
	if err := registry.Validate(); err != nil {
		t.Fatal(err)
	}
	apps := map[string]capabilityregistry.Def{}
	for _, def := range registry.Definitions() {
		apps[def.DependencySlug] = def
		if needed := def.DependencySlug == "vrooli-bridge"; def.Required != needed || !needed && def.StartupPolicy != "ignore" {
			t.Errorf("%s: required %t, at start %q", def.DependencySlug, def.Required, def.StartupPolicy)
		}
		if def.Description == "" {
			t.Errorf("%s does not say what it is for", def.DependencySlug)
		}
	}
	for _, used := range []string{"vrooli-bridge", "system-monitor", "landing-page-business-suite", "treasury", "scenario-authenticator", "vrooli-onboarding", "data-backup-manager", "notification-hub", "money-ledger"} {
		if _, ok := apps[used]; !ok {
			t.Errorf("%s is used and not declared", used)
		}
	}
}

// The start of the whole app must not depend on this list.
func TestAMissingManifestIsNoReasonToStop(t *testing.T) {
	t.Setenv("VROOLI_RUNTIME_RELEASE_ID", "one")
	t.Setenv("SCENARIO_PATH", t.TempDir())
	if NewRegistry() != nil {
		t.Error("a list came from nowhere")
	}
}
