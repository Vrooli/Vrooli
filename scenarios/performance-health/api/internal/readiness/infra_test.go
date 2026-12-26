package readiness

import "testing"

// [REQ:PH-TIER-001] Each perf-build infra detector recognizes its piece.
func TestDetectInfraInstrumentedHasNoFindings(t *testing.T) {
	root := writeInstrumentedReactVite(t)
	if got := detectInfra(root); len(got) != 0 {
		t.Fatalf("instrumented tree should have no findings, got %d: %+v", len(got), got)
	}
	if !infraComplete(root) {
		t.Fatal("infraComplete should be true for the instrumented tree")
	}
}

func TestDetectInfraBareHasAllFindings(t *testing.T) {
	root := writeBareReactVite(t)
	got := detectInfra(root)
	if len(got) != 4 {
		t.Fatalf("bare tree should have 4 findings, got %d: %+v", len(got), got)
	}
	if infraComplete(root) {
		t.Fatal("infraComplete should be false for the bare tree")
	}
	for _, f := range got {
		if !f.Autofixable {
			t.Fatalf("finding %q should be autofixable", f.Code)
		}
		if f.Severity != "warning" {
			t.Fatalf("finding %q severity = %q, want warning", f.Code, f.Severity)
		}
	}
}

// A vite config that aliases react-dom/profiling unconditionally (no profile
// mode gate) is NOT the prescribed infra and is reported missing.
func TestViteProfileModeRequiresKeepNamesAndModeGate(t *testing.T) {
	root := t.TempDir()
	mustMkdir(t, root+"/ui")
	mustWrite(t, root+"/ui/vite.config.ts", `export default { resolve: { alias: { "react-dom/client": "react-dom/profiling" } } };`)
	if viteProfileModePresent(uiRoot(root)) {
		t.Fatal("alias without keepNames + mode gate should be reported missing")
	}
}

func TestViteProfileModeAcceptsCanonicalScenarioConfig(t *testing.T) {
	root := t.TempDir()
	mustMkdir(t, root+"/ui")
	mustWrite(t, root+"/ui/package.json", `{"devDependencies":{"vite":"^7.3.7"}}`)
	mustWrite(t, root+"/ui/vite.config.ts", `import { scenarioViteConfig } from "@vrooli/react-component-library/tooling/scenario-vite-config";
export default scenarioViteConfig([], { envPrefix: ["VITE_"] });`)
	if !viteProfileModePresent(uiRoot(root)) {
		t.Fatal("canonical scenarioViteConfig should provide the profile alias and keepNames defaults")
	}
}

func TestVite8RequiresRolldownNamePreservationWithSharedConfig(t *testing.T) {
	root := t.TempDir()
	mustMkdir(t, root+"/ui")
	mustWrite(t, root+"/ui/package.json", `{"devDependencies":{"vite":"^8.4.1"}}`)
	config := `import { scenarioViteConfig } from "@vrooli/react-component-library/tooling/scenario-vite-config";
export default scenarioViteConfig([], ({ mode }) => ({ profileKeepNames: false, build: mode === "profile" ? { rolldownOptions: { output: { keepNames: true } } } : undefined }));`
	mustWrite(t, root+"/ui/vite.config.ts", config)
	if !viteProfileModePresent(uiRoot(root)) {
		t.Fatal("Vite 8 Rolldown output keepNames should satisfy profile readiness")
	}
	mustWrite(t, root+"/ui/vite.config.ts", `import { scenarioViteConfig } from "@vrooli/react-component-library/tooling/scenario-vite-config";
export default scenarioViteConfig([], ({ mode }) => ({ profileKeepNames: false, build: mode === "profile" ? { rolldownOptions: { output: { keepNames: false } } } : undefined }));`)
	if viteProfileModePresent(uiRoot(root)) {
		t.Fatal("Vite 8 with name preservation disabled should remain incomplete")
	}
}

func TestVite8DoesNotTrustLegacySharedEsbuildDefault(t *testing.T) {
	root := t.TempDir()
	mustMkdir(t, root+"/ui")
	mustWrite(t, root+"/ui/package.json", `{"devDependencies":{"vite":"^8.4.1"}}`)
	mustWrite(t, root+"/ui/vite.config.ts", `import { scenarioViteConfig } from "@vrooli/react-component-library/tooling/scenario-vite-config";
export default scenarioViteConfig([], ({ mode }) => ({ mode }));`)
	if viteProfileModePresent(uiRoot(root)) {
		t.Fatal("Vite 8 must not trust the legacy esbuild keepNames setting")
	}
}

func TestViteProfileModeRejectsDisabledCanonicalDefaults(t *testing.T) {
	root := t.TempDir()
	mustMkdir(t, root+"/ui")
	mustWrite(t, root+"/ui/vite.config.ts", `import { scenarioViteConfig } from "@vrooli/react-component-library/tooling/scenario-vite-config";
export default scenarioViteConfig([], { profileAliases: false, profileKeepNames: false });`)
	if viteProfileModePresent(uiRoot(root)) {
		t.Fatal("explicitly disabled profile aliases and keepNames should be reported missing")
	}
}
