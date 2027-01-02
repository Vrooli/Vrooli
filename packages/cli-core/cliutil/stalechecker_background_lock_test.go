package cliutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRefreshLaunchLockIsCrossPlatformAndReleases(t *testing.T) {
	path := filepath.Join(t.TempDir(), "refresh.lock")
	first, acquired, err := acquireRefreshLock(path)
	if err != nil || !acquired {
		t.Fatalf("first acquire = (%v, %v), want acquired", acquired, err)
	}
	runRefreshLockHelper(t, path, "contended")
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	runRefreshLockHelper(t, path, "acquired")
}

func TestRefreshLaunchLockProcessHelper(t *testing.T) {
	mode := os.Getenv("VROOLI_TEST_REFRESH_LOCK_MODE")
	if mode == "" {
		return
	}
	lock, acquired, err := acquireRefreshLock(os.Getenv("VROOLI_TEST_REFRESH_LOCK_PATH"))
	if mode == "contended" {
		if err != nil || acquired {
			t.Fatalf("child acquire = (%v, %v), want contended", acquired, err)
		}
		return
	}
	if mode != "acquired" || err != nil || !acquired {
		t.Fatalf("child acquire = (%v, %v), want acquired", acquired, err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
}

func runRefreshLockHelper(t *testing.T, path, mode string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestRefreshLaunchLockProcessHelper$")
	cmd.Env = append(os.Environ(),
		"VROOLI_TEST_REFRESH_LOCK_MODE="+mode,
		"VROOLI_TEST_REFRESH_LOCK_PATH="+path,
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("refresh lock child (%s) failed: %v: %s", mode, err, strings.TrimSpace(string(output)))
	}
}
