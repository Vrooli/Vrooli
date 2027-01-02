//go:build !linux && !darwin && !windows

package capacity

import (
	"fmt"
	"time"
)

func processStartIdentity(pid int) (string, error) {
	return "", fmt.Errorf("process-bound disk admission is not qualified for pid %d on this platform", pid)
}

func processIdentityMatches(pid int, expectedStart string) bool { return false }

// ProcessStartIdentity is unavailable on this platform, so no claim gets a
// holder here.
func ProcessStartIdentity(pid int) (string, error) { return processStartIdentity(pid) }

// processGone is never true here: without a qualified identity source a
// sweep must not release anything on the strength of a process probe.
func processGone(pid int, expectedStart string) bool { return false }

// pidNamespace is unknown here, so no holder is probed.
func pidNamespace() (string, bool) { return "", false }

func processAncestors(int) []Holder { return nil }

// loadProcessTable is not read on these platforms: operation memory is not
// measured, so operation RAM claims keep counting in full.
func loadProcessTable(time.Time) (processTable, bool) { return processTable{}, false }

func processResidentBytes(int) (int64, bool) { return 0, false }
