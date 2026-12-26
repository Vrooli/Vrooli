//go:build windows

package hosttools

import (
	"os/exec"
	"syscall"
)

// HideWindow prevents a launched helper (adb, ffmpeg, ffprobe) from flashing a
// console window in a packaged Windows desktop application.
func HideWindow(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
