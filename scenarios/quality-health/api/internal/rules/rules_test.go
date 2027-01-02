package rules_test

import (
	"os"
	"path/filepath"
	"testing"

	"quality-health/internal/autofix"
	"quality-health/internal/rules"
	"quality-health/internal/surfaces"

	"github.com/stretchr/testify/require"
)

func TestRegistryDeclaresFixClassEvaluatorAndFixers(t *testing.T) {
	// [REQ:QH-FIX-001]
	seen := map[string]bool{}
	for _, rule := range rules.Registry() {
		require.NotEmpty(t, rule.ID)
		require.False(t, seen[rule.ID], "duplicate rule id %s", rule.ID)
		seen[rule.ID] = true
		require.NotEmpty(t, rule.Title, rule.ID)
		require.NotEmpty(t, rule.Category, rule.ID)
		require.NotEmpty(t, rule.Severity, rule.ID)
		require.NotEmpty(t, rule.ContractID, rule.ID)
		require.NotEmpty(t, rule.FixClass, rule.ID)
		require.NotNil(t, rule.Evaluate, rule.ID)

		switch rule.FixClass {
		case rules.FixClassAutofix:
			root, path := defaultFindingPath(t, rule.ID)
			require.True(t, autofix.CanFix(root, rule.ID, path), rule.ID)
		case rules.FixClassDetectionOnly:
			require.NotEmpty(t, rule.FixReason, rule.ID)
			require.False(t, autofix.CanFix(t.TempDir(), rule.ID, ""), rule.ID)
		default:
			t.Fatalf("unknown fix class %q for %s", rule.FixClass, rule.ID)
		}
	}
}

func TestRegistryDerivesSurfaceAndScenarioApplicability(t *testing.T) {
	// [REQ:QH-FIX-001]
	ts := rules.SurfaceRules(surfaces.Surface{ID: "worker", Kind: "worker", Language: "typescript"})
	require.Equal(t, []string{
		rules.RuleTSConfigStrict,
		rules.RuleESLintSafetyRules,
		rules.RuleTSDangerousPatterns,
		rules.RuleESLintTypedConfig,
		rules.RuleTypecheckPlannerCoverage,
		rules.RuleUILazyChunkRecovery,
	}, ids(ts))

	js := rules.SurfaceRules(surfaces.Surface{ID: "web", Kind: "ui", Language: "javascript"})
	require.Equal(t, ids(ts), ids(js))

	goRules := rules.SurfaceRules(surfaces.Surface{ID: "worker", Kind: "worker", Language: "go"})
	require.Equal(t, []string{
		rules.RuleGoModPresent,
		rules.RuleGoLintConfigPresent,
		rules.RuleGoLintRequiredLinters,
		rules.RuleGoDangerousPatterns,
		rules.RuleScenarioPrivilegeBoundary,
		rules.RuleScenarioInteractiveBoundary,
	}, ids(goRules))

	scenarioRules := rules.ScenarioRules()
	require.Equal(t, []string{rules.RuleTestingConfigStrict, rules.RuleMakefileQualityGates, rules.RuleShellSyntaxLint}, ids(scenarioRules))
}

