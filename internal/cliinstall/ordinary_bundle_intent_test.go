package cliinstall

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/internal/buildinfo"
)

func TestBundleRetirementWaitsForDurableIntentRemoval(t *testing.T) {
	home := t.TempDir()
	path, bundle, err := buildinfo.PreparedBundlePaths(home)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bundle, 0700); err != nil {
		t.Fatal(err)
	}
	image := filepath.Join(bundle, "vrooli")
	for _, file := range []string{image, path} {
		if err := os.WriteFile(file, []byte("retained"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	failure := errors.New("directory sync failed")
	failSync := func(dir string) error {
		if dir != filepath.Dir(path) {
			t.Fatalf("syncing wrong directory %s", dir)
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("intent still visible: %v", err)
		}
		return failure
	}
	err = clearOrdinaryBundleIntentWith(home, failSync)
	if !errors.Is(err, failure) {
		t.Fatalf("lost sync error: %v", err)
	}
	if _, err := os.Stat(image); err != nil {
		t.Fatalf("recovery lost on failed sync: %v", err)
	}
	// A new installer sees the unlink, even though a crash could undo it.
	if _, err := retainOrdinaryBundle(home, t.TempDir(), nil, buildinfo.PreparedBundleIntent{}, failSync); !errors.Is(err, failure) {
		t.Fatalf("new transaction bypassed retirement barrier: %v", err)
	}
	if got, err := os.ReadFile(image); err != nil || string(got) != "retained" {
		t.Fatalf("recovery replaced before sync: %q %v", got, err)
	}
	if err := clearOrdinaryBundleIntent(home); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bundle); !os.IsNotExist(err) {
		t.Fatalf("retained bundle after retry: %v", err)
	}
}
