//go:build windows

package engine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/storage/privatepath"
)

func TestRunnerPublicationBindsCurrentUserOwnerInFreshHome(t *testing.T) {
	store := runnerTestAccount(t)
	if _, err := os.Stat(store); !os.IsNotExist(err) {
		t.Fatalf("fresh account home already exists: %v", err)
	}
	image := fixtureImage(t, "release")
	info := admitImage(t, image, "release")
	for _, path := range []string{
		filepath.Join(image.dir, info.Name()),
		filepath.Join(image.dir, ".runner.lock"),
	} {
		if err := (privatepath.Policy{}).VerifyWindowsPath(path); err != nil {
			t.Fatalf("runner path %q is not owned and accessible by the active account: %v", filepath.Base(path), err)
		}
	}
}

func TestRunnerCreationDoesNotReplaceExistingPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".runner.partial")
	if err := os.WriteFile(path, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	if f, err := createRunnerFile(path); err == nil {
		_ = f.Close()
		t.Fatal("replaced an existing runner path")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "existing" {
		t.Fatalf("existing runner path changed: %q, %v", data, err)
	}
}
