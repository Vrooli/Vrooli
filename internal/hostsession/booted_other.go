//go:build !linux && !darwin && !windows

package hostsession

import (
	"errors"
	"time"
)

func bootedAt(time.Time) (time.Time, error) {
	return time.Time{}, errors.New("this system does not say when it came up")
}
