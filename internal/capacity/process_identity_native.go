//go:build darwin || windows

package capacity

import (
	"fmt"
	"math"
	"time"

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

// pidNamespace: these platforms have one PID space, recorded as empty.
func pidNamespace() (string, bool) { return "", true }

// processAncestors is not read on these platforms; holder attribution of GPU
// processes is unavailable and they stay governed by exact identities.
func processAncestors(int) []Holder { return nil }

// loadProcessTable is not read on these platforms: operation memory is not
// measured, so operation RAM claims keep counting in full.
func loadProcessTable(time.Time) (processTable, bool) { return processTable{}, false }

func processResidentBytes(int) (int64, bool) { return 0, false }