func TestDangerousPatternsUsesCodeAndCommentSyntax(t *testing.T) {
	rule, ok := rules.ByID(rules.RuleTSDangerousPatterns)
	require.True(t, ok)
	evaluate := func(source string) []rules.Finding {
		root := t.TempDir()
		write(t, filepath.Join(root, "src", "sample.ts"), source)
		return rule.Evaluate(rules.EvalContext{Surface: surfaces.Surface{
			ID: "ui", Kind: "ui", Language: "typescript", RootPath: root,
		}})
	}

	t.Run("detects unsafe casts, non-null assertions, and bare suppressions", func(t *testing.T) {
		findings := evaluate(`
import { source as importedSource } from "./source";
const unsafe = importedSource as any;
const broad = unsafe as string;
const required = maybeValue!.name;
// @ts-ignore
void unsafe;
// @ts-expect-error this suppression has a reason
void unsafe;
`)
		require.Len(t, findings, 1)
		require.Contains(t, findings[0].Evidence, "as any=1")
		require.Contains(t, findings[0].Evidence, "type assertions=2")
		require.Contains(t, findings[0].Evidence, "bare TS suppressions=1")
		require.Contains(t, findings[0].Evidence, "non-null assertions=1")
	})

	t.Run("ignores comments, strings, import/export aliases, and as const", func(t *testing.T) {
		findings := evaluate(`
// Example prose: value as any, value as a string, and item!.
import { source as importedSource } from "./source";
export { importedSource as publicSource };
const message = "value as any and @ts-ignore";
const queryKey = ["recipes", importedSource] as const;
const safe = importedSource;
`)
		require.Empty(t, findings)
	})

	t.Run("ignores mapped-type key remapping but preserves value assertions", func(t *testing.T) {
		mappedType := `type StripSentinels<T> = {
  [K in keyof T as K extends "secret" ? never : K]: StripSentinels<T[K]>;
};
`
		require.Empty(t, evaluate(mappedType))

		findings := evaluate(mappedType + "const value = input as string;\n")
		require.Len(t, findings, 1)
		require.Contains(t, findings[0].Evidence, "type assertions=1")
	})
}

func TestDangerousPatternsIgnoresTypeScriptSyntaxInJavaScriptJSX(t *testing.T) {
	rule, ok := rules.ByID(rules.RuleTSDangerousPatterns)
	require.True(t, ok)
	root := t.TempDir()
	write(t, filepath.Join(root, "src", "sample.jsx"), `export function Help() {
  return <p>Save one JSON object as <strong>arguments.json</strong>. Treat responses as untrusted.</p>;
}`)
	findings := rule.Evaluate(rules.EvalContext{Surface: surfaces.Surface{
		ID: "ui", Kind: "ui", Language: "javascript", RootPath: root,
	}})
	require.Empty(t, findings)

	write(t, filepath.Join(root, "src", "sample.jsx"), `// @ts-ignore
export function Help() { return <p>Safe text</p>; }`)
	findings = rule.Evaluate(rules.EvalContext{Surface: surfaces.Surface{
		ID: "ui", Kind: "ui", Language: "javascript", RootPath: root,
	}})
	require.Len(t, findings, 1)
	require.Contains(t, findings[0].Evidence, "bare TS suppressions=1")
}

func TestFlatESLintConfigCommentStrippingPreservesJavaScriptStrings(t *testing.T) {
	config := `// SAFETY-CRITICAL RULES - DO NOT REMOVE, DISABLE, OR WEAKEN
import tseslint from 'typescript-eslint';
export default [{
  files: ['src/**/*.{ts,tsx,js,jsx}'],
  extends: [tseslint.configs.strictTypeChecked],
  languageOptions: { parserOptions: { projectService: true } },
  settings: { "import/resolver": { typescript: true } },
  rules: {
    // CRITICAL: hooks must remain safe.
    "react-hooks/rules-of-hooks": "error",
    // CRITICAL: unsafe imports destabilize modules.
    "import/no-cycle": "error",
    // CRITICAL: assertions conceal runtime failures.
    "@typescript-eslint/no-non-null-assertion": "error",
    "@typescript-eslint/no-explicit-any": "error",
    // CRITICAL: unsafe value flow must remain visible.
    "@typescript-eslint/no-unsafe-member-access": "warn",
    "@typescript-eslint/no-unsafe-call": "warn",
    "@typescript-eslint/no-unsafe-argument": "warn",
    "@typescript-eslint/no-unsafe-assignment": "warn",
    "@typescript-eslint/no-unsafe-return": "warn"
  }
}];`

	stripped := rules.StripJSONCComments(config)
	require.Contains(t, stripped, "src/**/*.{ts,tsx,js,jsx}")
	require.Contains(t, stripped, "strictTypeChecked")
	require.Contains(t, stripped, "parserOptions")
	require.Contains(t, stripped, "projectService")
	require.Contains(t, stripped, `"import/no-cycle"`)

	root := t.TempDir()
	write(t, filepath.Join(root, "eslint.config.js"), config)
	surface := surfaces.Surface{ID: "ui", Kind: "ui", Language: "typescript", RootPath: root}
	for _, id := range []string{rules.RuleESLintSafetyRules, rules.RuleESLintTypedConfig} {
		contract, ok := rules.ByID(id)
		require.True(t, ok)
		require.Empty(t, contract.Evaluate(rules.EvalContext{Surface: surface}), id)
	}
}

