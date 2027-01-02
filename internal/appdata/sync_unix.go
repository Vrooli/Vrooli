//go:build !windows

package appdata

import (
	"errors"
	"os"
	"syscall"
)

// SyncDir puts the names in a folder on the disk itself.
func SyncDir(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

// sameDisk reports whether two folders are in one file system. Without an
// answer it says yes: then a rename says it.
func sameDisk(a, b string) bool {
	one, errOne := os.Stat(a)
	two, errTwo := os.Stat(b)
	if errOne != nil || errTwo != nil {
		return true
	}
	left, okLeft := one.Sys().(*syscall.Stat_t)
	right, okRight := two.Sys().(*syscall.Stat_t)
	return !okLeft || !okRight || left.Dev == right.Dev
}

// mayRead and mayChange ask whether this user has the right to. Changing a
// folder is adding, renaming and deleting in it, and also moving it elsewhere.
func mayRead(path string) error   { return allowed(path, 4) }
func mayChange(path string) error { return allowed(path, 2|1) }

func allowed(path string, what uint32) error {
	if err := syscall.Access(path, what); err != nil && !errors.Is(err, syscall.ENOENT) {
		return &os.PathError{Op: "access", Path: path, Err: err}
	}
	return nil
}

// otherDisk reports whether a rename failed because it led to another disk.
func otherDisk(err error) bool { return errors.Is(err, syscall.EXDEV) }
