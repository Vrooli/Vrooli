//go:build linux

package androidsdk

import (
	"errors"
	"time"

	"golang.org/x/sys/unix"
)

// avd-session is a dedicated resource process. Adopt the emulator's helpers
// here so a late netsimd stats write cannot recreate a retired guest home.
// Only the single-session CLI enables this. Persistent AVD starts stay detached.
func ownGuestChildren() (func() error, error) {
	if err := unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0); err != nil {
		return nil, err
	}
	return drainGuestChildren, nil
}

func drainGuestChildren() error {
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		pid, err := unix.Wait4(-1, nil, unix.WNOHANG, nil)
		switch {
		case errors.Is(err, unix.ECHILD):
			return nil
		case errors.Is(err, unix.EINTR):
			continue
		case err != nil:
			return err
		case pid == 0:
			time.Sleep(20 * time.Millisecond)
		}
	}
	return errors.New("Android guest helpers did not finish shutdown")
}
