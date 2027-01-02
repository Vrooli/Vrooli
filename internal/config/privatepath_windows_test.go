//go:build windows

package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsPrivateTempAndLockBindExplicitOwnerAtCreation(t *testing.T) {
	root := filepath.Join(t.TempDir(), "fresh", "private")
	if err := EnsurePrivateDirectory(root, PrivatePathPolicy{}); err != nil {
		t.Fatal(err)
	}
	temporary, err := createNativePrivateTemp(root, PrivatePathPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	info, err := temporary.File.Stat()
	if err != nil {
		temporary.Cleanup()
		t.Fatal(err)
	}
	if err := VerifyPrivatePath(temporary.Name, info, PrivatePathPolicy{}); err != nil {
		temporary.Cleanup()
		t.Fatalf("private temporary was not created with explicit owner and protected DACL: %v", err)
	}
	temporary.Cleanup()

	lockPath := filepath.Join(root, "record.lock")
	lockFile, closeLock, err := openNativePrivateLock(lockPath, PrivatePathPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	lockInfo, err := lockFile.Stat()
	if err != nil {
		closeLock()
		t.Fatal(err)
	}
	if err := VerifyPrivatePath(lockPath, lockInfo, PrivatePathPolicy{}); err != nil {
		closeLock()
		t.Fatalf("private lock was not created with explicit owner and protected DACL: %v", err)
	}
	closeLock()
	if _, err := os.Lstat(filepath.Join(root, "record.json")); !os.IsNotExist(err) {
		t.Fatal("unexpected publication artifact", err)
	}
}
