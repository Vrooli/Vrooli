package consumercontract

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestComponentKitAffinityRejectsPrivateTokenWithoutNativeAffinity(t *testing.T) {
	root := t.TempDir()
	writeKitMetadata(t, root, "vrooli-command-display", `["display-glow"]`)
	scenarioRoot := filepath.Join(root, "scenarios", "fixture")
	componentDir := filepath.Join(root, "scenarios", "react-component-library", "library", "components", "Button")
	if err := os.MkdirAll(componentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(scenarioRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.work"), []byte("go 1.25.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := `{"libraryId":"react-component-library:Card","designStyles":[{"styleId":"vrooli-default","affinity":"native"},{"styleId":"vrooli-command-display","affinity":"compatible"}]}`
	if err := os.WriteFile(filepath.Join(componentDir, "component.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	uiSourceDir := filepath.Join(scenarioRoot, "ui", "src", "components")
	if err := os.MkdirAll(uiSourceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uiSourceDir, "Card.tsx"), []byte("// @vrooliComponentSource react-component-library:Card\nexport const Card = () => <div className=\"display-glow\" />;"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := CheckContext{ScenarioRoot: scenarioRoot}
	result := checkComponentKitAffinity(ctx)
	if result.Passed || result.Skipped || len(result.Violations) != 1 {
		t.Fatalf("result = %+v, want one affinity violation", result)
	}
	if !strings.Contains(result.Violations[0].Description, "vrooli-command-display") {
		t.Fatalf("description = %q, want kit id", result.Violations[0].Description)
	}
}

func TestKitPrivateTokenPatternsComeFromRegistryMetadata(t *testing.T) {
	root := t.TempDir()
	metadataPath := filepath.Join(root, "templates", "design", "fixture-kit", "metadata.json")
	if err := os.MkdirAll(filepath.Dir(metadataPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(metadataPath, []byte(`{"id":"fixture-kit","privateTokens":["fixture-token"],"privateTokenPrefixes":["fixture-"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	patterns, err := loadKitPrivateTokenPatterns(root)
	if err != nil {
		t.Fatal(err)
	}
	pattern := patterns["fixture-kit"]
	if pattern == nil || !pattern.MatchString("fixture-surface") || !pattern.MatchString("fixture-token") {
		t.Fatalf("registry pattern = %v, want exact and prefix matches", pattern)
	}
}

func TestComponentKitAffinityAcceptsNativePrivateToken(t *testing.T) {
	root := t.TempDir()
	writeKitMetadata(t, root, "vrooli-command-display", `["display-glow"]`)
	scenarioRoot := filepath.Join(root, "scenarios", "fixture")
	componentDir := filepath.Join(root, "scenarios", "react-component-library", "library", "components", "Button")
	if err := os.MkdirAll(componentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(scenarioRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.work"), []byte("go 1.25.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := `{"libraryId":"react-component-library:Button","designStyles":[{"styleId":"vrooli-command-display","affinity":"native"}]}`
	if err := os.WriteFile(filepath.Join(componentDir, "component.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	uiSourceDir := filepath.Join(scenarioRoot, "ui", "src", "components")
	if err := os.MkdirAll(uiSourceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uiSourceDir, "Button.tsx"), []byte("// @vrooliComponentSource react-component-library:Button\nexport const Button = () => <button className=\"display-glow\" />;"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := CheckContext{ScenarioRoot: scenarioRoot}
	result := checkComponentKitAffinity(ctx)
	if !result.Passed || result.Skipped || len(result.Violations) != 0 {
		t.Fatalf("result = %+v, want pass", result)
	}
}

func TestComponentKitAffinityRejectsDefaultSidebarWithoutNativeAffinity(t *testing.T) {
	root := t.TempDir()
	writeKitMetadata(t, root, "vrooli-default", `["w-sidebar","font-sans"]`)
	scenarioRoot := filepath.Join(root, "scenarios", "fixture")
	componentDir := filepath.Join(root, "scenarios", "react-component-library", "library", "components", "Button")
	if err := os.MkdirAll(componentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(scenarioRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.work"), []byte("go 1.25.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := `{"libraryId":"react-component-library:Button","designStyles":[{"styleId":"vrooli-default","affinity":"compatible"}]}`
	if err := os.WriteFile(filepath.Join(componentDir, "component.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	uiSourceDir := filepath.Join(scenarioRoot, "ui", "src", "components")
	if err := os.MkdirAll(uiSourceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uiSourceDir, "Button.tsx"), []byte("// @vrooliComponentSource react-component-library:Button\nexport const Button = () => <button className=\"w-sidebar font-sans\" />;"), 0o644); err != nil {
		t.Fatal(err)
	}
	result := checkComponentKitAffinity(CheckContext{ScenarioRoot: scenarioRoot})
	if result.Passed || result.Skipped || len(result.Violations) == 0 {
		t.Fatalf("result = %+v, want at least one default-kit affinity violation", result)
	}
	named := false
	for _, violation := range result.Violations {
		named = named || strings.Contains(violation.Description, "does not declare native affinity for vrooli-default")
	}
	if !named {
		t.Fatalf("violations = %+v, want one naming the default kit", result.Violations)
	}
}

func writeKitMetadata(t *testing.T, root, id, tokens string) {
	t.Helper()
	path := filepath.Join(root, "templates", "design", id, "metadata.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"id":"`+id+`","privateTokens":`+tokens+`}`), 0o644); err != nil {
		t.Fatal(err)
	}
}
