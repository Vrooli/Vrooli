package setup

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLocalCLIBacklog(t *testing.T) {
	root := t.TempDir()
	build := filepath.Join(root, ".vrooli", "build")
	now := time.Now()
	for suffix, age := range map[string]time.Duration{"1": 3 * time.Hour, "2": 3 * time.Hour, "3": time.Minute, "notes": 3 * time.Hour} {
		path := filepath.Join(build, ".local-cli-"+suffix)
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	if err := removeStaleLocalCLIStages(build, now); err != nil {
		t.Fatal(err)
	}
	var removed []string
	if err := SweepLocalCLIStages(root, func(p string) { removed = append(removed, filepath.Base(p)) }); err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0] != ".local-cli-2" {
		t.Fatalf("unexpected separate sweep: %v", removed)
	}
	for _, suffix := range []string{"3", "notes"} {
		if _, err := os.Stat(filepath.Join(build, ".local-cli-"+suffix)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLocalCLISweepKeepsLinksAndOlderLauncherGracePeriod(t *testing.T) {
	root := t.TempDir()
	build := filepath.Join(root, ".vrooli", "build")
	grace := filepath.Join(build, ".local-cli-500")
	if err := os.MkdirAll(grace, 0700); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-60 * time.Minute)
	if err := os.Chtimes(grace, at, at); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(build, ".local-cli-600")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Skip(err)
	}
	if err := SweepLocalCLIStages(root, func(p string) { t.Fatalf("unexpected removal: %s", p) }); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{link, grace} {
		if _, err := os.Lstat(p); err != nil {
			t.Fatal(err)
		}
	}
	another := t.TempDir()
	if err := os.Symlink(filepath.Join(root, ".vrooli"), filepath.Join(another, ".vrooli")); err != nil {
		t.Fatal(err)
	}
	if err := SweepLocalCLIStages(another, nil); err == nil {
		t.Fatal("followed redirected scratch root")
	}
}
