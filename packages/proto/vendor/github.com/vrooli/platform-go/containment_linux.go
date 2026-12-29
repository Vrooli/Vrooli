//go:build linux

package platform

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// cgroupMount is the cgroup v2 mount point. It is a variable so the
// occupancy readers can be exercised against a fixture tree.
var cgroupMount = "/sys/fs/cgroup"

// systemdMark is there exactly when systemd started this system. It is a
// variable so both kinds of system can be tested on one.
var systemdMark = "/run/systemd/system"

const (
	scopeSuffix     = ".scope"
	agentSlice      = "vrooli-agents.slice"
	testSlicePrefix = "vrooli-test"
	// scopeResolveBudget bounds how long Start waits for the user manager to
	// report the cgroup of a scope systemd-run just created.
	scopeResolveBudget = 5 * time.Second
	scopeResolvePoll   = 50 * time.Millisecond
	selfResolvePoll    = 20 * time.Millisecond
	cgroupDirMode      = 0o755
	cgroupFileMode     = 0o644
)

var errSystemdScopeUnitOccupied = errors.New("platform: systemd scope unit is already loaded")

// containedCommand prefers the user manager: systemd-run creates the scope
// under the slice with the ceilings before the target execs, so no child can
// fork outside it. Without systemd-run the tree is placed by hand in a
// cgroup created under this process's own cgroup, which the kernel enforces
// just the same; the manager does not know that cgroup, so the method is
// reported so a lease row can say so.
func containedCommand(spec ContainedSpec) (*Contained, error) {
	if path, err := exec.LookPath("systemd-run"); err == nil {
		argv := []string{"--user", "--scope", "--quiet", "--unit=" + spec.Scope}
		if spec.Containment.Slice != "" {
			argv = append(argv, "--slice="+spec.Containment.Slice)
		}
		for _, property := range systemdProperties(spec.Containment) {
			argv = append(argv, "-p", property)
		}
		argv = append(argv, "--", spec.Path)
		argv = append(argv, spec.Args...)
		cmd := containedExecCommand(path, argv, spec)
		// systemd-run must reach the caller's own user manager; a shell entered
		// with su carries another uid's XDG_RUNTIME_DIR and would fail
		// silently. The child inherits the corrected bus, which is its own.
		cmd.Env = userManagerEnv(cmd.Env)
		return &Contained{Cmd: cmd, Method: MethodSystemdRun, after: resolveSystemdScope, afterContext: resolveSystemdScopeContext}, nil
	}
	dir, err := fallbackCgroupDir(spec.Containment.Slice, spec.Scope)
	if err != nil {
		return nil, err
	}
	cmd := containedExecCommand(spec.Path, spec.Args, spec)
	containment := spec.Containment
	return &Contained{
		Cmd:    cmd,
		Method: MethodCgroupWrite,
		after: func(c *Contained) error {
			if err := writeCgroupLimits(dir, containment); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(dir, "cgroup.procs"), []byte(strconv.Itoa(c.Cmd.Process.Pid)), cgroupFileMode); err != nil {
				return fmt.Errorf("platform: move pid %d into %s: %w", c.Cmd.Process.Pid, dir, err)
			}
			c.Scope = ScopeRef{Name: spec.Scope, Kind: ScopeKindCgroup, Path: strings.TrimPrefix(dir, cgroupMount)}
			return nil
		},
		cleanup: func() { _ = os.Remove(dir) },
	}, nil
}

// systemdProperties renders the ceilings as systemd-run -p arguments.
func systemdProperties(c Containment) []string {
	var out []string
	if preference := systemdOOMPreference(c); preference != "" {
		out = append(out, "ManagedOOMPreference="+preference)
	}
	if c.CPUWeight > 0 {
		out = append(out, "CPUWeight="+strconv.Itoa(c.CPUWeight))
	}
	if c.MemoryHigh != "" {
		out = append(out, "MemoryHigh="+c.MemoryHigh)
	}
	if c.MemoryMax != "" {
		out = append(out, "MemoryMax="+c.MemoryMax)
	}
	if c.MemorySwapMax != "" {
		out = append(out, "MemorySwapMax="+c.MemorySwapMax)
	}
	if c.TasksMax > 0 {
		out = append(out, "TasksMax="+strconv.Itoa(c.TasksMax))
	}
	return out
}

