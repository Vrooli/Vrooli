package engine

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// clockTick is the unit of processor time in /proc on every Linux.
const clockTick = 10 * time.Millisecond

// processActivity adds up what the processes of a group did. It reports false
// when none of them can be observed.
func processActivity(group int) (activity, bool) {
	stats, err := filepath.Glob("/proc/[0-9]*/stat")
	if err != nil {
		return activity{}, false
	}
	var sum activity
	for _, path := range stats {
		fields := statFields(path)
		// Counted from the state: 2 is the group, 11 and 12 are processor time.
		if len(fields) < 13 || fields[2] != strconv.Itoa(group) {
			continue
		}
		dir := filepath.Dir(path)
		pid, _ := strconv.ParseUint(filepath.Base(dir), 10, 64)
		sum.processes = sum.processes*31 + pid
		for _, field := range fields[11:13] {
			n, _ := strconv.ParseInt(field, 10, 64)
			sum.computed += time.Duration(n) * clockTick
		}
		io, _ := os.ReadFile(filepath.Join(dir, "io"))
		for line := range strings.Lines(string(io)) {
			name, value, _ := strings.Cut(line, ": ")
			n, _ := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
			switch name {
			case "read_bytes":
				sum.fetched += n
			case "rchar":
				sum.read += n
			}
		}
		// The process itself shows only what its first thread does.
		threads, _ := filepath.Glob(filepath.Join(dir, "task", "*", "stat"))
		for _, thread := range threads {
			if state := statFields(thread); len(state) > 0 && state[0] == "D" {
				sum.onDisk = true
			}
		}
	}
	return sum, sum.processes > 0
}

// statFields returns the fields after the name, which may itself hold spaces
// and brackets. They are empty for a process that has ended.
func statFields(path string) []string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return strings.Fields(string(raw[bytes.LastIndexByte(raw, ')')+1:]))
}
