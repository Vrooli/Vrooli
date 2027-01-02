//go:build !windows

package benchmarks

import (
	"os/exec"
	"syscall"
	"time"
)

// configureProcessGroup places the adapter in its own process group so
// context cancellation terminates any children it spawned, not just the
// direct executable.
func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 2 * time.Second
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