func systemdOOMPreference(c Containment) string {
	if c.ManagedOOMOmit {
		return "omit"
	}
	if c.ManagedOOMAvoid {
		return "avoid"
	}
	return ""
}

func resolveSystemdScope(c *Contained) error {
	return resolveSystemdScopeContext(context.Background(), c)
}

func resolveSystemdScopeContext(ctx context.Context, c *Contained) error {
	ctx, cancel := context.WithTimeout(ctx, scopeResolveBudget)
	defer cancel()
	ref, err := waitForSystemdScope(ctx, scopeNameFromArgs(c.Cmd.Args), c.Cmd)
	if err == nil {
		c.Scope = ref
	}
	return err
}

// Both systemd-run and StartTransientUnit can return before the manager
// publishes ControlGroup. Wait for the queued job within the original budget.
// Only a child launched through systemd-run can use its short-lived exit path.
// An adopted process always needs a cgroup reported by the manager.
func waitForSystemdScope(ctx context.Context, scope string, launcher *exec.Cmd) (ScopeRef, error) {
	for {
		if err := ctx.Err(); err != nil {
			return ScopeRef{}, err
		}
		if path := systemdScopeCgroupContext(ctx, scope); path != "" {
			return ScopeRef{Name: scope, Kind: ScopeKindCgroup, Path: path}, nil
		}
		if launcher != nil && (launcher.ProcessState != nil || !pidIsAlive(launcher.Process.Pid)) {
			root := userManagerRootContext(ctx)
			if root == "" {
				return ScopeRef{}, fmt.Errorf("platform: systemd-run exited before the user manager reported a cgroup for %s%s", scope, scopeSuffix)
			}
			slice := scopeSliceFromArgs(launcher.Args)
			return ScopeRef{Name: scope, Kind: ScopeKindCgroup, Path: root + "/" + slice + "/" + scope + scopeSuffix}, nil
		}
		timer := time.NewTimer(scopeResolvePoll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ScopeRef{}, ctx.Err()
		case <-timer.C:
		}
	}
}

// scopeSliceFromArgs reads the --slice= argument; the manager's default for a
// user scope is app.slice.
func scopeSliceFromArgs(args []string) string {
	for _, arg := range args {
		if slice, ok := strings.CutPrefix(arg, "--slice="); ok {
			return slice
		}
	}
	return "app.slice"
}

// userManagerRoot is the cgroup of the calling uid's user manager, the
// parent of every slice and scope it creates.
func userManagerRoot() string {
	return userManagerRootContext(context.Background())
}

func userManagerRootContext(ctx context.Context) string {
	cmd := exec.CommandContext(ctx, "systemctl", "--user", "show", "-p", "ControlGroup", "--value", "--", "-.slice")
	cmd.WaitDelay = time.Second
	cmd.Env = userManagerEnv(nil)
	output, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(output))
}

func scopeNameFromArgs(args []string) string {
	for _, arg := range args {
		if unit, ok := strings.CutPrefix(arg, "--unit="); ok {
			return unit
		}
	}
	return ""
}

// sliceCgroup asks the user manager where a slice lives, falling back to the
// manager root so an unstarted slice still resolves to the path it will have.
func sliceCgroup(slice string) string {
	cmd := exec.Command("systemctl", "--user", "show", "-p", "ControlGroup", "--value", slice)
	cmd.Env = userManagerEnv(nil)
	if output, err := cmd.Output(); err == nil {
		if path := strings.TrimSpace(string(output)); path != "" {
			return path
		}
	}
	if root := userManagerRoot(); root != "" {
		return root + "/" + slice
	}
	return ""
}

func systemdScopeCgroup(scope string) string {
	return systemdScopeCgroupContext(context.Background(), scope)
}

func systemdScopeCgroupContext(ctx context.Context, scope string) string {
	cmd := exec.CommandContext(ctx, "systemctl", "--user", "show", "-p", "ControlGroup", "--value", scope+scopeSuffix)
	cmd.WaitDelay = time.Second
	cmd.Env = userManagerEnv(nil)
	output, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(output))
}

