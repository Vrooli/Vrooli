//go:build windows

package database

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

const (
	lockExclusiveNow  = 0x3 // LOCKFILE_EXCLUSIVE_LOCK | LOCKFILE_FAIL_IMMEDIATELY
	errorLockViolated = syscall.Errno(33)
)

var lockFileEx = syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")

// lockPlace locks a file until the returned function runs or this program ends.
// It returns nil when another connection has the lock. It uses nothing but the
// standard library, so that no app needs another module to open its database.
func lockPlace(path string) (func(), error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	var from syscall.Overlapped
	if done, _, err := lockFileEx.Call(file.Fd(), lockExclusiveNow, 0, 1, 0, uintptr(unsafe.Pointer(&from))); done == 0 {
		_ = file.Close()
		if errors.Is(err, errorLockViolated) {
			return nil, nil
		}
		return nil, err
	}
	return func() { _ = file.Close() }, nil
}
