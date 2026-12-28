package schedule

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/platform-go"
)

// startObserved starts cmd as the root of its own process tree. With a unit
// name, and a user manager to hold it, the tree runs in a scope: every process
// it starts is measured with it, and the manager remembers a memory kill.
// Without either it runs in a process group and only its end is measured.
func startObserved(ctx context.Context, cmd *exec.Cmd, p Process) (*exec.Cmd, tree, error) {
	if p.Unit == "" || platform.UserBusUnavailable() != "" {
		return startPlain(cmd)
	}
	if _, err := exec.LookPath("systemd-run"); err != nil {
		return startPlain(cmd)
	}
	// A scope that failed keeps its name until it is reset, and one that a lost
	// runner left behind is still working.
	if err := stopUnit(ctx, p.Unit); err != nil {
		return nil, nil, err
	}
	contained, err := platform.ContainedCommand(platform.ContainedSpec{
		Path: cmd.Path, Args: cmd.Args[1:], Env: cmd.Env, Dir: cmd.Dir,
		Stdin: cmd.Stdin, Stdout: cmd.Stdout, Stderr: cmd.Stderr,
		Scope: p.Unit, Containment: p.Containment,
	})
	if err != nil {
		return nil, nil, err
	}
	contained.Cmd.SysProcAttr = platform.DetachedProcessAttrs()
	if err := contained.Cmd.Start(); err != nil {
		return nil, nil, err
	}
	return contained.Cmd, &scopeTree{unit: p.Unit, pid: contained.Cmd.Process.Pid}, nil
}

func startPlain(cmd *exec.Cmd) (*exec.Cmd, tree, error) {
	cmd.SysProcAttr = platform.DetachedProcessAttrs()
	return cmd, nil, cmd.Start()
}

// scopeTree is a process tree in a systemd scope of the user manager.
type scopeTree struct {
	unit string
	pid  int
	path string
}

// scope finds the cgroup once systemd-run has moved the child into it.
func (t *scopeTree) scope() string {
	if t.path == "" {
		if path, err := platform.ProcessScope(t.pid); err == nil && strings.HasSuffix(path, "/"+t.unit+".scope") {
			t.path = path
		}
	}
	return t.path
}

func (t *scopeTree) sample() (ramBytes, cpuMicros int64) {
	path := t.scope()
	if path == "" {
		return -1, -1
	}
	used, err := platform.ScopeOccupancy(platform.ScopeRef{Kind: platform.ScopeKindCgroup, Path: path})
	if err != nil {
		return -1, -1
	}
	ram := used.MemoryBytes
	if ram >= 0 {
		// File cache is given back under pressure; swapped pages are still needed.
		ram -= max(used.MemoryCacheBytes, 0)
		ram += max(used.SwapBytes, 0)
	}
	return ram, used.CPUUsageMicros
}

func (t *scopeTree) owns(pid int) bool {
	path := t.scope()
	if path == "" {
		return false
	}
	other, err := platform.ProcessScope(pid)
	return err == nil && (other == path || strings.HasPrefix(other, path+"/"))
}

func (t *scopeTree) memoryKilled() bool {
	ctx, cancel := context.WithTimeout(context.Background(), managerTimeout)
	defer cancel()
	// The kernel's kill reaches the manager as an event of its own, which may
	// land just after the child was reaped.
	for {
		state, result, err := unitState(ctx, t.unit)
		if err != nil {
			return false
		}
		if result == "oom-kill" {
			_ = userManager(ctx, "reset-failed", t.unit+".scope").Run()
			return true
		}
		if state != "active" && state != "deactivating" {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(20 * time.Millisecond):
		}
	}
}

const managerTimeout = 5 * time.Second

func userManager(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "systemctl", append([]string{"--user"}, args...)...)
	runtimeDir := "/run/user/" + strconv.Itoa(os.Getuid())
	cmd.Env = append(os.Environ(), "XDG_RUNTIME_DIR="+runtimeDir, "DBUS_SESSION_BUS_ADDRESS=unix:path="+runtimeDir+"/bus")
	cmd.WaitDelay = time.Second
	return cmd
}

func unitState(ctx context.Context, unit string) (state, result string, err error) {
	out, err := userManager(ctx, "show", unit+".scope", "-p", "ActiveState", "-p", "Result").Output()
	if err != nil {
		return "", "", fmt.Errorf("read unit %s: %w", unit, err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if value, ok := strings.CutPrefix(line, "ActiveState="); ok {
			state = value
		}
		if value, ok := strings.CutPrefix(line, "Result="); ok {
			result = value
		}
	}
	return state, result, nil
}

// stopUnit ends whatever an earlier attempt left running in a unit and frees
// its name.
func stopUnit(ctx context.Context, unit string) error {
	if platform.UserBusUnavailable() != "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, DefaultKillGrace+managerTimeout)
	defer cancel()
	state, _, err := unitState(ctx, unit)
	if errors.Is(err, exec.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if state != "inactive" && state != "failed" {
		_ = userManager(ctx, "kill", "--signal=TERM", unit+".scope").Run()
		for deadline := time.Now().Add(DefaultKillGrace); time.Now().Before(deadline); {
			if state, _, err = unitState(ctx, unit); err != nil || state == "inactive" || state == "failed" {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if state != "inactive" && state != "failed" {
			if out, err := userManager(ctx, "kill", "--signal=KILL", unit+".scope").CombinedOutput(); err != nil {
				return fmt.Errorf("stop unit %s: %w: %s", unit, err, strings.TrimSpace(string(out)))
			}
			for ctx.Err() == nil && state != "inactive" && state != "failed" {
				time.Sleep(50 * time.Millisecond)
				if state, _, err = unitState(ctx, unit); err != nil {
					return err
				}
			}
		}
	}
	if state == "failed" {
		_ = userManager(ctx, "reset-failed", unit+".scope").Run()
	}
	return ctx.Err()
}
