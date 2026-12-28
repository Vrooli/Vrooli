//go:build windows

package readings

import (
	"os/exec"
	"syscall"
)

// hideWindow keeps the periodic query from flashing a console on the desktop.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
