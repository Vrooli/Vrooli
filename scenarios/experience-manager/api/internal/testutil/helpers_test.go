package testutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRepoRootFindsVrooliRoot(t *testing.T) {
	root := RepoRoot(t)
	if _, err := os.Stat(filepath.Join(root, "VISION.md")); err != nil {
		t.Fatalf("RepoRoot() = %q without VISION.md: %v", root, err)
	}
}
