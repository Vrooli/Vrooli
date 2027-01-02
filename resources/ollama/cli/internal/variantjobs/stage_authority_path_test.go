package variantjobs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHashNoFollowRejectsSymlinkedParentAndFinalFile(t *testing.T) {
	root := t.TempDir()
	targetDir := filepath.Join(root, "target")
	if err := os.Mkdir(targetDir, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(targetDir, "artifact")
	if err := os.WriteFile(target, []byte("pinned"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(root, "linked")
	if err := os.Symlink(targetDir, linkDir); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, _, err := hashNoFollow(filepath.Join(linkDir, "artifact")); err == nil {
		t.Fatal("accepted file reached through a symlinked parent")
	}
	linkFile := filepath.Join(root, "linked-file")
	if err := os.Symlink(target, linkFile); err != nil {
		t.Fatal(err)
	}
	if _, _, err := hashNoFollow(linkFile); err == nil {
		t.Fatal("accepted a symlink as the pinned file")
	}
}
