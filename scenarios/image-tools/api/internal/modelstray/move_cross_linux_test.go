//go:build linux

package modelstray

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"image-tools/internal/disktest"
)

func TestMoveTreeAcrossActualFilesystemsKeepsSource(t *testing.T) {
	sourceRoot, err := os.MkdirTemp("/dev/shm", "image-tools-stray-test-")
	if err != nil {
		t.Skipf("shared-memory filesystem unavailable: %v", err)
	}
	defer os.RemoveAll(sourceRoot)
	src := filepath.Join(sourceRoot, "source")
	if err := os.Mkdir(src, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "weights"), []byte("small verified payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "destination")
	if err := renameNoReplace(src, dst); err == nil {
		t.Skip("temporary paths are on the same filesystem")
	} else if !isCrossDevice(err) {
		t.Fatalf("unexpected rename error: %v", err)
	}
	ledger := &disktest.Ledger{}
	copied, err := moveTree(context.Background(), src, dst, ledger)
	if err != nil || !copied {
		t.Fatalf("copied=%t err=%v", copied, err)
	}
	if err := verifyTreeSubset(context.Background(), src, dst); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(src, "weights")); err != nil {
		t.Fatalf("source was removed: %v", err)
	}
}
