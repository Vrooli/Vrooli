//go:build linux

package buildinfo

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLocalCLIPublicationCopies(t *testing.T) {
	now := time.Now()
	base := filepath.Join(t.TempDir(), ".vrooli", "build")
	for _, slot := range []string{"", ".cli-env-2"} {
		dir := filepath.Join(base, slot)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		put := func(name, body string, age time.Duration) string {
			path := filepath.Join(dir, name)
			if err := os.WriteFile(path, []byte(body), 0700); err != nil {
				t.Fatal(err)
			}
			at := now.Add(-age)
			if err := os.Chtimes(path, at, at); err != nil {
				t.Fatal(err)
			}
			return path
		}
		const elf = "\x7fELFpartial"
		const old = 8 * time.Hour
		dest := put("vrooli", elf, old)
		stale := put(".vrooli-owned-111", elf, old)
		keep := []string{dest, put(".vrooli-owned-222", elf, time.Minute), put(".vrooli-owned-notes", elf, old), put(".vrooli-owned-333", "receipt", old), put(".vrooli-bundle-backup", elf, old)}
		if path := filepath.Join(dir, ".vrooli-owned-444"); os.Symlink(dest, path) == nil {
			keep = append(keep, path)
		}
		if path := filepath.Join(dir, ".vrooli-owned-555"); os.Link(keep[4], path) == nil {
			keep = append(keep, path)
		}
		sweep := func(want int) {
			t.Helper()
			n := 0
			if err := SweepLocalCLIPublicationCopies(dir, now, func(p string) {
				if p != stale {
					t.Fatalf("unexpected removal %s", p)
				}
				n++
			}); err != nil || n != want {
				t.Fatalf("removed %d want %d: %v", n, want, err)
			}
		}
		unlock, err := acquireBundlePublicationLock(context.Background(), dest)
		if err != nil {
			t.Fatal(err)
		}
		sweep(0)
		unlock()
		journal := put(".vrooli-bundle-a.journal", "pending", old)
		sweep(0)
		if err := os.Remove(journal); err != nil {
			t.Fatal(err)
		}
		sweep(1)
		sweep(0)
		for _, p := range keep {
			if _, err := os.Lstat(p); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestLocalCLIPublicationCopiesKeepNonBuildRoots(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	for _, name := range []string{"install", ".vrooli/build/.cli-env-dev", ".vrooli/build/reviewed", ".vrooli/build/.cli-env-1/other"} {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		for _, file := range []string{"vrooli", ".vrooli-owned-123"} {
			path := filepath.Join(dir, file)
			if err := os.WriteFile(path, []byte("\x7fELFcopy"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, now, now.Add(-24*time.Hour)); err != nil {
				t.Fatal(err)
			}
		}
		if err := SweepLocalCLIPublicationCopies(dir, now, func(path string) { t.Fatalf("removed %s outside a build slot", path) }); err != nil {
			t.Fatal(err)
		}
	}
}
