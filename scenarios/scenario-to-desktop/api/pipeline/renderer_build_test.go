package pipeline

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestGeneratedManifestUsesFreshRenderer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix package manager fixture")
	}
	root := t.TempDir()
	ui := filepath.Join(root, "ui")
	dist := filepath.Join(ui, "dist")
	if err := os.MkdirAll(dist, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	entry := filepath.Join(dist, "index.html")
	write(entry, "previous")
	write(filepath.Join(ui, "package.json"), `{"packageManager":"pnpm@10","scripts":{"build:desktop":"pnpm run build"}}`)
	pnpm := filepath.Join(root, "pnpm")
	write(pnpm, `#!/bin/sh
set -eu
[ "$*" = "run build:desktop" ]
[ -z "${VITE_TEST_VALUE:-}" ]
[ -z "${API_PORT:-}" ]
[ -z "${NODE_OPTIONS:-}" ]
[ "$npm_config_offline" = true ]
printf fresh > dist/index.html
`)
	t.Setenv("PATH", root)
	t.Setenv("VITE_TEST_VALUE", "private")
	t.Setenv("API_PORT", "12345")
	t.Setenv("NODE_OPTIONS", "not-an-option")
	exported := "fresh"
	calls := 0
	stage := NewBundleStage(WithManifestGenerator(manifestGeneratorFunc(func(_ context.Context, _ string, outputDir string) (string, error) {
		calls++
		if data, err := os.ReadFile(entry); err != nil || string(data) != "fresh" {
			t.Fatalf("generator saw %q, %v", data, err)
		}
		if err := os.MkdirAll(outputDir, 0o700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(outputDir, "bundle.json")
		write(path, fmt.Sprintf(`{"services":[{"type":"ui-bundle","assets":[{"path":"ui/dist/index.html","sha256":"%x"}]}]}`, sha256.Sum256([]byte(exported))))
		return path, nil
	})))
	result := newStageResult(StageBundle, stage.timeProvider)
	config := &PipelineConfig{ScenarioName: "studio", LocationMode: "staging"}
	out := t.TempDir()
	if _, err := stage.resolveManifest(t.Context(), result, config, root, "electron", out); err != nil || calls != 1 {
		t.Fatalf("renderer refresh failed: %v", err)
	}
	if !strings.Contains(strings.Join(result.Logs, "\n"), "sha256:") {
		t.Fatal("missing desktop entry identity")
	}
	exported = "older"
	if _, err := stage.resolveManifest(t.Context(), result, config, root, "electron", out); err == nil || calls != 2 {
		t.Fatal("an older export was accepted")
	}
	calls = 0
	write(pnpm, "#!/bin/sh\nexit 1\n")
	if _, err := stage.resolveManifest(t.Context(), result, config, root, "electron", out); err == nil || calls != 0 {
		t.Fatal("prepared a stale manifest after build failure")
	}
	config.BundleManifestPath = filepath.Join(out, "pinned.json")
	write(config.BundleManifestPath, "{}")
	if got, err := stage.resolveManifest(t.Context(), result, config, root, "electron", out); err != nil || got != config.BundleManifestPath || calls != 0 {
		t.Fatalf("explicit manifest must bypass rebuild: %v", err)
	}
	write(filepath.Join(ui, "package.json"), `{"scripts":{"build":"other"}}`)
	if digest, err := prepareDesktopRenderer(t.Context(), root); err != nil || digest != "" {
		t.Fatalf("unrelated UI affected: %s %v", digest, err)
	}
}
