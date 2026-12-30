package hostreqkit

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestRecoveredToolPathPreservesExplicitSDKBeforeSystemDefaults(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("system fallback paths are Unix-only")
	}
	home, selected, fallback := t.TempDir(), t.TempDir(), t.TempDir()
	managed := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(managed, 0o700); err != nil {
		t.Fatal(err)
	}
	candidates := []string{fallback, managed, selected, fallback}
	got := addUserToolDirectories(home, selected, candidates)
	if want := []string{managed, selected, fallback}; !slices.Equal(filepath.SplitList(got), want) {
		t.Fatalf("tool path = %q, want %q", got, want)
	}
	if again := addUserToolDirectories(home, got, candidates); again != got {
		t.Fatalf("repeated recovery changed path from %q to %q", got, again)
	}
}
