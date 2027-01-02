//go:build windows

package hostsession

import (
	"time"

	"golang.org/x/sys/windows"
)

func bootedAt(now time.Time) (time.Time, error) {
	return now.Add(-windows.DurationSinceBoot()), nil
}
