package process

import (
	"path"
	"strconv"
	"strings"
	"time"
)

// parsePS reads `ps -axo pid=,ppid=,time=,comm=`: "  42     1   0:01.23 /usr/bin/thing".
func parsePS(output string) map[int]Activity {
	processes := map[int]Activity{}
	for line := range strings.SplitSeq(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		pid, errPID := strconv.Atoi(fields[0])
		parent, errParent := strconv.Atoi(fields[1])
		cpu, ok := parsePSTime(fields[2])
		if errPID != nil || errParent != nil || !ok {
			continue
		}
		processes[pid] = Activity{PID: pid, Parent: parent, CPU: cpu, Program: path.Base(strings.Join(fields[3:], " "))}
	}
	return processes
}

// parsePSTime reads "[days-][hours:]minutes:seconds[.fraction]".
func parsePSTime(value string) (time.Duration, bool) {
	var total time.Duration
	if days, rest, ok := strings.Cut(value, "-"); ok {
		count, err := strconv.Atoi(days)
		if err != nil {
			return 0, false
		}
		total, value = time.Duration(count)*24*time.Hour, rest
	}
	var seconds float64
	for part := range strings.SplitSeq(value, ":") {
		number, err := strconv.ParseFloat(part, 64)
		if err != nil {
			return 0, false
		}
		seconds = seconds*60 + number
	}
	return total + time.Duration(seconds*float64(time.Second)), true
}