// userManagerEnv returns env (this process's environment when nil) with
// XDG_RUNTIME_DIR and DBUS_SESSION_BUS_ADDRESS pointing at the calling uid's
// own runtime directory when that directory exists. A shell entered through
// su, or a service, otherwise carries another uid's bus and every user-manager
// call fails with "Failed to connect to bus" while the uid's manager is fine.
// UserBusUnavailable reports why the calling process cannot address its own
// user manager, or "" when it can. It exists because userManagerEnv fails
// open: when /run/user/<uid>/bus is absent it hands back the inherited
// environment unchanged, and an inherited XDG_RUNTIME_DIR belonging to a
// different uid then sends every busctl call at a bus this process cannot
// open. Observed 2026-09-08: a daemon running as uid 1000 carried a root
// login session's XDG_RUNTIME_DIR=/run/user/0, so systemd reported the
// variables as "not defined" when they were defined and merely unreadable.
//
// This is a diagnostic, not a gate: containSelf still falls back to the
// hand-made cgroup, which is why the condition can persist unnoticed.
func UserBusUnavailable() string {
	runtimeDir := "/run/user/" + strconv.Itoa(os.Getuid())
	if _, err := os.Stat(filepath.Join(runtimeDir, "bus")); err != nil {
		inherited := os.Getenv("XDG_RUNTIME_DIR")
		if inherited != "" && inherited != runtimeDir {
			return fmt.Sprintf("%s is absent and the inherited XDG_RUNTIME_DIR is %s, which belongs to another user; busctl --user cannot reach this uid's manager", filepath.Join(runtimeDir, "bus"), inherited)
		}
		return fmt.Sprintf("%s is absent; busctl --user cannot reach this uid's manager", filepath.Join(runtimeDir, "bus"))
	}
	return ""
}

func userManagerEnv(env []string) []string {
	if env == nil {
		env = os.Environ()
	}
	runtimeDir := "/run/user/" + strconv.Itoa(os.Getuid())
	if _, err := os.Stat(filepath.Join(runtimeDir, "bus")); err != nil {
		// Fail open, but never hand on another uid's session: an inherited
		// XDG_RUNTIME_DIR from a different user makes busctl address a bus
		// this process cannot open, and systemd then reports the variables as
		// undefined rather than unreadable. Dropping them produces the same
		// honest failure without the misleading message.
		if inherited := os.Getenv("XDG_RUNTIME_DIR"); inherited != "" && inherited != runtimeDir {
			out := make([]string, 0, len(env))
			for _, entry := range env {
				if strings.HasPrefix(entry, "XDG_RUNTIME_DIR=") || strings.HasPrefix(entry, "DBUS_SESSION_BUS_ADDRESS=") {
					continue
				}
				out = append(out, entry)
			}
			return out
		}
		return env
	}
	out := make([]string, 0, len(env)+2)
	for _, entry := range env {
		if strings.HasPrefix(entry, "XDG_RUNTIME_DIR=") || strings.HasPrefix(entry, "DBUS_SESSION_BUS_ADDRESS=") {
			continue
		}
		out = append(out, entry)
	}
	return append(out, "XDG_RUNTIME_DIR="+runtimeDir, "DBUS_SESSION_BUS_ADDRESS=unix:path="+runtimeDir+"/bus")
}

// fallbackCgroupDir prepares <sibling of own cgroup>/<slice>/<scope> and
// proves the tree delegates the three controllers; anything less is
// undetermined, never a silent no-op. The slice is a sibling, not a child,
// of the caller's cgroup: cgroup v2 refuses controllers below a cgroup that
// holds processes (the caller), while its parent already delegates them.
func fallbackCgroupDir(slice, scope string) (string, error) {
	own, err := processScope(os.Getpid())
	if err != nil || own == "" || own == "/" {
		return "", fmt.Errorf("platform: undetermined: own cgroup unreadable: %v", err)
	}
	parent := filepath.Join(cgroupMount, filepath.Dir(own))
	if err := enableControllers(parent); err != nil {
		return "", err
	}
	if slice != "" {
		parent = filepath.Join(parent, slice)
		if err := os.MkdirAll(parent, cgroupDirMode); err != nil {
			return "", fmt.Errorf("platform: undetermined: cannot create %s: %w", parent, err)
		}
		if err := enableControllers(parent); err != nil {
			return "", err
		}
	}
	dir := filepath.Join(parent, scope+scopeSuffix)
	if err := os.MkdirAll(dir, cgroupDirMode); err != nil {
		return "", fmt.Errorf("platform: undetermined: cannot create %s: %w", dir, err)
	}
	return dir, nil
}

