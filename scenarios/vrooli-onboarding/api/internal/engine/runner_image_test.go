package engine

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/config"
)

func runnerTestAccount(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	store := filepath.Join(root, "private profile")
	t.Setenv("VROOLI_ROOT", root)
	t.Setenv("VROOLI_STORAGE_ROOT", store)
	t.Setenv("BUNDLE_ROOT", "")
	return store
}

func fixtureImage(t *testing.T, contents string) *runnerImage {
	t.Helper()
	path := filepath.Join(t.TempDir(), "component")
	if err := os.WriteFile(path, []byte(contents), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	image, err := newRunnerImage(f)
	if err != nil {
		t.Fatal(err)
	}
	return image
}

func admitImage(t *testing.T, image *runnerImage, contents string) os.FileInfo {
	t.Helper()
	var info os.FileInfo
	err := image.withExecutable(context.Background(), func(f *os.File) error {
		data, err := io.ReadAll(f)
		if err != nil {
			return err
		}
		if string(data) != contents {
			t.Fatalf("admitted %q, want %q", data, contents)
		}
		info, err = f.Stat()
		return err
	})
	if err != nil || info == nil {
		t.Fatalf("runner admission failed: %v", err)
	}
	return info
}

func refuseImage(t *testing.T, image *runnerImage) {
	t.Helper()
	if err := image.withExecutable(context.Background(), func(*os.File) error {
		t.Fatal("started a runner from unsafe state")
		return nil
	}); err == nil {
		t.Fatal("accepted unsafe runner state")
	}
}

func TestPrivateRunnerRepairsContentAndAbandonedWrites(t *testing.T) {
	runnerTestAccount(t)
	image := fixtureImage(t, "version-one")
	original := admitImage(t, image, "version-one")
	path := filepath.Join(image.dir, original.Name())
	partial := filepath.Join(image.dir, ".runner.partial")
	if err := os.WriteFile(partial, []byte("part"), 0o700); err != nil {
		t.Fatal(err)
	}
	if after := admitImage(t, image, "version-one"); !os.SameFile(original, after) {
		t.Fatal("an abandoned copy displaced an intact image")
	}
	if _, err := os.Stat(partial); !os.IsNotExist(err) {
		t.Fatalf("stale staging path remains: %v", err)
	}
	if err := os.WriteFile(path, []byte("version-two"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, original.ModTime(), original.ModTime()); err != nil {
		t.Fatal(err)
	}
	if after := admitImage(t, image, "version-one"); os.SameFile(original, after) {
		t.Fatal("same-size corruption with preserved mtime was not replaced atomically")
	}
	if err := os.Truncate(path, 1); err != nil {
		t.Fatal(err)
	}
	admitImage(t, image, "version-one")
}

func TestPrivateRunnerRefusesSourceDriftAndChangedAccount(t *testing.T) {
	store := runnerTestAccount(t)
	image := fixtureImage(t, "version-one")
	t.Setenv("VROOLI_STORAGE_ROOT", filepath.Join(t.TempDir(), "other"))
	refuseImage(t, image)
	t.Setenv("VROOLI_STORAGE_ROOT", store)
	if err := os.WriteFile(image.source.Name(), []byte("version-two"), 0o700); err != nil {
		t.Fatal(err)
	}
	refuseImage(t, image)
	for _, file := range []string{".runner.partial", runnerFileName(image.digest)} {
		if _, err := os.Stat(filepath.Join(image.dir, file)); !os.IsNotExist(err) {
			t.Fatalf("published a changed source at %q: %v", file, err)
		}
	}
	if err := os.Rename(image.dir, image.dir+".moved"); err != nil {
		t.Fatal(err)
	}
	next := fixtureImage(t, "version-one")
	admitImage(t, next, "version-one")
	refuseImage(t, image)
}

func TestPrivateRunnerCoalescesSimultaneousStarts(t *testing.T) {
	runnerTestAccount(t)
	a, b := fixtureImage(t, "release"), fixtureImage(t, "release")
	lock := filepath.Join(a.dir, ".runner.lock")
	release, err := config.AcquirePrivateFileLock(context.Background(), lock, config.PrivatePathPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	err = a.withExecutable(ctx, nil)
	release()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("busy runner publication ignored deadline: %v", err)
	}
	var group sync.WaitGroup
	results := make(chan os.FileInfo, 6)
	for _, image := range []*runnerImage{a, b, a, b, a, b} {
		group.Add(1)
		go func(image *runnerImage) {
			defer group.Done()
			err := image.withExecutable(context.Background(), func(f *os.File) error {
				info, err := f.Stat()
				if err == nil {
					results <- info
				}
				return err
			})
			if err != nil {
				t.Errorf("concurrent admission: %v", err)
			}
		}(image)
	}
	group.Wait()
	close(results)
	if len(results) != cap(results) {
		t.Fatalf("admitted %d concurrent starts, want %d", len(results), cap(results))
	}
	first := <-results
	for current := range results {
		if !os.SameFile(first, current) {
			t.Fatal("concurrent starts replaced each other's executable")
		}
	}
}

func TestPrivateRunnerUpgradeWhilePriorImageInUse(t *testing.T) {
	runnerTestAccount(t)
	old, next := fixtureImage(t, "release-A"), fixtureImage(t, "release-B")
	first := admitImage(t, old, "release-A")
	path := filepath.Join(old.dir, first.Name())
	live, err := openRunnerFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	newFile := admitImage(t, next, "release-B")
	if first.Name() == newFile.Name() {
		t.Fatal("update used the prior executable's name")
	}
	if runtime.GOOS == "windows" {
		if info, err := os.Stat(path); err != nil || !os.SameFile(first, info) {
			t.Fatalf("replaced locked Windows image: %v", err)
		}
	}
	if data, err := io.ReadAll(live); err != nil || string(data) != "release-A" {
		t.Fatalf("changed the running version: %q, %v", data, err)
	}
	if err := live.Close(); err != nil {
		t.Fatal(err)
	}
	if err := next.withExecutable(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("obsolete, unpinned image not retired: %v", err)
	}
	// A serving older API may still admit work. Its open source must rebuild
	// the right version without relying on a mutable component pathname.
	admitImage(t, old, "release-A")
}

func TestPrivateRunnerRejectsUnsafeJournalNames(t *testing.T) {
	runnerTestAccount(t)
	for _, id := range []string{"", ".", "../outside", "a/b", "a\\b", "a:alternate", "a.b"} {
		if err := Run(context.Background(), id); err == nil {
			t.Errorf("Run accepted unsafe id %q", id)
		}
		if err := Spawn(context.Background(), id); err == nil {
			t.Errorf("Spawn accepted unsafe id %q", id)
		}
		if _, err := applyRunnerLockPath(id); err == nil {
			t.Errorf("lock path accepted unsafe id %q", id)
		}
	}
}

func TestApplyRunnerFailedRetryPreservesClaimAndProgress(t *testing.T) {
	for _, state := range []string{"claimed", "started", "applying", "completed", "no runner"} {
		t.Run(state, func(t *testing.T) {
			runnerTestAccount(t)
			prev := Spawn
			t.Cleanup(func() { Spawn = prev })
			Spawn = func(context.Context, string) error { return syscall.ENOSPC }
			stale := applyRun{ID: "apply-failed-retry", Target: localTarget, Status: applyRunPending, Items: []applyItemResult{{applyItem: applyItem{ID: "one"}, Outcome: applyItemPending}}}
			current := stale
			switch state {
			case "claimed":
				release, acquired, err := tryClaimApplyRunner(current.ID)
				if err != nil || !acquired {
					t.Fatalf("claim: %v", err)
				}
				t.Cleanup(release)
			case "started":
				current.RunnerPID = 42
			case "applying", "completed":
				current.Status = applyRunApplying
				if state == "completed" {
					current.Status = applyRunApplied
				}
				current.Items = []applyItemResult{{applyItem: applyItem{ID: "one"}, Outcome: applyItemApplied}}
			}
			if err := persistApplyRun(current); err != nil {
				t.Fatal(err)
			}
			result, launchErr := launchApplyRun(context.Background(), stale)
			saved, err := loadPersistedApplyRun(current.ID)
			if err != nil {
				t.Fatal(err)
			}
			if state == "no runner" {
				if !errors.Is(launchErr, syscall.ENOSPC) || saved.Status != applyRunFailed || len(saved.Blockers) != 1 || !strings.Contains(saved.Blockers[0].Remediation, "space") {
					t.Fatalf("unclaimed failure status=%q error=%v blockers=%v", saved.Status, launchErr, saved.Blockers)
				}
				return
			}
			if launchErr != nil || result.Status != current.Status || saved.Status != current.Status || saved.Items[0].Outcome != current.Items[0].Outcome || saved.Error != "" {
				t.Fatalf("retry lost %s: got status=%q stored=%q item=%q error=%v", state, result.Status, saved.Status, saved.Items[0].Outcome, launchErr)
			}
		})
	}
}
