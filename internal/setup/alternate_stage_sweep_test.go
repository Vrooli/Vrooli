package setup

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLocalCLISweepAlternateSlots(t *testing.T) {
	root := t.TempDir()
	build := filepath.Join(root, ".vrooli", "build")
	stage := func(base string) string {
		dir := filepath.Join(base, ".local-cli-123")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-4 * time.Hour)
		if err := os.Chtimes(dir, old, old); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	slot := filepath.Join(build, ".cli-env-0")
	remove := stage(slot)
	keep := []string{stage(filepath.Join(build, ".cli-env-")), stage(filepath.Join(build, ".cli-env-dev")), stage(filepath.Join(slot, "nested"))}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(build, ".cli-env-2")); err == nil {
		keep = append(keep, stage(outside))
	}
	executable := filepath.Join(slot, "vrooli")
	if err := os.WriteFile(executable, []byte("test"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := SweepLocalCLIStages(root, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(remove); !os.IsNotExist(err) {
		t.Fatalf("stale stage remains: %v", err)
	}
	for _, path := range append(keep, executable) {
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
	}
}