// enableControllers makes sure cpu, memory and pids are delegated to the
// children of dir, enabling them when the file is writable.
func enableControllers(dir string) error {
	path := filepath.Join(dir, "cgroup.subtree_control")
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("platform: undetermined: %s unreadable: %w", path, err)
	}
	enabled := map[string]bool{}
	for _, controller := range strings.Fields(string(data)) {
		enabled[controller] = true
	}
	var missing []string
	for _, controller := range []string{"cpu", "memory", "pids"} {
		if !enabled[controller] {
			missing = append(missing, "+"+controller)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	if err := os.WriteFile(path, []byte(strings.Join(missing, " ")), cgroupFileMode); err != nil {
		return fmt.Errorf("platform: undetermined: subtree_control lacks %s and cannot be written: %w", strings.Join(missing, " "), err)
	}
	return nil
}

func writeCgroupLimits(dir string, c Containment) error {
	if c.ManagedOOMAvoid {
		return fmt.Errorf("platform: managed OOM preference requires the native service manager")
	}
	physical, _ := memTotalBytes()
	writes := map[string]string{}
	if c.CPUWeight > 0 {
		writes["cpu.weight"] = strconv.Itoa(c.CPUWeight)
	}
	if c.TasksMax > 0 {
		writes["pids.max"] = strconv.Itoa(c.TasksMax)
	}
	for file, value := range map[string]string{"memory.high": c.MemoryHigh, "memory.max": c.MemoryMax, "memory.swap.max": c.MemorySwapMax} {
		bytes, err := memoryCeilingBytes(value, physical)
		if err != nil {
			return err
		}
		if bytes > 0 {
			writes[file] = strconv.FormatInt(bytes, 10)
		}
	}
	for file, value := range writes {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(value), cgroupFileMode); err != nil {
			return fmt.Errorf("platform: write %s=%s: %w", file, value, err)
		}
	}
	return nil
}

// memTotalBytes reads MemTotal from /proc/meminfo.
func memTotalBytes() (int64, error) {
	file, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) >= 2 && fields[0] == "MemTotal:" {
			kb, err := strconv.ParseInt(fields[1], 10, 64)
			if err != nil {
				return 0, err
			}
			return kb * kibibyte, nil
		}
	}
	return 0, errors.New("platform: MemTotal absent from /proc/meminfo")
}

// containSelf adopts the calling pid into a new transient scope through the
// user manager's StartTransientUnit (busctl carries the PIDs property that
// systemd-run --scope cannot), and falls back to the hand-made cgroup.
func containSelf(scope string, c Containment) (ScopeRef, string, error) {
	if busctl, err := exec.LookPath("busctl"); err == nil {
		physical, _ := memTotalBytes()
		properties := [][3]string{{"PIDs", "au", "1 " + strconv.Itoa(os.Getpid())}}
		if c.Slice != "" {
			properties = append(properties, [3]string{"Slice", "s", c.Slice})
		}
		if preference := systemdOOMPreference(c); preference != "" {
			properties = append(properties, [3]string{"ManagedOOMPreference", "s", preference})
		}
		if c.CPUWeight > 0 {
			properties = append(properties, [3]string{"CPUWeight", "t", strconv.Itoa(c.CPUWeight)})
		}
		for _, ceiling := range []struct{ name, value string }{{"MemoryHigh", c.MemoryHigh}, {"MemoryMax", c.MemoryMax}, {"MemorySwapMax", c.MemorySwapMax}} {
			bytes, err := memoryCeilingBytes(ceiling.value, physical)
			if err != nil {
				return ScopeRef{Kind: ScopeKindNone}, MethodNone, err
			}
			if bytes > 0 {
				properties = append(properties, [3]string{ceiling.name, "t", strconv.FormatInt(bytes, 10)})
			}
		}
		if c.TasksMax > 0 {
			properties = append(properties, [3]string{"TasksMax", "t", strconv.Itoa(c.TasksMax)})
		}
		argv := []string{"--user", "call", "org.freedesktop.systemd1", "/org/freedesktop/systemd1", "org.freedesktop.systemd1.Manager", "StartTransientUnit", "ssa(sv)a(sa(sv))", scope + scopeSuffix, "fail", strconv.Itoa(len(properties))}
		for _, property := range properties {
			argv = append(argv, property[0], property[1])
			argv = append(argv, strings.Fields(property[2])...)
		}
		argv = append(argv, "0")
		call := exec.Command(busctl, argv...)
		call.Env = userManagerEnv(nil)
		output, err := call.CombinedOutput()
		if err != nil {
			return ScopeRef{Kind: ScopeKindNone}, MethodNone, fmt.Errorf("platform: StartTransientUnit %s: %v: %s", scope, err, strings.TrimSpace(string(output)))
		}
		deadline := time.Now().Add(scopeResolveBudget)
		for {
			if path, _ := processScope(os.Getpid()); strings.HasSuffix(path, "/"+scope+scopeSuffix) {
				return ScopeRef{Name: scope, Kind: ScopeKindCgroup, Path: path}, MethodTransientUnit, nil
			}
			if time.Now().After(deadline) {
				return ScopeRef{Kind: ScopeKindNone}, MethodNone, fmt.Errorf("platform: pid %d never landed in %s%s", os.Getpid(), scope, scopeSuffix)
			}
			time.Sleep(selfResolvePoll)
		}
	}
	dir, err := fallbackCgroupDir(c.Slice, scope)
	if err != nil {
		return ScopeRef{Kind: ScopeKindNone}, MethodNone, err
	}
	if err := writeCgroupLimits(dir, c); err != nil {
		return ScopeRef{Kind: ScopeKindNone}, MethodNone, err
	}
	if err := os.WriteFile(filepath.Join(dir, "cgroup.procs"), []byte(strconv.Itoa(os.Getpid())), cgroupFileMode); err != nil {
		return ScopeRef{Kind: ScopeKindNone}, MethodNone, fmt.Errorf("platform: move self into %s: %w", dir, err)
	}
	return ScopeRef{Name: scope, Kind: ScopeKindCgroup, Path: strings.TrimPrefix(dir, cgroupMount)}, MethodCgroupWrite, nil
}