func ids(ruleList []rules.Rule) []string {
	out := make([]string, 0, len(ruleList))
	for _, rule := range ruleList {
		out = append(out, rule.ID)
	}
	return out
}

func defaultFindingPath(t *testing.T, ruleID string) (string, string) {
	t.Helper()
	root := t.TempDir()
	switch ruleID {
	case rules.RuleTSConfigStrict:
		path := filepath.Join(root, "tsconfig.json")
		write(t, path, `{"compilerOptions":{}}`)
		return root, path
	case rules.RuleESLintSafetyRules, rules.RuleESLintTypedConfig:
		path := filepath.Join(root, "eslint.config.js")
		write(t, path, `export default { rules: {} }`)
		return root, path
	case rules.RuleTypecheckPlannerCoverage:
		path := filepath.Join(root, "package.json")
		write(t, path, `{"scripts":{"build":"vite build"}}`)
		return root, path
	case rules.RuleTestingConfigStrict:
		write(t, filepath.Join(root, "ui", "package.json"), `{"scripts":{"build":"vite build"}}`)
		path := filepath.Join(root, ".vrooli", "testing.json")
		write(t, path, `{}`)
		return root, path
	case rules.RuleGoModPresent:
		write(t, filepath.Join(root, "api", "main.go"), "package main\nfunc main(){}\n")
		return root, filepath.Join(root, "api", "go.mod")
	case rules.RuleGoLintConfigPresent, rules.RuleGoLintRequiredLinters:
		write(t, filepath.Join(root, "api", "main.go"), "package main\nfunc main(){}\n")
		path := filepath.Join(root, "api", ".golangci.yml")
		write(t, path, "linters:\n  enable:\n    - govet\n")
		return root, path
	case rules.RuleScenarioInteractiveBoundary:
		path := filepath.Join(root, "main.go")
		write(t, path, "package main\nimport \"os\"\nfunc main() { os.Open(\"/dev/tty\") }\n")
		return root, path
	case rules.RuleMakefileQualityGates:
		write(t, filepath.Join(root, "ui", "package.json"), `{"scripts":{"build":"vite build"}}`)
		path := filepath.Join(root, "Makefile")
		write(t, path, "lint-ui:\n\t@echo TODO\n")
		return root, path
	default:
		return root, ""
	}
}

func TestLazyChunkRecoveryRule(t *testing.T) {
	rule, ok := rules.ByID(rules.RuleUILazyChunkRecovery)
	require.True(t, ok)
	evaluate := func(root string) []rules.Finding {
		return rule.Evaluate(rules.EvalContext{Surface: surfaces.Surface{ID: "ui", Kind: "ui", Language: "typescript", RootPath: root}})
	}
	appTsx := "import { lazy } from \"react\";\nconst Page = lazy(() => import(\"./Page\"));\n"

	t.Run("flags a Vite UI that code-splits without a guard", func(t *testing.T) {
		root := t.TempDir()
		write(t, filepath.Join(root, "vite.config.ts"), "export default {}\n")
		write(t, filepath.Join(root, "src", "App.tsx"), appTsx)

		findings := evaluate(root)
		require.Len(t, findings, 1)
		require.Equal(t, rules.RuleUILazyChunkRecovery, findings[0].RuleID)
		require.Contains(t, findings[0].Evidence, "App.tsx")
	})

	t.Run("passes once the reload guard is installed", func(t *testing.T) {
		root := t.TempDir()
		write(t, filepath.Join(root, "vite.config.ts"), "export default {}\n")
		write(t, filepath.Join(root, "src", "App.tsx"), appTsx)
		write(t, filepath.Join(root, "src", "main.tsx"), "import { installChunkReloadGuard } from \"@vrooli/api-base\";\ninstallChunkReloadGuard();\n")

		require.Empty(t, evaluate(root))
	})

	t.Run("accepts a direct vite:preloadError handler", func(t *testing.T) {
		root := t.TempDir()
		write(t, filepath.Join(root, "vite.config.ts"), "export default {}\n")
		write(t, filepath.Join(root, "src", "App.tsx"), appTsx)
		write(t, filepath.Join(root, "src", "main.tsx"), "window.addEventListener(\"vite:preloadError\", () => window.location.reload());\n")

		require.Empty(t, evaluate(root))
	})

	t.Run("ignores surfaces without lazy imports, test-only lazy, or non-Vite builds", func(t *testing.T) {
		noLazy := t.TempDir()
		write(t, filepath.Join(noLazy, "vite.config.ts"), "export default {}\n")
		write(t, filepath.Join(noLazy, "src", "App.tsx"), "export const App = () => null;\n")
		require.Empty(t, evaluate(noLazy))

		testOnly := t.TempDir()
		write(t, filepath.Join(testOnly, "vite.config.ts"), "export default {}\n")
		write(t, filepath.Join(testOnly, "src", "App.test.tsx"), appTsx)
		require.Empty(t, evaluate(testOnly))

		noVite := t.TempDir()
		write(t, filepath.Join(noVite, "src", "App.tsx"), appTsx)
		require.Empty(t, evaluate(noVite))
	})
}

