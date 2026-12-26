//go:build linux

package collectors

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// GetProcessFileDescriptors returns file descriptor count for a process.
func GetProcessFileDescriptors(pid int) int {
	entries, err := os.ReadDir(fmt.Sprintf("/proc/%d/fd", pid))
	if err != nil {
		return 0
	}
	return len(entries)
}

func totalMemoryKB() int64 {
	raw, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(line, "MemTotal:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return 0
		}
		totalKB, _ := strconv.ParseInt(fields[1], 10, 64)
		return totalKB
	}
	return 0
}