// freezableCgroup admits only agent and test scopes; the guard is the
// difference between an authority and a footgun.
func freezableCgroup(ref ScopeRef) (string, error) {
	if ref.Kind != ScopeKindCgroup || ref.Path == "" {
		return "", fmt.Errorf("platform: %s is not a cgroup scope", ref.String())
	}
	clean := filepath.Clean(ref.Path)
	if !strings.Contains(clean, "/"+agentSlice+"/") && !strings.Contains(clean, "/"+testSlicePrefix) {
		return "", fmt.Errorf("platform: refusing to freeze %s: not under %s", clean, agentSlice)
	}
	return filepath.Join(cgroupMount, clean, "cgroup.freeze"), nil
}

func freezeScope(ref ScopeRef) error { return writeFreeze(ref, "1") }

func thawScope(ref ScopeRef) error { return writeFreeze(ref, "0") }

func writeFreeze(ref ScopeRef, value string) error {
	path, err := freezableCgroup(ref)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(value), cgroupFileMode); err != nil {
		return fmt.Errorf("platform: write %s: %w", path, err)
	}
	return nil
}

// stopScope asks the user manager to stop the scope unit, which signals every
// member and removes the cgroup. A scope placed by hand (MethodCgroupWrite) is
// not a unit the manager knows; it is ended through cgroup.kill, which the
// kernel applies to every member at once. Both paths pass the same guard as
// freezing: only an agent or test slice is ever touched.
func stopScope(ref ScopeRef) error {
	return stopScopeContext(context.Background(), ref)
}

var stopScopeManager = func(ctx context.Context, unit string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "systemctl", "--user", "stop", "--", unit)
	cmd.Env = userManagerEnv(nil)
	cmd.WaitDelay = 2 * time.Second
	return cmd.CombinedOutput()
}

func stopScopeContext(ctx context.Context, ref ScopeRef) error {
	path, err := freezableCgroup(ref)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if _, statErr := os.Stat(dir); statErr != nil {
		if os.IsNotExist(statErr) {
			// Already gone: the goal state holds.
			return nil
		}
		return fmt.Errorf("platform: stat %s: %w", dir, statErr)
	}
	unit := filepath.Base(dir)
	if strings.HasSuffix(unit, scopeSuffix) {
		output, runErr := stopScopeManager(ctx, unit)
		if runErr == nil {
			return nil
		}
		if _, statErr := os.Stat(dir); os.IsNotExist(statErr) {
			return nil
		}
		killErr := os.WriteFile(filepath.Join(dir, "cgroup.kill"), []byte("1"), cgroupFileMode)
		if killErr == nil {
			return nil
		}
		return fmt.Errorf("platform: stop %s: %w: %s; cgroup.kill: %v", unit, runErr, strings.TrimSpace(string(output)), killErr)
	}
	if killErr := os.WriteFile(filepath.Join(dir, "cgroup.kill"), []byte("1"), cgroupFileMode); killErr != nil {
		return fmt.Errorf("platform: kill %s: %w", dir, killErr)
	}
	return nil
}

