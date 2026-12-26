//go:build linux

package wayland

import (
	"context"
	"os"
	"syscall"

	"github.com/godbus/dbus/v5"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktopvideo"
)

func portalRemoteFile(fd dbus.UnixFD) *os.File {
	syscall.CloseOnExec(int(fd))
	f := os.NewFile(uintptr(fd), "wayland-portal-pipewire")
	if f == nil {
		_ = syscall.Close(int(fd))
	}
	return f
}

func startPortalFrames(ctx context.Context, remote *os.File, stream PipeWireStream, w, h int) (portalFrames, error) {
	return desktopvideo.StartPipeWireFrames(ctx, remote, stream.NodeID, stream.Serial, w, h)
}
