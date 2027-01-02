//go:build !windows

package config

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"

	platform "github.com/vrooli/platform-go"
)

func verifyNativePrivateLockParent(path string) error {
	parent := filepath.Dir(path)
	info, err := os.Lstat(parent)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return errors.New("private lock parent is an alias or non-directory")
	}
	if info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return errors.New("private lock parent has special mode bits")
	}
	if info.Mode().Perm()&0o077 != 0 {
		return errors.New("private lock parent has group or other permissions")
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st == nil || st.Uid != uint32(os.Geteuid()) {
		return errors.New("private lock parent is not owned by the current account")
	}
	current, err := os.Lstat(parent)
	if err != nil || !os.SameFile(info, current) {
		return errors.Join(errors.New("private lock parent identity changed during validation"), err)
	}
	return nil
}

// Older lock writers requested 0644, subject to umask. Tighten only an
// empty lock owned by this user inside a private directory. The old and new
// writers must continue to contend for the very same inode.
func narrowNativePrivateLock(file *os.File, path string) error {
	if err := platform.VerifyLockFile(file, path); err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if err := verifyNativePrivateLockInode(info); err != nil {
		return err
	}
	perm := info.Mode().Perm()
	if info.Size() != 0 || perm&0o600 != 0o600 || perm&^0o644 != 0 {
		return errors.New("invalid private lock contents or permissions")
	}
	if perm == 0o600 {
		return nil
	}
	if err := file.Chmod(0o600); err != nil {
		return err
	}
	after, err := file.Stat()
	if err != nil {
		return err
	}
	if after.Mode().Perm() != 0o600 || after.Size() != 0 {
		return errors.New("private lock changed while restricting permissions")
	}
	if err := verifyNativePrivateLockInode(after); err != nil {
		return err
	}
	return platform.VerifyLockFile(file, path)
}

func verifyNativePrivateLockInode(info os.FileInfo) error {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st == nil || !info.Mode().IsRegular() || st.Nlink != 1 {
		return errors.New("private lock must be a regular single-link file")
	}
	if info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return errors.New("private lock has special mode bits")
	}
	if st.Uid != uint32(os.Geteuid()) {
		return errors.New("private lock is not owned by the current account")
	}
	return nil
}