func scopeFrozen(ref ScopeRef) (bool, error) {
	path, err := freezableCgroup(ref)
	if err != nil {
		return false, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	// cgroup.freeze reads back the request; cgroup.events carries the
	// effective state ("frozen 1") once every task has stopped.
	events, err := os.ReadFile(filepath.Join(filepath.Dir(path), "cgroup.events"))
	if err != nil {
		return strings.TrimSpace(string(data)) == "1", nil
	}
	for _, line := range strings.Split(string(events), "\n") {
		if fields := strings.Fields(line); len(fields) == 2 && fields[0] == "frozen" {
			return fields[1] == "1", nil
		}
	}
	return strings.TrimSpace(string(data)) == "1", nil
}

// readableCgroup resolves the directory of any cgroup a ref names. Reading
// is not freezing: freezableCgroup guards mutation to agent and test slices,
// while occupancy must be readable for the slice itself and for a supervisor
// scope, so this admits any path under the mount.
func readableCgroup(ref ScopeRef) (string, error) {
	if ref.Kind != ScopeKindCgroup || strings.TrimSpace(ref.Path) == "" {
		return "", fmt.Errorf("platform: %s is not a cgroup scope", ref.String())
	}
	// Cleaning as an absolute path collapses every traversal segment, so a
	// ref can name a cgroup inside the mount and never a path outside it.
	clean := filepath.Clean("/" + strings.TrimPrefix(filepath.Clean(ref.Path), "/"))
	return filepath.Join(cgroupMount, clean), nil
}

func scopeProcesses(ref ScopeRef) ([]int, error) {
	dir, err := readableCgroup(ref)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "cgroup.procs"))
	if err != nil {
		return nil, fmt.Errorf("platform: read cgroup.procs of %s: %w", ref.Path, err)
	}
	pids := make([]int, 0, 16)
	for _, line := range strings.Split(string(data), "\n") {
		field := strings.TrimSpace(line)
		if field == "" {
			continue
		}
		pid, convErr := strconv.Atoi(field)
		if convErr != nil {
			continue
		}
		pids = append(pids, pid)
	}
	return pids, nil
}

func scopeOccupancy(ref ScopeRef) (Occupancy, error) {
	dir, err := readableCgroup(ref)
	if err != nil {
		return Occupancy{}, err
	}
	if _, statErr := os.Stat(dir); statErr != nil {
		return Occupancy{}, fmt.Errorf("platform: read occupancy of %s: %w", ref.Path, statErr)
	}
	out := Occupancy{
		Path:             filepath.Clean("/" + strings.TrimPrefix(filepath.Clean(ref.Path), "/")),
		Tasks:            cgroupNumber(dir, "pids.current"),
		TasksMax:         cgroupNumber(dir, "pids.max"),
		TasksMaxEvents:   cgroupEvent(dir, "pids.events", "max"),
		MemoryBytes:      cgroupNumber(dir, "memory.current"),
		MemoryHighBytes:  cgroupNumber(dir, "memory.high"),
		MemoryMaxBytes:   cgroupNumber(dir, "memory.max"),
		MemoryHighEvents: cgroupEvent(dir, "memory.events", "high"),
		SwapBytes:        cgroupNumber(dir, "memory.swap.current"),
		MemoryCacheBytes: Unknown,
		CPUUsageMicros:   cgroupEvent(dir, "cpu.stat", "usage_usec"),
	}
	// Shared memory is charged as file pages but is not droppable.
	if file, shmem := cgroupEvent(dir, "memory.stat", "file"), cgroupEvent(dir, "memory.stat", "shmem"); file >= 0 && shmem >= 0 && file >= shmem {
		out.MemoryCacheBytes = file - shmem
	}
	if out.TasksMaxEvents < 0 {
		out.TasksMaxEvents = Unknown
	}
	return out, nil
}

