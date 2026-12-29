package securestore

import (
	"errors"
	"os/user"
	"strings"
	"testing"
)

func TestATestCannotReachThePersonsKeys(t *testing.T) {
	account, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	// As a test that forgot everything would find it: the real home, and each
	// way to choose a store.
	t.Setenv("HOME", account.HomeDir)
	t.Setenv("USERPROFILE", account.HomeDir)
	t.Setenv("VROOLI_HOME", "")
	for _, backend := range []string{"", BackendNative, BackendEncryptedFile} {
		t.Setenv(BackendOverrideEnv, backend)
		store := Default()
		_, readErr := store.Get("vrooli/test", "guard")
		for did, err := range map[string]error{
			"read":   readErr,
			"write":  store.Put("vrooli/test", "guard", "x"),
			"delete": store.Delete("vrooli/test", "guard"),
		} {
			if !errors.Is(err, ErrAbsent) || !strings.Contains(err.Error(), "give it a stand-in store") {
				t.Errorf("backend %q, %s: %v", backend, did, err)
			}
		}
	}
	if DiagnoseNativeWritable().Writable {
		t.Error("the desktop's key store was written to")
	}
}

func TestATestWithItsOwnHomeHasItsOwnStore(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("VROOLI_HOME", "")
	if path, err := homeStorePath(); err != nil || !strings.HasPrefix(path, home) {
		t.Errorf("path %q, %v", path, err)
	}
}
