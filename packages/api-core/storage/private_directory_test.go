package storage

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPrivateDirectoryRequiresSameAccountDirectory(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "scratch α", "owned")
	if err := EnsurePrivateDirectory(dir); err != nil {
		t.Fatal(err)
	}
	if err := EnsurePrivateDirectory(dir); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyPrivateDirectory(dir, info); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, dir+"-first"); err != nil {
		t.Fatal(err)
	}
	if err := EnsurePrivateDirectory(dir); err != nil {
		t.Fatal(err)
	}
	if err := VerifyPrivateDirectory(dir, info); err == nil {
		t.Fatal("accepted a replaced storage directory")
	}
	for _, bad := range []string{"", "local", dir + string(filepath.Separator) + "."} {
		if err := EnsurePrivateDirectory(bad); err == nil {
			t.Fatal("accepted noncanonical path")
		}
	}
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := EnsurePrivateDirectory(file); err == nil {
		t.Fatal("accepted file")
	}
}

func TestPrivateDirectoryRejectsChangedPermissionsAndAliases(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("covered by the native Windows ACL check")
	}
	dir := filepath.Join(t.TempDir(), "private")
	if err := EnsurePrivateDirectory(dir); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	link := dir + "-link"
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if err := EnsurePrivateDirectory(link); err == nil {
		t.Fatal("accepted redirected directory")
	}
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := VerifyPrivateDirectory(dir, info); err == nil {
		t.Fatal("accepted public directory")
	}
	if err := EnsurePrivateDirectory(dir); err == nil {
		t.Fatal("adopted directory with foreign access")
	}
	if after, err := os.Lstat(dir); err != nil || after.Mode().Perm() != 0755 {
		t.Fatal("changed permissions", err)
	}
}
