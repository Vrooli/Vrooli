package setup

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	platform "github.com/vrooli/platform-go"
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
	if err := pruneLocalCLIStages(build, now, 1, false, nil); err != nil {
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

func TestAStageGoesAtOnceWhenItsBuildIsGone(t *testing.T) {
	build := t.TempDir()
	stage := func(name string) string {
		t.Helper()
		path := filepath.Join(build, ".local-cli-"+name)
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	running, gone, starting := stage("1"), stage("2"), stage("3")
	for _, path := range []string{running, gone, starting} {
		release, err := platform.AcquireFileLock(filepath.Join(path, localCLIStageOwner))
		if err != nil {
			t.Fatal(err)
		}
		if path == running {
			defer release()
		} else {
			release()
		}
	}
	past := time.Now().Add(-2 * localCLIStageStaleAfter)
	for _, path := range []string{running, gone} {
		if err := os.Chtimes(filepath.Join(path, localCLIStageOwner), past, past); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chtimes(running, past, past); err != nil { // slow, and still at work
		t.Fatal(err)
	}
	if err := removeStaleLocalCLIStages(build, time.Now()); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{running: true, gone: false, starting: true} {
		if _, err := os.Stat(path); (err == nil) != want {
			t.Errorf("%s is there: %v, want %v", filepath.Base(path), err == nil, want)
		}
	}
}
