//go:build !linux

package resources

import (
	"net/netip"

	platform "github.com/vrooli/platform-go"
)

func observeOpenRGBHeadlessListener(endpoint netip.AddrPort, pid int) error {
	listeners, err := platform.TCPListeners(endpoint.Port())
	if err != nil {
		return err
	}
	return verifyOpenRGBNativeListeners(endpoint, pid, listeners)
}
