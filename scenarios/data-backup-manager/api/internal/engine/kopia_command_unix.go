//go:build unix

package engine

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func configureKopiaConnectProcess(cmd *exec.Cmd) {
	// A timed-out connection must stop the resource CLI and its native Kopia
	// child. A private group keeps cancellation away from concurrent jobs.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
