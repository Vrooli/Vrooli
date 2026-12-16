//go:build linux

package infrastructure

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const diskCounterProvenance = "Linux physical devices /proc/diskstats"

const diskQueueUnavailableReason = ""

// Linux diskstats sectors are fixed 512-byte units. Enumerate whole physical
// sysfs devices only, excluding partitions and virtual/stacked devices so the
// same I/O is not counted twice. Refuse a partial inventory rather than report
// a silently incomplete aggregate.
func readPhysicalDiskCounters() (diskCounters, error) {
	entries, err := os.ReadDir("/sys/block")
	if err != nil {
		return diskCounters{}, fmt.Errorf("read disk inventory: %w", err)
	}
	names := map[string]bool{}
	for _, entry := range entries {
		path, err := filepath.EvalSymlinks(filepath.Join("/sys/block", entry.Name()))
		if err != nil {
			return diskCounters{}, fmt.Errorf("resolve disk inventory: %w", err)
		}
		if !strings.Contains(path, "/virtual/") {
			names[entry.Name()] = true
		}
	}
	if len(names) == 0 {
		return diskCounters{}, errDiskUnsupported
	}
	data, err := os.ReadFile("/proc/diskstats")
	if err != nil {
		return diskCounters{}, fmt.Errorf("read disk counters: %w", err)
	}
	return parsePhysicalDiskCounters(string(data), names)
}
