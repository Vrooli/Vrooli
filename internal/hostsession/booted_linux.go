//go:build linux

package hostsession

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

func bootedAt(now time.Time) (time.Time, error) {
	text, err := readTextFile("/proc/uptime")
	if err != nil {
		return time.Time{}, fmt.Errorf("read how long this computer is up: %w", err)
	}
	up, _, _ := strings.Cut(text, " ")
	seconds, err := strconv.ParseFloat(up, 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("read how long this computer is up: %w", err)
	}
	return now.Add(-time.Duration(seconds * float64(time.Second))), nil
}
