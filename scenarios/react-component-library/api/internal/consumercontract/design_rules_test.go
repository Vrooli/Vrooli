package consumercontract

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNoRawHexIgnoresTokenFilesAndNativeColorValues(t *testing.T) {
	ctx := CheckContext{Sources: []SourceFile{
		{RelPath: "ui/src/components/BrandColor.tsx", Content: `<input type="color" value="#0f172a" />`},
		{RelPath: "ui/src/theme/tokens.css", Content: `:root { --surface-app: #ffffff; }`},
		{RelPath: "ui/src/styles.css", Content: `:root { --accent-brand: #315c48; }`},
	}}
	if result := checkNoRawHex(ctx); !result.Passed {
		t.Fatalf("exempt source result = %+v, want pass", result)
	}
	ctx.Sources[0].Content += ` <div style={{ color: "#0f172a" }} />`
	result := checkNoRawHex(ctx)
	if result.Passed || len(result.Violations) != 1 || !strings.Contains(result.Violations[0].Description, "#0f172a") {
		t.Fatalf("inline color result = %+v, want one violation", result)
	}
}

func TestDesignTokenBypassUsesDeclaredDesignStyle(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".vrooli", "service.json"), []byte(`{"generation":{"design":{"id":"kit","adapter":"react-vite-tailwind"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := CheckContext{ScenarioRoot: root, Sources: []SourceFile{{RelPath: "ui/src/Card.tsx", Content: `<div className="rounded-lg border-slate-700 bg-slate-950 text-slate-100" />`}}}
	result := checkDesignTokenBypass(ctx)
	if result.Passed || result.Skipped || len(result.Violations) != 1 {
		t.Fatalf("systematic bypass result = %+v, want one violation", result)
	}
	ctx.Sources[0].Content = `<div className="rounded-panel border-app-border bg-app-surface text-app-foreground" />`
	if result := checkDesignTokenBypass(ctx); !result.Passed || result.Skipped {
		t.Fatalf("token-native result = %+v, want pass", result)
	}
}

func TestDesignTokenBypassChecksVendoredRequiredTokens(t *testing.T) {
	root := t.TempDir()
	scenarioRoot := filepath.Join(root, "scenarios", "fixture")
	componentDir := filepath.Join(root, "scenarios", "react-component-library", "library", "components", "markdown-renderer")
	if err := os.MkdirAll(componentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(scenarioRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.work"), []byte("go 1.24.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(componentDir, "component.json"), []byte(`{"libraryId":"rcl:markdown-renderer","requiredTokens":["--color-surface-muted","--color-border"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := CheckContext{ScenarioRoot: scenarioRoot, Sources: []SourceFile{
		{RelPath: "ui/src/components/Markdown.tsx", Content: "// @vrooliComponentSource rcl:markdown-renderer\nexport const Markdown = () => null;"},
		{RelPath: "ui/src/styles.css", Content: ":root { --color-surface-muted: #111; }"},
	}}
	result := checkDesignTokenBypass(ctx)
	if result.Passed || result.Skipped || len(result.Violations) != 1 || !strings.Contains(result.Violations[0].Description, "--color-border") {
		t.Fatalf("missing-token result = %+v, want missing token violation", result)
	}
}

func TestStatusBadgeRequiresAStatusLabel(t *testing.T) {
	available := map[string]governedComponent{"status": {Name: "StatusBadge"}}
	for _, tc := range []struct {
		name, source string
		want         int
	}{
		{"group color swatches", `<button className="rounded-full" /><span className="h-5 w-5 rounded-full border" />`, 0},
		{"jump list", `<span className="animate-pulse rounded-full" /><button className="rounded-full px-3">Next</button>`, 0},
		{"avatar and governed badge", `<img className="rounded-full" /><StatusBadge className="rounded-full">Pending</StatusBadge>`, 0},
		{"shape alone", `<span className="rounded-full">AB</span><span className="rounded-full">3</span>`, 0},
		{"real status labels", `<span className="rounded-full bg-green-500">Active status</span><span className="rounded-full bg-red-500">Failed status</span>`, 2},
		{"dynamic labels", `<span className={cn("rounded-full", tint)}>{job.status}</span><div className="rounded-full">{statusLabel}</div>`, 2},
	} {
		if got := rawPrimitiveCounts(tc.source, available)["status"]; got != tc.want {
			t.Errorf("%s: got %d status badges, want %d", tc.name, got, tc.want)
		}
	}
}
