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
