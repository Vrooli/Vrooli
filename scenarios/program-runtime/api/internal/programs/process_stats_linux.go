//go:build linux

package programs

import (
	"os"
	"strconv"
	"strings"
	"time"
)

func processMemoryBytes(pid int) (int64, bool) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/statm")
	if err != nil {
		return 0, false
	}
	parts := strings.Fields(string(data))
	if len(parts) < 2 {
		return 0, false
	}
	pages, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return 0, false
	}
	return pages * int64(os.Getpagesize()), true
}

func processCPUTime(pid int) (time.Duration, bool) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, false
	}
	fields := strings.Fields(string(data))
	if len(fields) < 15 {
		return 0, false
	}
	user, err := strconv.ParseInt(fields[13], 10, 64)
	if err != nil {
		return 0, false
	}
	system, err := strconv.ParseInt(fields[14], 10, 64)
	if err != nil {
		return 0, false
	}
	return time.Duration((user + system) * int64(time.Second) / 100), true
}
