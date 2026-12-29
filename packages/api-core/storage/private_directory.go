package storage

import (
	"errors"
	"os"
	"path/filepath"
)

// EnsurePrivateDirectory creates storage for a single user's data. A
// pre-existing directory with broader access is refused without rewriting
// its permissions, moving it or opening any of its contents.
func EnsurePrivateDirectory(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errors.New("private storage requires a canonical absolute directory")
	}
	if err := createPrivateDirectory(path); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	return VerifyPrivateDirectory(path, info)
}

// VerifyPrivateDirectory checks both access and object identity. Keep the
// original FileInfo when an open directory is later reused by pathname.
func VerifyPrivateDirectory(path string, original os.FileInfo) error {
	if original == nil || !original.IsDir() || original.Mode()&os.ModeSymlink != 0 || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errors.New("expected an absolute private storage directory")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || !os.SameFile(original, info) {
		return errors.Join(errors.New("private storage directory identity changed"), err)
	}
	return checkDirectoryAccess(path, info)
}