// cgroupNumber reads a single-value cgroup file. "max" is Unlimited, an
// unreadable or unparsable file is Unknown: a ceiling that cannot be read is
// never reported as a number a bar would compare against.
func cgroupNumber(dir, name string) int64 {
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return Unknown
	}
	field := strings.TrimSpace(string(data))
	if field == "max" {
		return Unlimited
	}
	value, err := strconv.ParseInt(field, 10, 64)
	if err != nil {
		return Unknown
	}
	return value
}

// cgroupEvent reads one counter from a flat-keyed cgroup file.
func cgroupEvent(dir, name, key string) int64 {
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return Unknown
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == key {
			value, convErr := strconv.ParseInt(fields[1], 10, 64)
			if convErr != nil {
				return Unknown
			}
			return value
		}
	}
	return Unknown
}

func scopeChildren(ref ScopeRef) ([]ScopeRef, error) {
	dir, err := readableCgroup(ref)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("platform: list children of %s: %w", ref.Path, err)
	}
	parent := filepath.Clean("/" + strings.TrimPrefix(filepath.Clean(ref.Path), "/"))
	out := make([]ScopeRef, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		out = append(out, ScopeRef{
			Name: strings.TrimSuffix(entry.Name(), scopeSuffix),
			Kind: ScopeKindCgroup,
			Path: filepath.Join(parent, entry.Name()),
		})
	}
	return out, nil
}

// adoptIntoScope prefers the user manager: a transient scope started with
// PIDs= is a real unit an operator can see and stop. systemd-run cannot adopt
// a running process, so the manager is asked over its own bus. Without a
// reachable bus the pid is written into a cgroup made by hand under the
// slice, which the kernel enforces just the same; the method is reported so a
// caller can record which one happened.
//
// A system that systemd did not start (many WSL and container set-ups) has
// nobody to ask, and answers as macOS and Windows do. With systemd there, a
// failed adoption stays a failure: the process would run uncontained unnoticed.
func adoptIntoScope(spec AdoptSpec) (ScopeRef, string, error) {
	if _, err := os.Stat(systemdMark); errors.Is(err, fs.ErrNotExist) {
		return ScopeRef{Kind: ScopeKindNone}, MethodNone, ErrUnsupported
	}
	unit := spec.Scope
	if !strings.HasSuffix(unit, scopeSuffix) {
		unit += scopeSuffix
	}
	ref, managerErr := adoptThroughManager(spec, unit)
	if managerErr == nil {
		return ref, MethodSystemdRun, nil
	}
	if errors.Is(managerErr, errSystemdScopeUnitOccupied) {
		// Scope units are single-launch objects: an occupied unit cannot accept
		// another PID. Retry under a process-specific unit so the prior process
		// and its descendants remain untouched while this launch gets native
		// systemd containment.
		uniqueUnit := strings.TrimSuffix(unit, scopeSuffix) + "-p" + strconv.Itoa(spec.PID) + scopeSuffix
		if ref, err := adoptThroughManager(spec, uniqueUnit); err == nil {
			return ref, MethodSystemdRun, nil
		} else {
			managerErr = errors.Join(managerErr, fmt.Errorf("platform: retry with unique scope %s: %w", uniqueUnit, err))
		}
	}
	ref, err := adoptByCgroupWrite(spec, unit)
	if err != nil {
		return ScopeRef{Kind: ScopeKindNone}, MethodNone, errors.Join(managerErr, err)
	}
	return ref, MethodCgroupWrite, nil
}

