//go:build darwin || windows

package capacity

import (
	"fmt"
	"math"

	"github.com/vrooli/vrooli/internal/process"
)

func processStartIdentity(pid int) (string, error) {
	if !validDiskProcessID(pid) {
		return "", fmt.Errorf("invalid disk job process ID %d", pid)
	}
	return process.Incarnation(pid)
}

func validDiskProcessID(pid int) bool { return pid > 0 && uint64(pid) <= math.MaxInt32 }

func processIdentityMatches(pid int, expectedStart string) bool {
	actual, err := processStartIdentity(pid)
	return err == nil && actual == expectedStart
}

// ProcessStartIdentity returns the OS start token for the host process.
func ProcessStartIdentity(pid int) (string, error) { return processStartIdentity(pid) }

func processGone(pid int, expectedStart string) bool {
	if !validDiskProcessID(pid) {
		return false
	}
	actual, err := processStartIdentity(pid)
	if err != nil {
		return nativeDiskProcessAbsent(pid, err)
	}
	return expectedStart != "" && actual != expectedStart
}
