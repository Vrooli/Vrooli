package lifecycle

import (
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/runtimediagnostics"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

func TestRuntimeDiagnosticsUsesOnlyControlPlaneDirectoryAndLaunchIdentity(t *testing.T) {
	session := runtimeRegistrySession{enabled: true, diagnosticsDir: "/operator/state/runtime-diagnostics", instance: scenarioruntime.Instance{InstanceID: "inst-current", Generation: 7}}
	env := map[string]string{runtimediagnostics.DirectoryEnv: "/untrusted"}
	session.injectEnv(env)
	if env[runtimediagnostics.DirectoryEnv] != session.diagnosticsDir || env[runtimeRegistryInstanceEnv] != "inst-current" || env[runtimeRegistryGenerationEnv] != "7" {
		t.Fatalf("injected environment=%v", env)
	}
	disabledRuntimeRegistrySession().injectEnv(nil)
}

func TestDisposableInstanceStorageRootScopesScenarioEnvironment(t *testing.T) {
	rootA := filepath.Join(t.TempDir(), "disposable-scenarios", "sandbox-a", "alpha")
	rootB := filepath.Join(t.TempDir(), "disposable-scenarios", "sandbox-b", "alpha")
	for name, root := range map[string]string{"sandbox-a": rootA, "sandbox-b": rootB} {
		runtimeRoot, err := resolveInstanceStorageRoot(root)
		if err != nil {
			t.Fatalf("resolve %s: %v", name, err)
		}
		env := map[string]string{"VROOLI_STORAGE_ROOT": "/operator/default"}
		runtimeRegistrySession{enabled: true, instanceStorageRoot: runtimeRoot}.injectEnv(env)
		if got := env["VROOLI_STORAGE_ROOT"]; got != root {
			t.Errorf("%s storage root = %q, want %q", name, got, root)
		}
	}
	if rootA == rootB {
		t.Fatal("disposable sandboxes share a scenario storage root")
	}
	if _, err := resolveInstanceStorageRoot("relative/storage"); err == nil {
		t.Fatal("relative instance storage root was accepted")
	}
}
