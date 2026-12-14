//go:build linux

package cliutil

import (
	"os"
	"strconv"
	"strings"
)

// readPPid parses /proc/<pid>/status for the PPid: line. Returns (0,
// false) on any error (file missing, malformed, etc.).
func readPPid(pid int) (int, bool) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/status")
	if err != nil {
		return 0, false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "PPid:") {
			ppid, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "PPid:")))
			if err != nil {
				return 0, false
			}
			return ppid, true
		}
	}
	return 0, false
}
