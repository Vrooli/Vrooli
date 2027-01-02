//go:build !windows

package operatorstate

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/testenv"
)

// `sudo vrooli setup` has root's HOME. It must read and keep the choices of the
// person who started it, not look for some in /root.
func TestUnderSudoTheChoicesAreThePersons(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	testenv.AsSudoUser(t, "ada")
	t.Setenv("HOME", root)
	for _, key := range []string{"VROOLI_HOME", "VROOLI_STORAGE_ROOT", "VROOLI_STATE_ROOT"} {
		t.Setenv(key, "")
	}
	origRoot, origRead := hostreqkit.RunningAsRootFn, hostreqkit.ReadFileFn
	t.Cleanup(func() { hostreqkit.RunningAsRootFn, hostreqkit.ReadFileFn = origRoot, origRead })
	hostreqkit.RunningAsRootFn = func() bool { return true }
	hostreqkit.ReadFileFn = func(string) ([]byte, error) {
		return []byte("ada:x:1000:1000::" + home + ":/bin/sh\n"), nil
	}
	path, err := New(Config{RepoRoot: t.TempDir()}).Path(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rel, err := filepath.Rel(home, path); err != nil || !filepath.IsLocal(rel) {
		t.Fatalf("choices are read from %s, want them beneath %s", path, home)
	}
}
