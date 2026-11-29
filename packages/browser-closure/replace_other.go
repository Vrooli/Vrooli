//go:build !linux

package browserclosure

import (
	"fmt"
	"os"
	"path/filepath"
)

func replaceDirectory(stage, destination, backup string) error {
	if info, err := os.Lstat(destination); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("offline install destination must be a real directory")
		}
		if err = os.Rename(destination, backup); err != nil {
			return err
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
	parent := filepath.Dir(left)
	tmp, err := os.MkdirTemp(parent, ".browser-closure-swap-")
	if err != nil {
		return err
	}
	if err = os.Remove(tmp); err != nil {
		return err
	}
	if err = os.Rename(left, tmp); err != nil {
		return err
	}
	if err = os.Rename(right, left); err != nil {
		_ = os.Rename(tmp, left)
		return err
	}
	if err = os.Rename(tmp, right); err != nil {
		_ = os.Rename(left, right)
		_ = os.Rename(tmp, left)
		return fmt.Errorf("restore after browser closure swap failure: %w", err)
	}
	return nil
}
