//go:build !linux

package wayland

import (
	"os"

	"github.com/godbus/dbus/v5"
)

// Wayland portal streams are supported only on Linux.
func portalRemoteFile(fd dbus.UnixFD) *os.File {
	if f := os.NewFile(uintptr(fd), "wayland-portal-pipewire"); f != nil {
		_ = f.Close()
	}
	return nil
}
