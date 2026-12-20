package reactvitest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPolicyFromSettingsKeepsProjectionInterpretationInAdapter(t *testing.T) {
	policy := PolicyFromSettings(map[string]json.RawMessage{
		"environment":       json.RawMessage(`"jsdom"`),
		"setup_files":       json.RawMessage(`["./src/test-setup.ts"]`),
		"coverage_provider": json.RawMessage(`"v8"`),
	})
	if policy.Environment != "jsdom" || len(policy.SetupFiles) != 1 || policy.CoverageProvider != "v8" {
		t.Fatalf("policy = %+v", policy)
	}
}

func TestValidatePolicySettingsRejectsUnknownNativeKeys(t *testing.T) {
	err := ValidatePolicySettings(map[string]json.RawMessage{"unknown_runner_flag": json.RawMessage(`true`)})
	if err == nil {
		t.Fatal("unknown adapter setting unexpectedly accepted")
	}
}

func TestParseProjectionExtractsDeclaredVitestContract(t *testing.T) {
	projection := Parse(`
    // test config
    export default { test: { environment: 'jsdom', setupFiles: ['./src/test-setup.ts'], coverage: {
      provider: 'v8', reporter: ['text', 'json-summary'], include: ['src/**/*.{ts,tsx}'],
      exclude: ['**/*.test.tsx'], reportOnFailure: true, thresholds: { lines: 80, functions: 81, branches: 82, statements: 83 }
    } } }
  `, `export default [{ rules: { 'no-restricted-imports': ['error', 'src/test-utils', 'features/*/mocks'] } }]`)
	if !projection.HasVitestConfig || projection.Environment != "jsdom" || projection.CoverageProvider != "v8" {
		t.Fatalf("projection = %+v", projection)
	}
	if !projection.ReportOnFailure || projection.Thresholds["branches"] != 82 || !projection.HasImportBanRule {
		t.Fatalf("projection completeness = %+v", projection)
	}
	if !ContainsAllSetupFiles(projection.SetupFiles, []string{"src/test-setup.ts"}) {
		t.Fatalf("setup files = %v", projection.SetupFiles)
	}
}

func TestParseKnowledgeObservatoryScenarioViteConfigUsesSharedDefaults(t *testing.T) {
	repoRoot := findReactViteRepoRoot(t)
	root := filepath.Join(repoRoot, "scenarios", "knowledge-observatory", "ui")
	config, err := os.ReadFile(filepath.Join(root, "vite.config.ts"))
	if err != nil {
		t.Fatal(err)
	}
	projection := ParseWithScenarioViteDefaults(root, string(config), "")
	if projection.Environment != "jsdom" || !ContainsAllSetupFiles(projection.SetupFiles, []string{"./src/test-setup.ts"}) {
		t.Fatalf("shared environment/setup defaults were not projected: %+v", projection)
	}
	if projection.CoverageProvider != "v8" || !projection.HasReportOnFailure || !projection.ReportOnFailure {
		t.Fatalf("shared coverage defaults were not projected: %+v", projection)
	}
	if !ContainsAllStrings(projection.CoverageInclude, []string{"src/**/*.{ts,tsx}"}) || len(projection.CoverageExclude) == 0 {
		t.Fatalf("shared coverage denominator defaults were not projected: %+v", projection)
	}
	if !ContainsAllStrings(projection.CoverageReporters, []string{"json-summary", "json", "text"}) {
		t.Fatalf("scenario reporter override was not projected: %+v", projection)
	}
	for _, drift := range AnalyzeProjection(ProjectionInput{RootPath: root, Policy: DefaultPolicy()}) {
		if strings.Contains(drift.Observed, "missing jsdom environment") ||
			strings.Contains(drift.Observed, "missing setupFiles") ||
			strings.Contains(drift.Observed, "missing V8 coverage provider") ||
			strings.Contains(drift.Observed, "missing source coverage include") ||
			strings.Contains(drift.Observed, "missing coverage exclusions") ||
			strings.Contains(drift.Observed, "missing coverage reportOnFailure") {
			t.Fatalf("delegated helper default incorrectly reported as absent: %+v", drift)
		}
	}
}

