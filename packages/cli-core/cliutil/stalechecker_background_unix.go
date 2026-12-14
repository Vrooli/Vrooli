//go:build unix

package cliutil

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func lockRefreshFile(file *os.File) (func(), error) {
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, errRefreshLockUnavailable
		}
		return nil, err
	}
	return func() { _ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN) }, nil
}

// detachProcess puts the refresh in its own session so the hook runner killing
// the hook's process group on timeout does not kill the rebuild.
func detachProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
