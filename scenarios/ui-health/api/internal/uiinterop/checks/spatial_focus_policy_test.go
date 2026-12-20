package checks

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"ui-health/internal/uiinterop"
)

func writeSpatialPolicyFixture(t *testing.T, root, relPath, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestActiveSpatialNavEntryRequiresPackageImportAndInvocation(t *testing.T) {
	cases := []struct {
		name string
		pkg  string
		main string
		want bool
	}{
		{
			name: "valid bridge call",
			pkg:  `{"dependencies":{"@vrooli/iframe-bridge":"file:../../../packages/iframe-bridge"}}`,
			main: `import { initSpatialNav } from "@vrooli/iframe-bridge/spatial"; initSpatialNav();`,
			want: true,
		},
		{
			name: "aliased bridge call",
			pkg:  `{"devDependencies":{"@vrooli/iframe-bridge":"file:../../../packages/iframe-bridge"}}`,
			main: `import { initSpatialNav as initNav } from '@vrooli/iframe-bridge'; initNav();`,
			want: true,
		},
		{
			name: "deferred bridge call",
			pkg:  `{"dependencies":{"@vrooli/iframe-bridge":"workspace:*"}}`,
			main: `void import('@vrooli/iframe-bridge/spatial').then(({ initSpatialNav }) => { initSpatialNav(); });`,
			want: true,
		},
		{
			name: "comment is not initialization",
			pkg:  `{"dependencies":{"@vrooli/iframe-bridge":"workspace:*"}}`,
			main: `import { initSpatialNav } from '@vrooli/iframe-bridge/spatial'; // initSpatialNav();`,
			want: false,
		},
		{
			name: "unrelated package import",
			pkg:  `{"dependencies":{"@vrooli/iframe-bridge":"workspace:*"}}`,
			main: `import { initSpatialNav } from './local'; initSpatialNav();`,
			want: false,
		},
		{
			name: "missing production package declaration",
			pkg:  `{"dependencies":{}}`,
			main: `import { initSpatialNav } from '@vrooli/iframe-bridge/spatial'; initSpatialNav();`,
			want: false,
		},
		{
			name: "string literal is not initialization",
			pkg:  `{"dependencies":{"@vrooli/iframe-bridge":"workspace:*"}}`,
			main: `import { initSpatialNav } from '@vrooli/iframe-bridge/spatial'; const note = "initSpatialNav()";`,
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeSpatialPolicyFixture(t, root, "ui/package.json", tc.pkg)
			writeSpatialPolicyFixture(t, root, "ui/src/main.tsx", tc.main)
			got, _ := activeSpatialNavEntry(root)
			if got != tc.want {
				t.Fatalf("activeSpatialNavEntry() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSharedFocusPolicyRequiresSpatialStyleInjection(t *testing.T) {
	for _, tc := range []struct {
		name string
		call string
		want bool
	}{
		{name: "default shared ring", call: "initSpatialNav();", want: true},
		{name: "ring explicitly disabled", call: "initSpatialNav({ injectDefaultFocusStyle: false });", want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeSpatialPolicyFixture(t, root, "ui/package.json", `{"dependencies":{"@vrooli/iframe-bridge":"workspace:*"}}`)
			writeSpatialPolicyFixture(t, root, "ui/src/main.tsx", `import { initSpatialNav } from '@vrooli/iframe-bridge/spatial'; `+tc.call)
			if got := activeSpatialFocusPolicy(root); got != tc.want {
				t.Fatalf("activeSpatialFocusPolicy() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSpatialNavRuleRejectsCommentedCall(t *testing.T) {
	root := t.TempDir()
	writeSpatialPolicyFixture(t, root, "ui/package.json", `{"dependencies":{"@vrooli/iframe-bridge":"workspace:*"}}`)
	writeSpatialPolicyFixture(t, root, "ui/src/main.tsx", `// initSpatialNav();
import { initSpatialNav } from '@vrooli/iframe-bridge/spatial';`)
	result := checkSpatialNavInit(uiinterop.CheckContext{ScenarioRoot: root})
	if result.Passed || len(result.Violations) != 1 {
		t.Fatalf("commented call should fail: %+v", result)
	}
}

func TestFocusRuleAcceptsSpatialBridgeButHonorsDisabledStyle(t *testing.T) {
	for _, tc := range []struct {
		name string
		call string
		pass bool
	}{
		{name: "default ring", call: "initSpatialNav();", pass: true},
		{name: "explicitly disabled ring", call: "initSpatialNav({ injectDefaultFocusStyle: false });", pass: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeSpatialPolicyFixture(t, root, "ui/package.json", `{"dependencies":{"@vrooli/iframe-bridge":"workspace:*"}}`)
			writeSpatialPolicyFixture(t, root, "ui/src/main.tsx", `import { initSpatialNav } from '@vrooli/iframe-bridge/spatial'; `+tc.call)
			writeSpatialPolicyFixture(t, root, "ui/src/components/Button.tsx", `export function Button() { return <button>Go</button>; }`)
			result := checkFocusVisibleStyles(uiinterop.CheckContext{ScenarioRoot: root, Sources: uiinterop.WalkUISource(root, "ui/src")})
			if result.Passed != tc.pass {
				t.Fatalf("focus policy Passed=%v, want %v: %+v", result.Passed, tc.pass, result)
			}
		})
	}
}

func TestDC9SpatialFocusFleetMigration(t *testing.T) {
	workingDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	repoRoot := findRepoRoot(workingDir)
	if repoRoot == "" {
		t.Fatal("could not resolve repository root")
	}
	scenariosRoot := filepath.Join(repoRoot, "scenarios")
	entries, err := os.ReadDir(scenariosRoot)
	if err != nil {
		t.Fatal(err)
	}
	var scenarios []string
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		uiRoot := filepath.Join(scenariosRoot, entry.Name(), "ui")
		if info, statErr := os.Stat(uiRoot); statErr == nil && info.IsDir() && uiDirectoryHasSource(uiRoot) {
			scenarios = append(scenarios, entry.Name())
		}
	}
	sort.Strings(scenarios)
	spatialFailures := make([]string, 0)
	focusFailures := make([]string, 0)
	optOuts := make([]string, 0)
	reactScenarios := 0
	for _, scenario := range scenarios {
		scenarioRoot := filepath.Join(scenariosRoot, scenario)
		stack := uiinterop.EnrichTechStack(scenarioRoot)
		isReact := false
		for _, tech := range stack {
			if tech == "React" {
				isReact = true
				break
			}
		}
		if !isReact {
			continue
		}
		reactScenarios++
		ctx := uiinterop.CheckContext{
			ScenarioRoot: scenarioRoot,
			ScenarioName: scenario,
			TechStack:    stack,
			Sources:      uiinterop.WalkUISource(scenarioRoot, "ui/src"),
		}
		spatial := checkSpatialNavInit(ctx)
		focus := checkFocusVisibleStyles(ctx)
		if !spatial.Passed && !spatial.Skipped {
			spatialFailures = append(spatialFailures, scenario)
		}
		if !focus.Passed && !focus.Skipped {
			focusFailures = append(focusFailures, scenario)
		}
		main, _, _, readErr := findMainEntry(scenarioRoot)
		if readErr == nil && hasSpatialNavOptOut(main) {
			optOuts = append(optOuts, scenario)
		}
	}
	t.Logf("source-level UI Health census: ui=%d react_ui=%d spatial_failures=%d focus_failures=%d opt_outs=%v", len(scenarios), reactScenarios, len(spatialFailures), len(focusFailures), optOuts)
	if len(spatialFailures) != 0 || len(focusFailures) != 0 {
		t.Fatalf("residual spatial failures=%v; focus failures=%v", spatialFailures, focusFailures)
	}
}

func uiDirectoryHasSource(uiRoot string) bool {
	for _, name := range []string{"manifest.json", "package.json", "index.html"} {
		if info, err := os.Stat(filepath.Join(uiRoot, name)); err == nil && !info.IsDir() {
			return true
		}
	}
	info, err := os.Stat(filepath.Join(uiRoot, "src"))
	return err == nil && info.IsDir()
}

func TestFocusPolicyRequiresRealImports(t *testing.T) {
	root := t.TempDir()
	writeSpatialPolicyFixture(t, root, "ui/package.json", `{"dependencies":{"@vrooli/iframe-bridge":"workspace:*"}}`)
	fake := `const guide = "import { initSpatialNav } from '@vrooli/iframe-bridge/spatial'"; initSpatialNav();`
	if active, _ := spatialNavCall(root, fake); active {
		t.Fatal("documentation text authorized an unrelated local call")
	}
	for _, tc := range []struct {
		source string
		want   bool
	}{
		{`const guide = "import { BaseStyles } from '@vrooli/react-component-library/BaseStyles/1'"; render(<BaseStyles/>);`, false},
		{`import { BaseStyles } from '@vrooli/react-component-library/BaseStyles/1'; const example = "<BaseStyles/>";`, false},
		{`const url = "https://例.com"; /* example */ import { BaseStyles as Global } from '@vrooli/react-component-library/BaseStyles/1'; render(<Global/>);`, true},
	} {
		if got := scenarioMountsRCLBaseStyles([]uiinterop.SourceFile{{RelPath: "ui/src/main.tsx", Content: tc.source}}); got != tc.want {
			t.Errorf("mount = %v, want %v for %s", got, tc.want, tc.source)
		}
	}
}