// adoptThroughManager calls StartTransientUnit with the pid. busctl is the
// systemd package's own client, so it is present wherever the manager is.
func adoptThroughManager(spec AdoptSpec, unit string) (ScopeRef, error) {
	busctl, err := exec.LookPath("busctl")
	if err != nil {
		return ScopeRef{}, err
	}
	description := spec.Description
	if strings.TrimSpace(description) == "" {
		description = unit
	}
	properties := systemdProperties(spec.Containment)
	// Services must remain available while agents in the sibling slice shut
	// down. Every managed agent scope has an implicit After= on its slice.
	// The ordering edge does not pull in the agent slice during service start.
	propertyCount := 3 + len(properties)
	if spec.Slice == ServicesSlice {
		propertyCount++
	}
	argv := []string{
		"--user", "call", "org.freedesktop.systemd1", "/org/freedesktop/systemd1",
		"org.freedesktop.systemd1.Manager", "StartTransientUnit", "ssa(sv)a(sa(sv))",
		unit, "fail", strconv.Itoa(propertyCount),
		"Slice", "s", spec.Slice,
		"Description", "s", description,
		"PIDs", "au", "1", strconv.Itoa(spec.PID),
	}
	if spec.Slice == ServicesSlice {
		argv = append(argv, "Before", "as", "1", agentSlice)
	}
	for _, property := range properties {
		key, value, ok := strings.Cut(property, "=")
		if !ok {
			continue
		}
		argv = append(argv, key, transientPropertyType(key), value)
	}
	argv = append(argv, "0")
	ctx, cancel := context.WithTimeout(context.Background(), scopeResolveBudget)
	defer cancel()
	cmd := exec.CommandContext(ctx, busctl, argv...)
	// Native recovery workers deliberately omit login-session variables. Only
	// the manager client needs this uid's bus; do not widen the service or
	// caller environment (including its actor/authorization identity).
	cmd.Env = userManagerEnv(nil)
	cmd.WaitDelay = time.Second
	if out, runErr := cmd.CombinedOutput(); runErr != nil {
		callErr := fmt.Errorf("platform: adopt pid %d into %s: %w: %s", spec.PID, unit, runErr, strings.TrimSpace(string(out)))
		if strings.Contains(string(out), "already loaded or has a fragment file") {
			return ScopeRef{}, errors.Join(errSystemdScopeUnitOccupied, callErr)
		}
		return ScopeRef{}, callErr
	}
	ref, err := waitForSystemdScope(ctx, strings.TrimSuffix(unit, scopeSuffix), nil)
	if err != nil {
		return ScopeRef{}, fmt.Errorf("platform: the user manager reported no cgroup for %s: %w", unit, err)
	}
	return ref, nil
}

// transientPropertyType is the D-Bus signature of a unit property systemd
// accepts on a transient scope. Weights and task counts are unsigned 64-bit;
// memory ceilings are byte counts of the same width.
func transientPropertyType(key string) string {
	switch key {
	case "CPUWeight", "TasksMax", "MemoryHigh", "MemoryMax", "MemorySwapMax":
		return "t"
	default:
		return "s"
	}
}

// adoptByCgroupWrite places the pid without the manager.
func adoptByCgroupWrite(spec AdoptSpec, unit string) (ScopeRef, error) {
	slicePath := sliceCgroup(spec.Slice)
	if slicePath == "" {
		return ScopeRef{}, fmt.Errorf("platform: no cgroup for %s", spec.Slice)
	}
	dir := filepath.Join(cgroupMount, slicePath, unit)
	if mkErr := os.MkdirAll(dir, cgroupDirMode); mkErr != nil {
		return ScopeRef{}, fmt.Errorf("platform: create %s: %w", dir, mkErr)
	}
	if writeErr := writeCgroupLimits(dir, spec.Containment); writeErr != nil {
		return ScopeRef{}, writeErr
	}
	if writeErr := os.WriteFile(filepath.Join(dir, "cgroup.procs"), []byte(strconv.Itoa(spec.PID)), cgroupFileMode); writeErr != nil {
		return ScopeRef{}, fmt.Errorf("platform: move pid %d into %s: %w", spec.PID, dir, writeErr)
	}
	return ScopeRef{Name: strings.TrimSuffix(unit, scopeSuffix), Kind: ScopeKindCgroup, Path: filepath.Join(slicePath, unit)}, nil
}

func sliceCgroupPath(slice string) (string, error) {
	if path := sliceCgroup(slice); path != "" {
		return path, nil
	}
	return "", fmt.Errorf("platform: the user manager reported no cgroup for %s", slice)
}

// supportsContainment reports whether this Linux host has a usable ceiling
// primitive. Both paths in containSelf end in a cgroup v2 tree: the busctl
// route asks the user manager to make the scope, the fallback makes it by
// hand. Neither is possible without the unified hierarchy mounted, so that
// mount is the honest predicate. It deliberately does not probe the user bus:
// an unreachable bus is why containSelf falls back to the hand-made cgroup,
// not a reason to tell a caller this host cannot contain anything.
func supportsContainment() bool {
	info, err := os.Stat(filepath.Join(cgroupMount, "cgroup.controllers"))
	return err == nil && !info.IsDir()
}
