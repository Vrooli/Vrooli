//go:build linux

package capacity

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// initPIDNamespace is the fixed identity of the kernel's initial PID namespace
// (PROC_PID_INIT_INO). GPU driver process lists report PIDs in this namespace.
const initPIDNamespace = "pid:[4026531836]"

// procStat is the part of /proc/<pid>/stat the broker reads.
type procStat struct {
	state string
	ppid  int
	start string
}

// readProcStat parses /proc/<pid>/stat. comm is parenthesized and may itself
// contain spaces or ')'. Fields after its final ')' begin at proc stat field 3;
// ppid is field 4 and starttime is field 22.
func readProcStat(pid int) (procStat, error) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return procStat{}, err
	}
	text := string(b)
	end := strings.LastIndexByte(text, ')')
	if end < 0 || end+2 >= len(text) {
		return procStat{}, fmt.Errorf("malformed /proc/%d/stat", pid)
	}
	fields := strings.Fields(text[end+2:])
	if len(fields) <= 19 {
		return procStat{}, fmt.Errorf("/proc/%d/stat lacks start time", pid)
	}
	if _, err := strconv.ParseUint(fields[19], 10, 64); err != nil {
		return procStat{}, err
	}
	ppid, err := strconv.Atoi(fields[1])
	if err != nil {
		return procStat{}, fmt.Errorf("/proc/%d/stat parent pid: %w", pid, err)
	}
	return procStat{state: fields[0], ppid: ppid, start: fields[19]}, nil
}

// processStartIdentity reads Linux /proc start ticks so a reused PID cannot
// impersonate the process that opened a disk job lease.
func processStartIdentity(pid int) (string, error) {
	stat, err := readProcStat(pid)
	if err != nil {
		return "", err
	}
	return stat.start, nil
}

func processIdentityMatches(pid int, expectedStart string) bool {
	actual, err := processStartIdentity(pid)
	return err == nil && actual == expectedStart
}

// ProcessStartIdentity returns the Linux start token that, together with a
// PID, identifies one process for its whole life.
func ProcessStartIdentity(pid int) (string, error) { return processStartIdentity(pid) }

// processGone reports whether the process identified by pid (and, when known,
// its start token) has definitely exited. Anything uncertain - an unreadable
// /proc entry, a malformed stat line - is "not gone": callers use this to
// release capacity, and releasing a live owner's capacity is worse than
// holding a dead owner's for one more TTL.
func processGone(pid int, expectedStart string) bool {
	if pid <= 0 {
		return false
	}
	stat, err := readProcStat(pid)
	if err != nil {
		return os.IsNotExist(err)
	}
	// A zombie has exited; only its parent's wait is outstanding.
	if stat.state == "Z" || stat.state == "X" {
		return true
	}
	return expectedStart != "" && stat.start != expectedStart
}

// pidNamespace reads this process's PID namespace identity.
func pidNamespace() (string, bool) {
	link, err := os.Readlink("/proc/self/ns/pid")
	if err != nil || link == "" {
		return "", false
	}
	return link, true
}

// processAncestors walks the parent chain of pid in /proc, nearest first. GPU
// driver PIDs belong to the initial PID namespace, so from any other namespace
// the same number may name an unrelated process: the walk returns nothing
// there. Each entry carries its start token, so a parent that exits and has
// its PID reused mid-walk never matches the holder it replaced.
func processAncestors(pid int) []Holder {
	namespace, ok := ownNamespace()
	if !ok || namespace != initPIDNamespace {
		return nil
	}
	var chain []Holder
	for pid > 0 && len(chain) < maxLineageDepth {
		stat, err := readProcStat(pid)
		if err != nil {
			break
		}
		chain = append(chain, Holder{Namespace: namespace, PID: pid, Start: stat.start})
		pid = stat.ppid
	}
	return chain
}

// userHZ is the clock-tick unit of /proc/<pid>/stat start times. Linux fixes it
// at 100 for every userspace ABI.
const userHZ = 100

// loadProcessTable reads every process in this PID namespace: its parent and
// start token, and when it started on the wall clock. A process start time is
// boot-relative, so it is placed on the wall clock through /proc/uptime read
// at the same moment, to the tick.
func loadProcessTable(at time.Time) (processTable, bool) {
	uptime, err := readUptime()
	if err != nil {
		return processTable{}, false
	}
	dir, err := os.Open("/proc")
	if err != nil {
		return processTable{}, false
	}
	names, err := dir.Readdirnames(-1)
	_ = dir.Close()
	if err != nil {
		return processTable{}, false
	}
	table := processTable{procs: make(map[int]processEntry, len(names)), children: map[int][]int{}}
	for _, name := range names {
		pid, err := strconv.Atoi(name)
		if err != nil || pid <= 0 {
			continue
		}
		stat, err := readProcStat(pid)
		if err != nil {
			continue // exited while the table was read
		}
		ticks, err := strconv.ParseInt(stat.start, 10, 64)
		if err != nil {
			continue
		}
		age := uptime - time.Duration(ticks)*(time.Second/userHZ)
		table.procs[pid] = processEntry{parent: stat.ppid, start: stat.start, startedAt: at.Add(-age)}
		table.children[stat.ppid] = append(table.children[stat.ppid], pid)
	}
	return table, true
}

func readUptime() (time.Duration, error) {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0, err
	}
	fields := strings.Fields(string(b))
	if len(fields) == 0 {
		return 0, fmt.Errorf("malformed /proc/uptime")
	}
	seconds, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0, err
	}
	return time.Duration(seconds * float64(time.Second)), nil
}

// processResidentBytes is a process's resident memory: its proportional set
// size from smaps_rollup, so pages shared between processes are not counted
// once per sharer, or its RSS when smaps_rollup is not readable (another
// user's process). ok is false when neither can be read.
func processResidentBytes(pid int) (int64, bool) {
	if b, err := os.ReadFile(fmt.Sprintf("/proc/%d/smaps_rollup", pid)); err == nil {
		scanner := bufio.NewScanner(bytes.NewReader(b))
		for scanner.Scan() {
			line := scanner.Text()
			if !strings.HasPrefix(line, "Pss:") {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if kib, err := strconv.ParseInt(fields[1], 10, 64); err == nil {
					return kib << 10, true
				}
			}
			break
		}
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/statm", pid))
	if err != nil {
		return 0, false
	}
	fields := strings.Fields(string(b))
	if len(fields) < 2 {
		return 0, false
	}
	pages, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return 0, false
	}
	return pages * int64(os.Getpagesize()), true
}
