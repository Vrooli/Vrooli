//go:build !linux

package androidsdk

import "errors"

// guestRuntimeUnavailable reports that the isolated guest runtime is not yet
// implemented on this host. The substrate prerequisite is checked separately,
// so a Windows host with WHPX reports the WHPX gap (or this runtime gap when the
// hypervisor is present) rather than a bare operating-system refusal.
func guestRuntimeUnavailable() string { return "android_guest_runtime_unimplemented" }

func ownGuestChildren() (func() error, error) {
	return nil, errors.New("the Android guest runtime is not implemented on this host yet")
}
