//go:build windows

package androidsdk

import (
	"errors"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/sys/windows"
)

var (
	avdLockGuard sync.Mutex
	avdLocksHeld = map[string]struct{}{}
)

// lockAVD takes an exclusive, non-blocking lock on the AVD lifecycle file.
// Windows LockFileEx may allow overlapping handles from the same process to
// interoperate depending on sharing mode, so the process-local set gives the
// same "another operation is in progress" contract as Unix flock before the
// kernel lock guards other processes.
func lockAVD(path string) (func(), error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	avdLockGuard.Lock()
	if _, busy := avdLocksHeld[absolute]; busy {
		avdLockGuard.Unlock()
		return nil, errAVDBusy
	}
	avdLocksHeld[absolute] = struct{}{}
	avdLockGuard.Unlock()
	releaseProcessLock := func() {
		avdLockGuard.Lock()
		delete(avdLocksHeld, absolute)
		avdLockGuard.Unlock()
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		releaseProcessLock()
		return nil, err
	}
	var overlapped windows.Overlapped
	flags := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK | windows.LOCKFILE_FAIL_IMMEDIATELY)
	if err := windows.LockFileEx(windows.Handle(file.Fd()), flags, 0, 1, 0, &overlapped); err != nil {
		_ = file.Close()
		releaseProcessLock()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, errAVDBusy
		}
		return nil, err
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			_ = windows.UnlockFileEx(windows.Handle(file.Fd()), 0, 1, 0, &overlapped)
			_ = file.Close()
			releaseProcessLock()
		})
	}, nil
}
