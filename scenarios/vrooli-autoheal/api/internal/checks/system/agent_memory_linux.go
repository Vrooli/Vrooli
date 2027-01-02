package system

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	platformgo "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/agentscope"
	"github.com/vrooli/vrooli/internal/agentsession"
)

func scanAgentMemory(ctx context.Context) ([]memorySample, error) {
	root, err := platformgo.SliceCgroup(agentscope.Slice)
	if err != nil {
		return nil, err
	}
	children, err := platformgo.ScopeChildren(agentscope.Ref(root))
	if err != nil {
		return nil, err
	}
	var out []memorySample
	var problems []error
	for _, ref := range children {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name := filepath.Base(ref.Path)
		if !agentscope.IsSessionScope(name) {
			continue
		}
		s, err := readSessionMemory(ref)
		if err != nil {
			if _, gone := os.Stat(filepath.Join("/sys/fs/cgroup", ref.Path)); !os.IsNotExist(gone) {
				problems = append(problems, fmt.Errorf("%s: %w", name, err))
			}
			continue
		}
		if s.stalled() {
			out = append(out, s)
		}
	}
	return out, errors.Join(problems...)
}

func readSessionMemory(ref platformgo.ScopeRef) (memorySample, error) {
	var s memorySample
	occ, err := platformgo.ScopeOccupancy(ref)
	if err != nil {
		return s, err
	}
	s.Current, s.High, s.HighEvents = occ.MemoryBytes, occ.MemoryHighBytes, occ.MemoryHighEvents
	if s.High == platformgo.Unlimited {
		return s, nil
	}
	if s.High <= 0 {
		return s, fmt.Errorf("missing or invalid memory.high")
	}
	if s.Current < 0 || s.HighEvents < 0 {
		return s, fmt.Errorf("missing memory.current or high counter")
	}
	if s.Current < s.High-s.High/20 || s.HighEvents == 0 {
		return s, nil
	}
	raw, err := os.ReadFile(filepath.Join("/sys/fs/cgroup", ref.Path, "memory.pressure"))
	if err != nil {
		return s, err
	}
	s.FullAvg10, err = fullMemoryStall(string(raw))
	if err != nil || !s.stalled() {
		return s, err
	}
	s.Worker.Scope = filepath.Base(ref.Path)
	host := agentsession.NewHostFacts()
	members, err := platformgo.ScopeProcesses(ref)
	if err != nil {
		return s, err
	}
	for _, pid := range members {
		rss, swap, err := host.ProcessMemory(pid)
		if errors.Is(err, agentsession.ErrProcessGone) {
			continue
		}
		if err != nil {
			return s, err
		}
		if rss+swap > s.RSS+s.Swap {
			s.RSS, s.Swap, s.Worker.PID = rss, swap, pid
		}
	}
	if s.Worker.PID == 0 {
		return s, fmt.Errorf("no measurable processes")
	}
	s.Program, err = host.ProcessName(s.Worker.PID)
	if err != nil {
		return s, err
	}
	if s.RSS < s.High/2 || s.RSS+s.Swap < s.High {
		return s, nil
	}
	frozen, err := platformgo.ScopeFrozen(ref)
	if err != nil || frozen {
		return s, err
	}
	s.TestWorker = verifyFork(host, ref.Path, &s.Worker)
	return s, nil
}

func fullMemoryStall(raw string) (float64, error) {
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "full" {
			continue
		}
		for _, field := range fields[1:] {
			if value, ok := strings.CutPrefix(field, "avg10="); ok {
				n, err := strconv.ParseFloat(value, 64)
				if err == nil && !math.IsNaN(n) && n >= 0 && n <= 100 {
					return n, nil
				}
			}
		}
	}
	return 0, fmt.Errorf("invalid memory.pressure full avg10")
}

// Require the actual Node entry points, a one-shot runner and a live agent
// ancestor in the exact same kernel scope. Never log command lines.
func verifyFork(host agentsession.HostFacts, scope string, id *workerID) bool {
	child, err := host.Process(id.PID)
	if err != nil || !nodeInScope(id.PID, scope) || !nodeInScope(child.PPID, scope) {
		return false
	}
	parent, err := host.Process(child.PPID)
	if err != nil {
		return false
	}
	if kids, err := platformgo.ProcessHasChildren(id.PID); err != nil || kids {
		return false
	}
	args := func(pid int) []string {
		data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
		if err != nil {
			return nil
		}
		return strings.Split(strings.TrimSuffix(string(data), "\x00"), "\x00")
	}
	if !vitestFork(args(child.PID), args(parent.PID)) {
		return false
	}
	for pid, depth := parent.PPID, 0; pid > 1 && depth < 32; depth++ {
		actual, err := platformgo.ProcessScope(pid)
		if err != nil || actual != scope {
			return false
		}
		exe, err := platformgo.ProcessExecutablePath(pid)
		if err != nil {
			return false
		}
		if agentscope.Binaries[filepath.Base(exe)] {
			id.Start, id.Parent, id.ParentStart = child.StartTime, parent.PID, parent.StartTime
			return true
		}
		ancestor, err := host.Process(pid)
		if err != nil {
			return false
		}
		pid = ancestor.PPID
	}
	return false
}

func nodeInScope(pid int, scope string) bool {
	actual, err := platformgo.ProcessScope(pid)
	if err != nil || actual != scope {
		return false
	}
	exe, err := platformgo.ProcessExecutablePath(pid)
	return err == nil && filepath.Base(exe) == "node"
}

func vitestFork(child, parent []string) bool {
	if len(parent) < 3 || !strings.HasSuffix("/"+filepath.Clean(parent[1]), "/node_modules/vitest/vitest.mjs") || parent[2] != "run" || len(child) < 2 {
		return false
	}
	// Reject unknown option layouts, including an unrelated script with a
	// worker path buried among its arguments.
	args := child[1:]
	for len(args) > 1 {
		switch args[0] {
		case "--experimental-import-meta-resolve":
			args = args[1:]
		case "--require":
			if !strings.HasSuffix(args[1], "/node_modules/vitest/suppress-warnings.cjs") {
				return false
			}
			args = args[2:]
		case "--conditions":
			args = args[2:]
		default:
			return false
		}
	}
	return len(args) == 1 && strings.HasSuffix(args[0], "/node_modules/vitest/dist/workers/forks.js")
}
