//go:build linux

package platform

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
)

func detachedProcessAttrs() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }

func signalPID(pid int, force bool) error {
	if pid <= 0 {
		return nil
	}
	signal := syscall.SIGTERM
	if force {
		signal = syscall.SIGKILL
	}
	return syscall.Kill(pid, signal)
}

func signalPIDWithSignal(pid int, signal os.Signal) error {
	if pid <= 0 {
		return nil
	}
	native, ok := signal.(syscall.Signal)
	if !ok {
		return fmt.Errorf("platform: unsupported process signal %T", signal)
	}
	return syscall.Kill(pid, native)
}

func signalProcessGroup(groupID int, force bool) error {
	if groupID <= 0 {
		return nil
	}
	signal := syscall.SIGTERM
	if force {
		signal = syscall.SIGKILL
	}
	return syscall.Kill(-groupID, signal)
}

func reraiseSignal(signal os.Signal) error {
	native, ok := signal.(syscall.Signal)
	if !ok {
		return nil
	}
	return syscall.Kill(os.Getpid(), native)
}

func killProcess(pid int, force bool) error { return signalPID(pid, force) }

func replaceProcess(argv0 string, argv []string, env []string) error {
	return syscall.Exec(argv0, argv, env)
}

func assignProcessContainment(process *os.Process) (func(), error) {
	return processGroupBoundary(process)
}

func gracefulStopProcess(process *os.Process) error {
	if process == nil {
		return nil
	}
	return signalProcessGroup(process.Pid, false)
}

func processGroupID(pid int) (int, error) { return syscall.Getpgid(pid) }

func processGroupHasLiveMembers(ctx context.Context, groupID int) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		data, err := os.ReadFile("/proc/" + entry.Name() + "/stat")
		if err != nil {
			if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
				continue
			}
			return false, fmt.Errorf("read process %d stat: %w", pid, err)
		}
		memberGroup, state, ok, err := parseProcessGroup(data)
		if err != nil {
			return false, fmt.Errorf("parse process %d stat: %w", pid, err)
		}
		if ok && memberGroup == groupID && state != 'Z' && state != 'X' {
			return true, nil
		}
	}
	return false, nil
}

func parseProcessGroup(stat []byte) (int, byte, bool, error) {
	_, group, state, err := parseProcessFamily(stat)
	return group, state, err == nil, err
}

func parseProcessFamily(stat []byte) (int, int, byte, error) {
	segment := strings.TrimSpace(string(stat))
	closing := strings.LastIndex(segment, ")")
	if closing < 0 || closing+1 >= len(segment) {
		return 0, 0, 0, fmt.Errorf("malformed stat record")
	}
	fields := strings.Fields(segment[closing+1:])
	if len(fields) < 3 || len(fields[0]) != 1 {
		return 0, 0, 0, fmt.Errorf("stat record has no state or process group")
	}
	parent, err := strconv.Atoi(fields[1])
	if err != nil || parent < 0 {
		return 0, 0, 0, fmt.Errorf("invalid parent pid %q", fields[1])
	}
	groupID, err := strconv.Atoi(fields[2])
	if err != nil || groupID < 0 {
		return 0, 0, 0, fmt.Errorf("invalid process group %q", fields[2])
	}
	return parent, groupID, fields[0][0], nil
}

func terminationSignals() []os.Signal { return []os.Signal{os.Interrupt, syscall.SIGTERM} }

func pidIsAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	if err := syscall.Kill(pid, 0); err != nil && !errors.Is(err, syscall.EPERM) {
		return false
	}
	state, ok := readProcessState(pid)
	return !ok || state != 'Z'
}

func readProcessEnvironment(pid int) (map[string]string, error) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	if err != nil {
		return nil, err
	}
	return parseEnvironmentEntries(data), nil
}

func processExecutablePath(pid int) (string, error) {
	if pid <= 0 {
		return "", fmt.Errorf("platform: invalid pid %d", pid)
	}
	path, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
	if err != nil {
		return "", fmt.Errorf("platform: read executable for pid %d: %w", pid, err)
	}
	return path, nil
}

// processCommandLine reads /proc/<pid>/cmdline, whose arguments are NUL
// separated with a trailing NUL. A kernel thread has an empty cmdline; report
// that as an error rather than an empty command so callers can tell "no
// command" from "not recorded".
func processCommandLine(pid int) (string, error) {
	if pid <= 0 {
		return "", fmt.Errorf("platform: invalid pid %d", pid)
	}
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil {
		return "", err
	}
	fields := strings.FieldsFunc(string(data), func(r rune) bool { return r == 0 })
	if len(fields) == 0 {
		return "", fmt.Errorf("platform: pid %d exposes no command line", pid)
	}
	return strings.Join(fields, " "), nil
}

