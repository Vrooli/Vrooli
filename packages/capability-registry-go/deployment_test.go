package capabilityregistry

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDesktopCatalogBindsInstalledOwner(t *testing.T) {
	dir := t.TempDir()
	create := func(d string) string {
		root := filepath.Join(d, ".vrooli")
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, "service.json")
		if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	// An unrelated checkout must never be consulted by a bundled process.
	t.Chdir(dir)
	create(dir)
	t.Setenv("VROOLI_RUNTIME_RELEASE_ID", "")
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	catalog := filepath.Join(dir, "catalog")
	t.Setenv("VROOLI_RESOURCE_ROOT", catalog)
	path := create(filepath.Join(catalog, "scenarios", "device-control"))
	for _, owner := range []string{"", "missing", ".", "..", "../device-control", "a/b", `a\b`} {
		t.Setenv("VROOLI_SCENARIO", owner)
		if got, err := FindServiceManifest(); err == nil {
			t.Fatalf("unavailable %q returned %s", owner, got)
		}
	}
	t.Setenv("VROOLI_SCENARIO", "device-control")
	if got, err := FindServiceManifest(); err != nil || got != path {
		t.Fatalf("%v %v", got, err)
	}
	t.Setenv("VROOLI_RESOURCE_ROOT", "catalog")
	if _, err := FindServiceManifest(); err == nil {
		t.Fatal("accepted a relative catalog")
	}
}
