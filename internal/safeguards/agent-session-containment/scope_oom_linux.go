package agentsessioncontainment

import (
	"errors"

	"golang.org/x/sys/unix"
)

// systemd-oomd reads this marker from the cgroup. The unit property can
// change before the user manager applies it to a running scope.
func scopeOOMOmitted(path string) (bool, error) {
	var marker [1]byte
	n, err := unix.Getxattr(path, "user.oomd_omit", marker[:])
	switch {
	case errors.Is(err, unix.ENOENT):
		return true, nil // The scope exited during inspection.
	case errors.Is(err, unix.ENODATA):
		return false, nil
	default:
		return n == 1 && marker[0] == '1', err
	}
}