func TestParseScenarioViteConfigMergesSharedDefaultsAndLiteralOverrides(t *testing.T) {
	repoRoot := findReactViteRepoRoot(t)
	helper, err := os.ReadFile(filepath.Join(repoRoot, "packages", "react-component-library", "tooling", "scenario-vite-config.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	uiRoot := filepath.Join(root, "scenarios", "demo", "ui")
	helperPath := filepath.Join(root, "packages", "react-component-library", "tooling", "scenario-vite-config.mjs")
	if err := os.MkdirAll(filepath.Dir(helperPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(helperPath, helper, 0o644); err != nil {
		t.Fatal(err)
	}
	config := `import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";
export default scenarioViteConfig([], {
  test: {
    environment: "happy-dom",
    setupFiles: ["./custom-setup.ts"],
    coverage: { provider: "istanbul", reporter: ["custom"], reportOnFailure: false, include: [] },
  },
});`
	projection := ParseWithScenarioViteDefaults(uiRoot, config, "")
	if projection.Environment != "happy-dom" || !ContainsAllSetupFiles(projection.SetupFiles, []string{"custom-setup.ts"}) {
		t.Fatalf("literal test overrides were not applied: %+v", projection)
	}
	if projection.CoverageProvider != "istanbul" || !projection.HasReportOnFailure || projection.ReportOnFailure {
		t.Fatalf("literal coverage overrides were not applied: %+v", projection)
	}
	if !ContainsAllStrings(projection.CoverageReporters, []string{"custom"}) || len(projection.CoverageInclude) != 0 {
		t.Fatalf("array overrides, including an empty array, were not applied: %+v", projection)
	}
	if len(projection.CoverageExclude) == 0 {
		t.Fatalf("unspecified nested coverage fields should inherit helper defaults: %+v", projection)
	}
	if !projection.HasVitestConfig {
		t.Fatal("delegating config should remain recognized as Vitest config")
	}
}

func TestAnalyzeProjectionReturnsAdapterOwnedDrift(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{"scripts":{"test":"vitest run"},"devDependencies":{"vitest":"1"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "vite.config.ts"), []byte("export default { test: { environment: 'jsdom' } }"), 0o644); err != nil {
		t.Fatal(err)
	}
	drifts := AnalyzeProjection(ProjectionInput{RootPath: root, Policy: ProjectionPolicy{Environment: "jsdom", CoverageProvider: "v8", ReportOnFailure: true}})
	if len(drifts) == 0 {
		t.Fatal("expected adapter-owned projection drift")
	}
	for _, drift := range drifts {
		if drift.File == "" || drift.Message == "" || drift.Remediation == "" {
			t.Fatalf("incomplete drift = %+v", drift)
		}
	}
}

func TestAnalyzeArchitectureReturnsReactSpecificDrift(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		path := filepath.Join(src, "Button"+string(rune('A'+i))+".test.tsx")
		if err := os.WriteFile(path, []byte("import { render } from '@testing-library/react'\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	drifts := AnalyzeArchitecture(root)
	seen := map[string]bool{}
	for _, drift := range drifts {
		seen[drift.Code] = true
	}
	if !seen["TEST_UTIL_MISSING"] {
		t.Fatalf("architecture drifts = %+v", drifts)
	}
	utils := filepath.Join(src, "test-utils")
	if err := os.MkdirAll(utils, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(utils, "renderWithProviders.tsx"), []byte("export const renderWithProviders = () => undefined\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	drifts = AnalyzeArchitecture(root)
	seen = map[string]bool{}
	for _, drift := range drifts {
		seen[drift.Code] = true
	}
	if !seen["UNIT_POLICY_PROJECTION_DRIFT"] {
		t.Fatalf("architecture drifts after helper = %+v", drifts)
	}
}

func TestNativeCoverageThresholdsAreDriftBecauseThePolicyOwnsTheGate(t *testing.T) {
	root := t.TempDir()
	writeProjectionFile(t, filepath.Join(root, "package.json"), `{"scripts":{"test":"vitest run","test:coverage":"vitest run --coverage"},"devDependencies":{"vitest":"1"}}`)
	writeProjectionFile(t, filepath.Join(root, "vite.config.ts"), "export default { test: { environment: 'jsdom', coverage: { provider: 'v8', thresholds: { lines: 85, statements: 85, functions: 85, branches: 85 } } } }")

	var duplicate *ProjectionDrift
	for _, drift := range AnalyzeProjection(ProjectionInput{RootPath: root, Policy: DefaultPolicy()}) {
		if drift.Observed == "duplicate native coverage gate" {
			drift := drift
			duplicate = &drift
		}
	}
	if duplicate == nil || duplicate.Evidence != "coverage.thresholds lines=85,statements=85,functions=85,branches=85" {
		t.Fatalf("native thresholds must be reported as a second owner, got %+v", duplicate)
	}
}

func TestEffectiveConfigPathFollowsVitestResolution(t *testing.T) {
	root := t.TempDir()
	if got := EffectiveConfigPath(root, "vitest run --coverage"); got != filepath.Join(root, "vite.config.ts") {
		t.Fatalf("missing config should report vite.config.ts, got %s", got)
	}
	writeProjectionFile(t, filepath.Join(root, "vite.config.ts"), "export default {}")
	writeProjectionFile(t, filepath.Join(root, "vitest.config.ts"), "export default {}")
	if got := EffectiveConfigPath(root, "vitest run --coverage"); got != filepath.Join(root, "vitest.config.ts") {
		t.Fatalf("vitest.config wins over vite.config, got %s", got)
	}
	for _, script := range []string{"vitest run --config vite.config.ts --coverage", "vitest run --config=vite.config.ts --coverage", "vitest run -c vite.config.ts --coverage"} {
		if got := EffectiveConfigPath(root, script); got != filepath.Join(root, "vite.config.ts") {
			t.Fatalf("explicit config in %q must win, got %s", script, got)
		}
	}
}

func writeProjectionFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func findReactViteRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		if _, err := os.Stat(filepath.Join(dir, "packages", "react-component-library", "tooling", "scenario-vite-config.mjs")); err == nil {
			return dir
		}
		dir = filepath.Dir(dir)
	}
	t.Fatal("repository-owned scenario Vite helper not found")
	return ""
}
