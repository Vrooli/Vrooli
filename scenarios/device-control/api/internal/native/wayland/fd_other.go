//go:build !linux

package wayland

import (
	"context"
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

func startPortalFrames(context.Context, *os.File, PipeWireStream, int, int) (portalFrames, error) {
	return nil, ErrUnavailable
}
