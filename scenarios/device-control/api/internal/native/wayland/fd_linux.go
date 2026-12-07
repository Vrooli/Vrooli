//go:build linux

package wayland

import (
	"os"
	"syscall"

	"github.com/godbus/dbus/v5"
)

func portalRemoteFile(fd dbus.UnixFD) *os.File {
	syscall.CloseOnExec(int(fd))
	f := os.NewFile(uintptr(fd), "wayland-portal-pipewire")
	if f == nil {
		_ = syscall.Close(int(fd))
	}
	return f
}
