//go:build darwin

package hostsession

import (
	"fmt"
	"time"

	"golang.org/x/sys/unix"
)

func bootedAt(time.Time) (time.Time, error) {
	at, err := unix.SysctlTimeval("kern.boottime")
	if err != nil {
		return time.Time{}, fmt.Errorf("read when this computer came up: %w", err)
	}
	return time.Unix(at.Unix()), nil
}
