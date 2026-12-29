//go:build linux

package process

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// clockTicksPerSecond is USER_HZ, which Linux fixes at 100 for every program.
const clockTicksPerSecond = 100

func readActivities(ctx context.Context) (map[int]Activity, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	processes := make(map[int]Activity, len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "stat")) // #nosec G304 -- procfs.
		if err != nil {
			continue // it ended
		}
		if process, ok := parseProcStat(pid, string(raw)); ok {
			processes[pid] = process
		}
	}
	return processes, nil
}

// parseProcStat reads "pid (name) state ppid … utime stime …". The name can
// contain spaces and brackets, so the fields are counted from its last bracket.
func parseProcStat(pid int, stat string) (Activity, bool) {
	open, closed := strings.IndexByte(stat, '('), strings.LastIndexByte(stat, ')')
	if open < 0 || closed < open {
		return Activity{}, false
	}
	fields := strings.Fields(stat[closed+1:])
	if len(fields) < 13 {
		return Activity{}, false
	}
	parent, errParent := strconv.Atoi(fields[1])
	user, errUser := strconv.ParseInt(fields[11], 10, 64)
	system, errSystem := strconv.ParseInt(fields[12], 10, 64)
	if errParent != nil || errUser != nil || errSystem != nil {
		return Activity{}, false
	}
	return Activity{
		PID: pid, Parent: parent, Program: stat[open+1 : closed],
		CPU: time.Duration(user+system) * (time.Second / clockTicksPerSecond),
	}, true
}