// processName reads /proc/<pid>/comm, the kernel's own name for the program.
func processName(pid int) (string, error) {
	if pid <= 0 {
		return "", fmt.Errorf("platform: invalid pid %d", pid)
	}
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm")
	if err != nil {
		return "", err
	}
	name := strings.TrimSpace(string(data))
	if name == "" {
		return "", fmt.Errorf("platform: pid %d exposes no program name", pid)
	}
	return name, nil
}

func processWorkingDir(pid int) (string, error) {
	if pid <= 0 {
		return "", fmt.Errorf("platform: invalid pid %d", pid)
	}
	path, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/cwd")
	if err != nil {
		return "", err
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("platform: pid %d exposes no working directory", pid)
	}
	return path, nil
}

// visitChildLists reads every thread's children list: a child is listed
// under the task that forked it, and a Go process forks from whichever OS
// thread runs the goroutine, so the main thread's file alone misses children
// as soon as the runtime has more than one thread.
func visitChildLists(pid int, visit func(string) (bool, error)) (bool, error) {
	if pid <= 0 {
		return false, fmt.Errorf("platform: invalid pid %d", pid)
	}
	taskDir := "/proc/" + strconv.Itoa(pid) + "/task"
	tasks, err := os.ReadDir(taskDir)
	if err != nil {
		return false, err
	}
	for _, task := range tasks {
		data, err := os.ReadFile(taskDir + "/" + task.Name() + "/children")
		if err != nil {
			if os.IsNotExist(err) {
				continue // the thread exited between the listing and the read
			}
			return false, err
		}
		if done, err := visit(string(data)); done || err != nil {
			return done, err
		}
	}
	return false, nil
}

func processHasChildren(pid int) (bool, error) {
	return visitChildLists(pid, func(data string) (bool, error) {
		return strings.TrimSpace(data) != "", nil
	})
}

func processGroupChildren() (func(int) ([]GroupMember, error), error) {
	return linuxGroupChildren, nil
}

func linuxGroupChildren(pid int) ([]GroupMember, error) {
	var result []GroupMember
	_, err := visitChildLists(pid, func(data string) (bool, error) {
		for _, raw := range strings.Fields(data) {
			child, err := strconv.Atoi(raw)
			if err != nil || child <= 0 {
				return false, fmt.Errorf("invalid child pid %q", raw)
			}
			stat, err := os.ReadFile("/proc/" + raw + "/stat")
			if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
				continue
			}
			if err != nil {
				return false, err
			}
			parent, group, _, err := parseProcessFamily(stat)
			if err != nil {
				return false, err
			}
			// The child may have exited and its PID been reused since the
			// children file was read. Verify parent and group in one read.
			if parent == pid {
				result = append(result, GroupMember{PID: child, PGID: group})
			}
		}
		return false, nil
	})
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
		return nil, nil
	}
	return result, err
}

// processScope returns the unified-hierarchy cgroup path for pid. The v2 line
// is "0::<path>"; a v1-only host has no single answer, so it reports empty
// rather than picking a controller arbitrarily.
func processScope(pid int) (string, error) {
	if pid <= 0 {
		return "", fmt.Errorf("platform: invalid pid %d", pid)
	}
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cgroup")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(data), "\n") {
		if path, ok := strings.CutPrefix(strings.TrimSpace(line), "0::"); ok {
			return path, nil
		}
	}
	return "", nil
}

func readProcessState(pid int) (byte, bool) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, false
	}
	return parseProcessState(data)
}

func parseProcessState(stat []byte) (byte, bool) {
	segment := strings.TrimSpace(string(stat))
	if segment == "" {
		return 0, false
	}
	closing := strings.LastIndex(segment, ")")
	if closing < 0 || closing+2 >= len(segment) || segment[closing+1] != ' ' {
		return 0, false
	}
	return segment[closing+2], true
}

func parseEnvironmentEntries(data []byte) map[string]string {
	values := make(map[string]string)
	for _, entry := range strings.Split(string(data), "\x00") {
		key, value, ok := strings.Cut(entry, "=")
		if ok && key != "" {
			values[key] = value
		}
	}
	return values
}
