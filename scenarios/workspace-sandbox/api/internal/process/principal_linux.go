//go:build linux

package process

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

const maxPrincipalAncestorDepth = 256

// ResolveSandboxPrincipal maps a kernel-authenticated peer PID to the closest
// live process recorded by this tracker. The closest-owner rule makes a
// tracked child in a nested sandbox take precedence over its tracked parent.
func (t *Tracker) ResolveSandboxPrincipal(peerPID int) (SandboxPrincipal, error) {
	if t == nil || peerPID <= 0 {
		return SandboxPrincipal{}, ErrSandboxPrincipalUnavailable
	}

	t.mu.RLock()
	tracked := make([]*TrackedProcess, 0)
	for _, processes := range t.processes {
		tracked = append(tracked, processes...)
	}
	t.mu.RUnlock()

	byPID := make(map[int][]*TrackedProcess, len(tracked))
	for _, proc := range tracked {
		if proc != nil {
			byPID[proc.PID] = append(byPID[proc.PID], proc)
		}
	}

	pid := peerPID
	for depth := 0; depth < maxPrincipalAncestorDepth && pid > 0; depth++ {
		parentPID, startTicks, err := linuxProcessIdentity(pid)
		if err != nil {
			return SandboxPrincipal{}, fmt.Errorf("%w: inspect peer ancestry at PID %d: %v", ErrSandboxPrincipalUnavailable, pid, err)
		}
		if owners := byPID[pid]; len(owners) > 0 {
			var match *TrackedProcess
			for _, candidate := range owners {
				if candidate.SandboxID == (uuid.UUID{}) || candidate.processStartTicks == 0 || candidate.processStartTicks != startTicks || !candidate.IsRunning() {
					continue
				}
				if match != nil && match.SandboxID != candidate.SandboxID {
					return SandboxPrincipal{}, fmt.Errorf("%w: PID %d is owned by multiple sandboxes", ErrSandboxPrincipalUnavailable, pid)
				}
				match = candidate
			}
			if match != nil {
				return SandboxPrincipal{SandboxID: match.SandboxID, PeerPID: peerPID, OwnerPID: pid}, nil
			}
		}
		if parentPID == pid {
			break
		}
		pid = parentPID
	}
	return SandboxPrincipal{}, fmt.Errorf("%w: peer PID %d has no live tracked sandbox owner", ErrSandboxPrincipalUnavailable, peerPID)
}

// linuxProcessIdentity reads the parent PID and start-time identity from one
// procfs snapshot, avoiding a PID-reuse check assembled from separate reads.
func linuxProcessIdentity(pid int) (parentPID int, startTicks uint64, err error) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0, 0, err
	}
	text := string(data)
	closeParen := strings.LastIndexByte(text, ')')
	if closeParen < 0 || closeParen+1 >= len(text) {
		return 0, 0, fmt.Errorf("malformed process stat")
	}
	fields := strings.Fields(text[closeParen+1:])
	// Fields begin at proc field 3: state, ppid, ... starttime at index 19.
	if len(fields) <= 19 {
		return 0, 0, fmt.Errorf("process stat lacks parent/start identity")
	}
	parent, err := strconv.Atoi(fields[1])
	if err != nil {
		return 0, 0, fmt.Errorf("parse parent PID: %w", err)
	}
	started, err := strconv.ParseUint(fields[19], 10, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("parse process start time: %w", err)
	}
	return parent, started, nil
}
