//go:build windows

package mdns

import (
	"errors"
	"os"
	"syscall"

	"golang.org/x/sys/windows"
)

func isPermissionError(err error) bool {
	return errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.ERROR_ACCESS_DENIED) ||
		errors.Is(err, windows.WSAEACCES)
}

func isAddressInUseError(err error) bool {
	return errors.Is(err, windows.WSAEADDRINUSE) || errors.Is(err, syscall.EADDRINUSE)
}

func permissionDiagnostic() Diagnostic {
	return Diagnostic{
		Code:       "firewall_or_network_denied",
		Reason:     "Windows denied multicast networking or the app is blocked on the private network",
		NextAction: "Allow Device Control on Private networks in Windows Security > Firewall & network protection (or the Defender Firewall prompt), or enter the device endpoint manually.",
	}
}

func portInUseAction() string {
	return "Stop the conflicting UDP 5353 listener or allow address reuse, or enter the device endpoint manually."
}
