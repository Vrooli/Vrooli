package phasecacheidentity

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/freshness-go/treedigest"
)

func TestGoModuleInputRootsIncludeLocalReplaceSources(t *testing.T) {
	repoRoot := t.TempDir()
	apiDir := filepath.Join(repoRoot, "scenarios", "demo", "api")
	sharedDir := filepath.Join(repoRoot, "packages", "shared")
	write := func(path, contents string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(apiDir, "go.mod"), "module example.test/demo/api\n\ngo 1.26.0\n\nrequire example.test/shared v0.0.0\n\nreplace example.test/shared => ../../../packages/shared\n")
	write(filepath.Join(apiDir, "main.go"), "package api\nimport _ \"example.test/shared\"\n")
	write(filepath.Join(sharedDir, "go.mod"), "module example.test/shared\n\ngo 1.26.0\n")
	sharedSource := filepath.Join(sharedDir, "source.go")
	write(sharedSource, "package shared\nconst Value = 1\n")

	manifestIdentity := func() string {
		t.Helper()
		dependencies, err := goModuleInputRoots(repoRoot, apiDir, "api", nil)
		if err != nil {
			t.Fatal(err)
		}
		manifest, err := treedigest.BuildInputManifestContext(context.Background(), treedigest.ManifestRequest{
			Primary:      treedigest.RootSpec{Name: "target", Path: apiDir, Selections: []treedigest.InputSelection{{Glob: "**"}}},
			Dependencies: dependencies,
		})
		if err != nil {
			t.Fatal(err)
		}
		return manifest.Identity
	}
	before := manifestIdentity()
	write(sharedSource, "package shared\nconst Value = 2\n")
	after := manifestIdentity()
	if before == after {
		t.Fatal("local replace source edit did not change the Go module input identity")
	}
}
