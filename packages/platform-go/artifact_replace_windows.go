//go:build windows

package platform

import (
	"os"

	"golang.org/x/sys/windows"
)

func atomicReplace(staged, target string) error {
	info, err := os.Lstat(staged)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return replaceDirectory(staged, target)
	}
	// Heartbeats, access limits and task definitions must never disappear
	// between two renames. A sharing violation leaves the prior file intact.
	from, err := windows.UTF16PtrFromString(staged)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	if err := windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH); err != nil {
		return &os.LinkError{Op: "replace", Old: staged, New: target, Err: err}
	}
	return nil
}
