//go:build linux

package orchestration

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

func hostProcessStartTimePlatform(pid int, now time.Time) time.Time {
	statPath := fmt.Sprintf("/proc/%d/stat", pid)
	data, err := os.ReadFile(statPath)
	if err != nil {
		return time.Time{}
	}
	fields := strings.Fields(string(data))
	if len(fields) < 22 {
		return time.Time{}
	}
	startTicks, err := strconv.ParseInt(fields[21], 10, 64)
	if err != nil {
		return time.Time{}
	}
	uptimeData, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return time.Time{}
	}
	uptimeFields := strings.Fields(string(uptimeData))
	if len(uptimeFields) == 0 {
		return time.Time{}
	}
	uptime, err := strconv.ParseFloat(uptimeFields[0], 64)
	if err != nil {
		return time.Time{}
	}
	processUptimeSeconds := float64(startTicks) / 100
	bootTime := now.Add(-time.Duration(uptime * float64(time.Second)))
	return bootTime.Add(time.Duration(processUptimeSeconds * float64(time.Second)))
}
