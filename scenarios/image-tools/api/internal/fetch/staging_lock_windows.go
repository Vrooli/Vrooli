//go:build windows

package fetch

import (
	"errors"
	"os"

	corestorage "github.com/vrooli/api-core/storage"
	"golang.org/x/sys/windows"
)

func tryStageFileLock(stage string, create bool) (func(), bool, error) {
	path, err := stageLockPath(stage, create)
	if err != nil {
		return nil, false, err
	}
	flags := os.O_RDWR
	if create {
		flags |= os.O_CREATE
	}
	f, err := corestorage.OpenFile(path, flags, 0600)
	if err != nil {
		return nil, false, err
	}
	var overlap windows.Overlapped
	err = windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &overlap)
	if err != nil {
		_ = f.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return func() { _ = windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, &overlap); _ = f.Close() }, true, nil
}
