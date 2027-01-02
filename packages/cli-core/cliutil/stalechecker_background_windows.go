//go:build windows

package cliutil

import (
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

const (
	lockFileExclusive = 0x00000002
	lockFileFailFast  = 0x00000001
	detachedProcess   = 0x00000008
	newProcessGroup   = 0x00000200
	lockViolation     = syscall.Errno(33)
)

var (
	kernel32LockFileEx   = syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")
	kernel32UnlockFileEx = syscall.NewLazyDLL("kernel32.dll").NewProc("UnlockFileEx")
)

func lockRefreshFile(file *os.File) (func(), error) {
	overlapped := new(syscall.Overlapped)
	result, _, callErr := kernel32LockFileEx.Call(file.Fd(), lockFileExclusive|lockFileFailFast, 0, 1, 0, uintptr(unsafe.Pointer(overlapped)))
	if result == 0 {
		if errno, ok := callErr.(syscall.Errno); ok && errno == lockViolation {
			return nil, errRefreshLockUnavailable
		}
		return nil, callErr
	}
	return func() {
		_, _, _ = kernel32UnlockFileEx.Call(file.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(overlapped)))
	}, nil
}

// detachProcess avoids attaching the latency-bound refresh to the parent's
// console control group. The owner refresh still uses its own install lock.
func detachProcess(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= detachedProcess | newProcessGroup
}