func write(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

// TestMakefileQualityGatesHonorSharedInclude pins that a scenario inheriting
// its quality targets from the shared mk/scenario.mk include satisfies the
// rule and needs no autofix, so the rule never pushes a scenario to copy the
// shared bodies back into its own Makefile.
func TestMakefileQualityGatesHonorSharedInclude(t *testing.T) {
	repo := t.TempDir()
	write(t, filepath.Join(repo, "mk", "toolchain.mk"), "toolchain-floor:\n\t@true\n")
	write(t, filepath.Join(repo, "mk", "scenario.mk"), "include $(dir $(lastword $(MAKEFILE_LIST)))toolchain.mk\n"+
		"ifeq ($(filter fmt-ui,$(SCENARIO_CUSTOM_TARGETS)),)\nfmt-ui:\n\tcd ui && pnpm run lint:fix\nendif\n"+
		"lint-ui:\n\tcd ui && pnpm run lint && pnpm run type-check\n"+
		"fmt-go:\n\tcd api && gofumpt -w .\n"+
		"lint-go:\n\tcd api && golangci-lint run ./...\n")
	scenario := filepath.Join(repo, "scenarios", "demo")
	write(t, filepath.Join(scenario, "ui", "package.json"), `{"scripts":{"build":"vite build"}}`)
	write(t, filepath.Join(scenario, "api", "go.mod"), "module demo\n")
	makefile := filepath.Join(scenario, "Makefile")
	write(t, makefile, "SCENARIO_CUSTOM_TARGETS += fmt-ui\n-include ../../mk/scenario.mk\n-include ../../mk/absent.mk\n\nfmt-ui:\n\tcd ui && pnpm run format && pnpm run lint:fix\n")

	targets, err := rules.ResolveMakefileTargets(makefile)
	require.NoError(t, err)
	require.Contains(t, targets["lint-go"], "golangci-lint", "inherited recipe resolved through the include")
	require.Contains(t, targets, "toolchain-floor", "nested include resolved through the make dir idiom")
	require.Contains(t, targets["fmt-ui"], "pnpm run format", "the scenario's own custom body wins over the shared one")

	rule, ok := rules.ByID(rules.RuleMakefileQualityGates)
	require.True(t, ok)
	inventory := surfaces.Inventory{RootPath: scenario, Surfaces: []surfaces.Surface{
		{ID: "ui", Language: "typescript", RootPath: filepath.Join(scenario, "ui")},
		{ID: "api", Language: "go", RootPath: filepath.Join(scenario, "api")},
	}}
	require.Empty(t, rule.Evaluate(rules.EvalContext{Inventory: inventory}))

	candidates, err := autofix.Preview(scenario, []string{rules.RuleMakefileQualityGates})
	require.NoError(t, err)
	require.Empty(t, candidates, "autofix must not copy inherited targets into the scenario Makefile")
}
