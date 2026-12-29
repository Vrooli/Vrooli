//go:build !windows

package mdns

import (
	"errors"
	"os"
	"runtime"
	"syscall"
)

func isPermissionError(err error) bool {
	return errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES)
}

func isAddressInUseError(err error) bool {
	return errors.Is(err, syscall.EADDRINUSE)
}

func permissionDiagnostic() Diagnostic {
	if runtime.GOOS == "darwin" {
		return Diagnostic{
			Code:       "local_network_denied",
			Reason:     "macOS denied Local Network access or multicast socket permission",
			NextAction: "Open System Settings > Privacy & Security > Local Network and enable Device Control (or the host app), then retry discovery.",
		}
	}
	return Diagnostic{
		Code:       "permission_denied",
		Reason:     "the host denied multicast socket permission",
		NextAction: "Allow UDP multicast for this process (port 5353), or enter the device endpoint manually.",
	}
}

func portInUseAction() string {
	return "Close or stop the conflicting mDNS listener, or allow the app to share UDP 5353; manual endpoint entry remains available."
}
