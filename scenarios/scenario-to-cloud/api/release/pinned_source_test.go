package release

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolvePinnedModuleDirRejectsTraversalAndEscapingSymlinks(t *testing.T) {
	repo := t.TempDir()
	clone := t.TempDir()
	outside := t.TempDir()
	if _, err := resolvePinnedModuleDir(repo, clone, filepath.Join(repo, "..", "outside")); err == nil {
		t.Fatal("accepted native CLI module directory outside repository")
	}
	if err := os.Symlink(outside, filepath.Join(clone, "module")); err != nil {
		t.Fatal(err)
	}
	if _, err := resolvePinnedModuleDir(repo, clone, filepath.Join(repo, "module")); err == nil {
		t.Fatal("accepted native CLI module symlink outside pinned checkout")
	}
}

func TestPinnedStagingProfileOnlyWhenManifestAbsent(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "scenarios", "example")
	if err := os.MkdirAll(filepath.Join(dir, "api"), 0700); err != nil {
		t.Fatal(err)
	}
	staging := `{"schema_version":"vrooli.deployment-profile/v1","id":"example/staging","scenario":"example","environment":"staging","cloud_manifest_template":{"scenario":{"id":"example"},"environment":"staging"}}`
	if err := os.WriteFile(filepath.Join(dir, "api", "staging_profile.json"), []byte(staging), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := pinnedManifest(root, "example")
	if err != nil || got.Environment != "staging" {
		t.Fatalf("pinned profile: %+v, %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cloud-manifest.json"), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := pinnedManifest(root, "example"); err == nil {
		t.Fatal("malformed primary manifest accepted")
	}
}
