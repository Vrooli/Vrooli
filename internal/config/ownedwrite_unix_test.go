//go:build !windows

package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/testenv"
)

// TestReconcileHomeOwnershipSkipsNonRoot validates the CD-7 invariant that
// reconcile never reassigns entries owned by a non-root user. The test files are
// created by the (non-root) test process, so a reconcile targeting the current
// uid must touch nothing. This exercises the walk + skip logic without needing
// real root.
func TestReconcileHomeOwnershipSkipsNonRoot(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "state"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "state", "f.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	changed, err := reconcileHomeOwnership(home, os.Getuid(), os.Getgid())
	if err != nil {
		t.Fatalf("reconcileHomeOwnership: %v", err)
	}
	if changed != 0 {
		t.Fatalf("expected 0 reowned (no root-owned entries present), got %d", changed)
	}
}

// Setup runs with sudo. What it makes in the person's home belongs to the
// person, also outside Vrooli's own folder; what lies elsewhere stays root's.
func TestWhatSudoMakesInAPersonsHomeIsTheirs(t *testing.T) {
	home := t.TempDir()
	testenv.AsSudoUser(t, "ada")
	origRoot, origRead, origChown := hostreqkit.RunningAsRootFn, hostreqkit.ReadFileFn, lchown
	t.Cleanup(func() { hostreqkit.RunningAsRootFn, hostreqkit.ReadFileFn, lchown = origRoot, origRead, origChown })
	hostreqkit.RunningAsRootFn = func() bool { return true }
	hostreqkit.ReadFileFn = func(string) ([]byte, error) {
		return []byte("ada:x:1000:1000::" + home + ":/bin/sh\n"), nil
	}
	var given []os.FileInfo
	lchown = func(path string, uid, gid int) error {
		if uid != 1000 || gid != 1000 {
			t.Errorf("%s given to %d:%d", path, uid, gid)
		}
		info, err := os.Lstat(path)
		given = append(given, info)
		return err
	}

	inHome := []string{filepath.Join(home, ".vrooli", "opt"), filepath.Join(home, "vrooli", "data"), filepath.Join(home, ".config", "systemd")}
	elsewhere := filepath.Join(t.TempDir(), "etc", "vrooli")
	for _, dir := range append(slices.Clone(inHome), elsewhere) {
		if _, err := EnsureOwnedDirMode(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	profile := filepath.Join(home, ".profile")
	if err := WriteOwnedFileAtomic(profile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	wasGiven := func(path string) bool {
		info, err := os.Lstat(path)
		return err == nil && slices.ContainsFunc(given, func(g os.FileInfo) bool { return os.SameFile(g, info) })
	}
	for _, path := range append(inHome, profile) {
		if !wasGiven(path) {
			t.Errorf("%s still belongs to root", path)
		}
	}
	if wasGiven(elsewhere) {
		t.Errorf("%s is outside the home and was given away", elsewhere)
	}
}
