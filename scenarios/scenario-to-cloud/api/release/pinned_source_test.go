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

// A pinned build must build the native control plane from the pinned module
// root. The default module directory used to be <repo>/cmd/vrooli, which is not
// a module: the build ran 'go build ./cmd/vrooli' inside cmd/vrooli and failed
// with "directory not found", so the only revision-pinned build path could not
// produce a release at all.
func TestResolvePinnedModuleDirDefaultsToTheModuleRoot(t *testing.T) {
	repo, clone := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "cmd", "vrooli"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(clone, "cmd", "vrooli"), 0o700); err != nil {
		t.Fatal(err)
	}
	got, err := resolvePinnedModuleDir(repo, clone, "")
	if err != nil {
		t.Fatalf("default pinned module dir: %v", err)
	}
	want, err := filepath.EvalSymlinks(clone)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("default pinned module dir = %q, want the pinned checkout root %q so package ./cmd/vrooli resolves", got, want)
	}
	configured, err := resolvePinnedModuleDir(repo, clone, "cmd/vrooli")
	if err != nil {
		t.Fatalf("configured pinned module dir: %v", err)
	}
	if configured != filepath.Join(want, "cmd", "vrooli") {
		t.Fatalf("configured pinned module dir = %q, want the checkout's cmd/vrooli", configured)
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
