//go:build linux

package browserclosure

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

func replaceDirectory(stage, destination, backup string) error {
	if info, err := os.Lstat(destination); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("offline install destination must be a real directory")
		}
		// RENAME_EXCHANGE atomically makes the new generation visible and leaves
		// the previous generation at the staging name. Retain that tree so the
		// owner can verify and explicitly roll it back later.
		if err = unix.Renameat2(unix.AT_FDCWD, stage, unix.AT_FDCWD, destination, unix.RENAME_EXCHANGE); err == nil {
			if err = os.Rename(stage, backup); err != nil {
				_ = unix.Renameat2(unix.AT_FDCWD, stage, unix.AT_FDCWD, destination, unix.RENAME_EXCHANGE)
				return fmt.Errorf("offline closure rollback generation could not be retained: %w", err)
			}
			return nil
		}
		if err = os.Rename(destination, backup); err != nil {
			return fmt.Errorf("atomic directory exchange unavailable and rollback staging failed: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(stage, destination); err != nil {
		if _, oldErr := os.Lstat(backup); oldErr == nil {
			_ = os.Rename(backup, destination)
		}
		return err
	}
	return nil
}

func swapDirectories(left, right string) error {
	return unix.Renameat2(unix.AT_FDCWD, left, unix.AT_FDCWD, right, unix.RENAME_EXCHANGE)
}
