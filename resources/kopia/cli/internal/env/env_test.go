package env

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	storage "github.com/vrooli/vrooli/internal/kopiastorage"
)

func TestHostStoragePolicyAppliesToRelocatedConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg"))
	t.Setenv("KOPIA_CONFIG_DIR", filepath.Join(home, "custom"))
	t.Setenv("KOPIA_CACHE_DIR", filepath.Join(home, "requested-cache"))

	root := filepath.Join(home, ".config", "vrooli", "resources", resourceSlug)
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(home, "external", "cache")
	manifest, err := json.Marshal(storage.Policy{FilesystemUUID: "host-volume", CacheRoot: cache})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, storage.PolicyFilename), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	runtime := Load()
	if runtime.StoragePolicy.FilesystemUUID != "host-volume" || runtime.CacheRoot != cache {
		t.Fatalf("host policy did not apply: %+v", runtime)
	}
	if runtime.ConfigRoot != filepath.Join(home, "custom") {
		t.Fatalf("config relocation failed: %+v", runtime)
	}
}
