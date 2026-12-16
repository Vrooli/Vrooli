package dependencyhealth

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	healthv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-dependency-analyzer/v1/dependency_health"
)

func TestNodeDependencyDriftFixture(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{"dependencies":{"vite":"^7.0.0"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "pnpm-lock.yaml"), []byte("lockfileVersion: '9.0'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := nodeDependencyDrift(&healthv1.DependencyHealthSurface{RootPath: root, PackageManager: "pnpm"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("minimal lock drift = %v", got)
	}
	if err := os.WriteFile(filepath.Join(root, "pnpm-lock.yaml"), []byte("lockfileVersion: '9.0'\nspecifiers:\n  vite: ^6.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err = nodeDependencyDrift(&healthv1.DependencyHealthSurface{RootPath: root, PackageManager: "pnpm"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "vite" {
		t.Fatalf("drift = %v, want vite", got)
	}
}

func TestNodeDependencyDriftDetectsLocalFileRuntimeGraphChanges(t *testing.T) {
	root := t.TempDir()
	shared := filepath.Join(root, "..", "shared")
	if err := os.MkdirAll(filepath.Clean(shared), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{"dependencies":{"@vrooli/shared":"file:../shared"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Clean(shared), "package.json"), []byte(`{"name":"@vrooli/shared","dependencies":{"compression":"^1.8.0"},"peerDependencies":{"express":"^4.18.0"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	lock := `lockfileVersion: '9.0'
importers:
  .:
    dependencies:
      '@vrooli/shared':
        specifier: file:../shared
        version: file:../shared
snapshots:
  '@vrooli/shared@file:../shared': {}
`
	if err := os.WriteFile(filepath.Join(root, "pnpm-lock.yaml"), []byte(lock), 0o644); err != nil {
		t.Fatal(err)
	}
	surface := &healthv1.DependencyHealthSurface{RootPath: root, PackageManager: "pnpm"}
	got, err := nodeDependencyDrift(surface)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "@vrooli/shared" {
		t.Fatalf("local runtime graph drift = %v, want @vrooli/shared", got)
	}

	lock = strings.Replace(lock, "        version: file:../shared\nsnapshots:\n  '@vrooli/shared@file:../shared': {}", "        version: file:../shared\nsnapshots:\n  '@vrooli/shared@file:../shared':\n    dependencies:\n      compression: 1.8.2\n      express: 4.22.3", 1)
	if err := os.WriteFile(filepath.Join(root, "pnpm-lock.yaml"), []byte(lock), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err = nodeDependencyDrift(surface)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("current local runtime graph drift = %v, want none", got)
	}
}
