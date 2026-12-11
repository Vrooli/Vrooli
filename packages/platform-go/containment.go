package platform

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Session containment: every coding-agent session is born inside a ceiling.
//
// ContainedCommand builds a command whose process tree lives under
// Containment on the running platform, ContainSelf moves the calling process
// into such a ceiling before it replaces its image, and FreezeScope /
// ThawScope pause and resume a tree by its ScopeRef. Each platform body is
// selected by build tag; the vocabulary and the ScopeRef grammar are shared
// so a scope minted on one host is a string every other component can read.
//
// Platform evidence: Linux is host-verified (systemd scopes, cgroup v2). The
// macOS body (rlimit shim + process group) and the Windows body (Job Object
// quotas) are compile- and fixture-verified only.

// Scope kinds name the native tree primitive a ScopeRef points at.
const (
	ScopeKindNative       = "native" // Versioned launchd/SCM owner identity; not a numeric process group.
	ScopeKindCgroup       = "cgroup" // Linux: a cgroup v2 path under /sys/fs/cgroup
	ScopeKindProcessGroup = "pgid"   // macOS: a process group id
	ScopeKindJob          = "job"    // Windows: a Job Object, identified by its root pid
	ScopeKindNone         = "none"   // no containment primitive was applied
)

// Containment methods report how a tree was contained, for lease rows and
// readiness evidence.
const (
	MethodSystemdRun    = "systemd-run"    // Linux: systemd-run --user --scope
	MethodTransientUnit = "transient-unit" // Linux: StartTransientUnit adopting an existing pid
	MethodCgroupWrite   = "cgroup-write"   // Linux without systemd-run: a hand-made cgroup
	MethodRlimitShim    = "rlimit-shim"    // macOS: setrlimit through the rlimit-exec shim
	MethodJob           = "job"            // Windows: a Job Object with quotas
	MethodNone          = "none"
)

// ScopeRef identifies a contained process tree.
type ScopeRef struct {
	Name string
	Kind string
	Path string
	PID  int
}

// String renders the ref as "<kind>:<identity>"; ParseScopeRef reads it back.
func (r ScopeRef) String() string {
	switch r.Kind {
	case ScopeKindCgroup, ScopeKindNative:
		return r.Kind + ":" + r.Path
	case ScopeKindProcessGroup, ScopeKindJob:
		return r.Kind + ":" + strconv.Itoa(r.PID)
	default:
		return ScopeKindNone
	}
}

// ParseScopeRef reads a ScopeRef rendered by String.
func ParseScopeRef(value string) (ScopeRef, error) {
	value = strings.TrimSpace(value)
	if value == "" || value == ScopeKindNone {
		return ScopeRef{Kind: ScopeKindNone}, nil
	}
	kind, rest, ok := strings.Cut(value, ":")
	if !ok {
		return ScopeRef{}, fmt.Errorf("platform: scope ref %q has no kind", value)
	}
	switch kind {
	case ScopeKindNative:
		cut := strings.LastIndex(rest, "/")
		if cut < 1 {
			return ScopeRef{}, fmt.Errorf("platform: invalid native scope %q", rest)
		}
		domain, name := rest[:cut], rest[cut+1:]
		validDomain := domain == "system" || domain == "scm" || domain == "operator"
		if uid, ok := strings.CutPrefix(domain, "user/"); ok {
			id, err := strconv.ParseUint(uid, 10, 32)
			validDomain = err == nil && id > 0 && strconv.FormatUint(id, 10) == uid
		}
		if !validDomain || name == "" || len(name) > 256 || strings.ContainsAny(name, "/\\\x00\r\n\t ") {
			return ScopeRef{}, fmt.Errorf("platform: invalid native scope %q", rest)
		}
		return ScopeRef{Kind: kind, Path: rest}, nil
	case ScopeKindCgroup:
		if !strings.HasPrefix(rest, "/") {
			return ScopeRef{}, fmt.Errorf("platform: cgroup scope %q is not an absolute path", rest)
		}
		return ScopeRef{Kind: kind, Path: rest}, nil
	case ScopeKindProcessGroup, ScopeKindJob:
		pid, err := strconv.Atoi(rest)
		if err != nil || pid <= 0 {
			return ScopeRef{}, fmt.Errorf("platform: %s scope %q is not a pid", kind, rest)
		}
		return ScopeRef{Kind: kind, PID: pid}, nil
	default:
		return ScopeRef{}, fmt.Errorf("platform: unknown scope kind %q", kind)
	}
}

// ContainedSpec describes a process to start inside a ceiling.
type ContainedSpec struct {
	Path   string
	Args   []string
	Env    []string
	Dir    string
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	// Scope is the unit name of the tree ("vrooli-agent-<id>").
	Scope       string
	Containment Containment
}

// Contained is a command wrapped in its platform's containment primitive.
type Contained struct {
	Cmd          *exec.Cmd
	Method       string
	Scope        ScopeRef
	cleanup      func()
	after        func(*Contained) error
	afterContext func(context.Context, *Contained) error
}

// ContainedCommand builds the command for spec on this platform. Start it
// through Contained.Start so the post-start step (a cgroup write, a Job
// assignment) runs and Scope is filled.
func ContainedCommand(spec ContainedSpec) (*Contained, error) {
	if strings.TrimSpace(spec.Path) == "" {
		return nil, errors.New("platform: contained command needs a path")
	}
	if strings.TrimSpace(spec.Scope) == "" {
		return nil, errors.New("platform: contained command needs a scope name")
	}
	if err := spec.Containment.validate(spec.Scope); err != nil {
		return nil, err
	}
	return containedCommand(spec)
}

func containedExecCommand(path string, args []string, spec ContainedSpec) *exec.Cmd {
	cmd := exec.Command(path, args...)
	cmd.Env, cmd.Dir = spec.Env, spec.Dir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = spec.Stdin, spec.Stdout, spec.Stderr
	return cmd
}

// Start starts the command and applies the containment step that must
// follow a start on this platform.
func (c *Contained) Start() error {
	if c == nil || c.Cmd == nil {
		return errors.New("platform: nil contained command")
	}
	if err := c.Cmd.Start(); err != nil {
		return err
	}
	if c.after != nil {
		return c.after(c)
	}
	return nil
}

// ErrContainmentCleanupUnverified means the owned root was reaped but a usable
// scope identity was not acquired or its descendant exit could not be proved.
var ErrContainmentCleanupUnverified = errors.New("contained process descendant cleanup is unverified")

// StartContext gives context-aware platform adapters a bounded acquisition
// path. On post-spawn failure, cleanup remains at this shared owner boundary.
func (c *Contained) StartContext(ctx context.Context) error {
	if c == nil || c.Cmd == nil {
		return errors.New("platform: nil contained command")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := c.Cmd.Start(); err != nil {
		return err
	}
	var err error
	if c.afterContext != nil {
		err = c.afterContext(ctx, c)
	} else if err = ctx.Err(); err == nil && c.after != nil {
		err = c.after(c)
	}
	if err == nil {
		return nil
	}
	return errors.Join(err, cleanupFailedContainmentStart(c))
}

func cleanupFailedContainmentStart(c *Contained) error {
	cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var scopeErr error
	if (c.Scope.Kind == "" || c.Scope.Kind == ScopeKindNone) && c.afterContext != nil {
		// Cancellation may have interrupted scope discovery after the child
		// was placed. Resolve under the cleanup budget, then require the exact
		// spawned root to belong to that scope before stopping descendants.
		resolve, stopResolve := context.WithTimeout(cleanup, time.Second)
		resolveErr := c.afterContext(resolve, c)
		stopResolve()
		if resolveErr == nil && c.Scope.Kind == ScopeKindCgroup {
			path, err := ProcessScope(c.Cmd.Process.Pid)
			if err != nil || path != c.Scope.Path {
				resolveErr = errors.Join(err, errors.New("spawned root scope ownership was not confirmed"))
			}
		} else if resolveErr == nil {
			resolveErr = errors.New("interrupted containment has no verifiable root scope")
		}
		if resolveErr != nil {
			c.Scope = ScopeRef{Kind: ScopeKindNone}
			scopeErr = errors.Join(ErrContainmentCleanupUnverified, resolveErr)
		}
	}
	if c.Scope.Kind == "" || c.Scope.Kind == ScopeKindNone {
		scopeErr = errors.Join(scopeErr, ErrContainmentCleanupUnverified)
	} else {
		scopeErr = StopScopeContext(cleanup, c.Scope)
		if scopeErr == nil {
			scopeErr = WaitScopeEmpty(cleanup, c.Scope)
		}
		if scopeErr != nil {
			scopeErr = errors.Join(ErrContainmentCleanupUnverified, scopeErr)
		}
	}
	// This is the exact root handle created above. Never choose a process by
	// executable name or infer a descendant scope from the caller's cgroup.
	if e := c.Cmd.Process.Kill(); e != nil && !errors.Is(e, os.ErrProcessDone) {
		scopeErr = errors.Join(scopeErr, e)
	}
	if c.Cmd.WaitDelay == 0 {
		c.Cmd.WaitDelay = 2 * time.Second
	}
	done := make(chan error, 1)
	go func() { done <- c.Cmd.Wait() }()
	select {
	case <-done:
	case <-cleanup.Done():
		scopeErr = errors.Join(scopeErr, ErrContainmentCleanupUnverified, cleanup.Err())
	}
	return scopeErr
}

// Release frees what containment allocated: an empty fallback cgroup, a Job
// handle. It never signals the tree.
func (c *Contained) Release() {
	if c != nil && c.cleanup != nil {
		c.cleanup()
		c.cleanup = nil
	}
}

// ContainSelf moves the calling process into a ceiling named scope. It is
// the exec-replace branch of a launcher: the limits survive the exec that
// follows, so the agent that replaces the launcher is born contained.
func ContainSelf(scope string, containment Containment) (ScopeRef, string, error) {
	if strings.TrimSpace(scope) == "" {
		return ScopeRef{Kind: ScopeKindNone}, MethodNone, errors.New("platform: contain self needs a scope name")
	}
	if err := containment.validate(scope); err != nil {
		return ScopeRef{Kind: ScopeKindNone}, MethodNone, err
	}
	return containSelf(scope, containment)
}

// SupportsContainment reports whether this host has a native primitive for
// placing a process tree under a ceiling. It answers a different question
// from a failed call: false means "no ceiling exists on this platform", so a
// caller must not treat an uncontained session as a defect, while a failure
// on a host that reports true is a real regression a caller should surface.
// Callers that only need to know why one attempt failed should test
// errors.Is(err, ErrUnsupported) instead; this query exists so a caller can
// decide before it launches, and so a readiness surface can state the
// platform's honest capability without provoking a launch.
//
// The evidence caveat in this file's header applies here too: Linux is
// host-verified, macOS and Windows are compile- and fixture-verified only, so
// true on those platforms asserts that a primitive is implemented, not that
// it has been observed containing a real tree.
func SupportsContainment() bool { return supportsContainment() }

// FreezeScope pauses every task in the tree: cgroup.freeze on Linux,
// SIGSTOP to the process group on macOS, Job termination on Windows (where
// no pause primitive spans a tree; documented, fixture-verified). It refuses
// a Linux cgroup that is not under an agent or test slice so a supervisor or
// a resource can never be frozen through it.
func FreezeScope(ref ScopeRef) error { return freezeScope(ref) }

// ThawScope reverses FreezeScope.
func ThawScope(ref ScopeRef) error { return thawScope(ref) }

// ScopeFrozen reports whether the tree is currently paused.
func ScopeFrozen(ref ScopeRef) (bool, error) { return scopeFrozen(ref) }

// StopScope ends every process in a contained tree and releases the tree.
// On Linux the user manager stops the transient scope (SIGTERM, then SIGKILL
// after the unit's stop timeout); a scope made by hand without the manager is
// ended through cgroup.kill. Like FreezeScope it refuses a cgroup that is not
// under an agent or test slice, so a supervisor, a resource or the operator's
// desktop can never be stopped through it.
//
// macOS (a process group) and Windows (a Job Object) return ErrUnsupported:
// neither body is host-verified, and a reaper must report "unsupported"
// rather than believe a tree it never touched is gone. A future adapter
// signals the group (macOS) or terminates the Job (Windows) behind this same
// call.
func StopScope(ref ScopeRef) error { return stopScope(ref) }

// StopScopeContext preserves StopScope's ownership guards and bounds the
// Linux user-manager command by ctx. A timed-out manager request still attempts
// the guarded cgroup.kill fallback. It never targets a scope by process name.
// The compatibility StopScope entrypoint retains its existing behavior.
func StopScopeContext(ctx context.Context, ref ScopeRef) error {
	return stopScopeContext(ctx, ref)
}

// WaitScopeEmpty verifies descendant exit after a stop request. A successful
// manager request or cgroup.kill write can precede removal of the final task.
// Read failures never establish quiescence, and the caller supplies the bound.
func WaitScopeEmpty(ctx context.Context, ref ScopeRef) error {
	for {
		pids, err := ScopeProcessesContext(ctx, ref)
		if err != nil {
			return err
		}
		if len(pids) == 0 {
			return nil
		}
		timer := time.NewTimer(10 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// sizeSuffixes are systemd's binary size suffixes.
var sizeSuffixes = map[string]int64{"K": kibibyte, "M": kibibyte * kibibyte, "G": kibibyte * kibibyte * kibibyte, "T": kibibyte * kibibyte * kibibyte * kibibyte}

const (
	kibibyte      = 1 << 10
	percentWhole  = 100
	neutralWeight = 100
	niceMin       = -20
	niceMax       = 19
	// Nice scale below and above the neutral share (see the weight table).
	niceScaleBelowNeutral = 10.0
	niceScaleAboveNeutral = 2.5
)

// Task Scheduler priorities (0 most urgent, 7 default, 10 least).
const (
	taskPriorityUrgent  = 2
	taskPriorityHigh    = 4
	taskPriorityRaised  = 5
	taskPriorityDefault = 7
	taskPriorityLowered = 8
	taskPriorityLow     = 9
	// niceLoweredCeiling is the nice value above which a session is merely
	// lowered rather than put at the bottom of the queue.
	niceLoweredCeiling = 5
)

// parseMemoryCeiling reads systemd's memory syntax: a percentage ("50%") or
// an absolute size with an optional K/M/G/T suffix. It returns the value
// (percent or bytes) and whether it is a percentage.
func parseMemoryCeiling(value string) (int64, bool, error) {
	value = strings.TrimSpace(value)
	if value == "" || value == "infinity" {
		return 0, false, nil
	}
	if percent, ok := strings.CutSuffix(value, "%"); ok {
		n, err := strconv.ParseInt(strings.TrimSpace(percent), 10, 64)
		if err != nil || n <= 0 || n > percentWhole {
			return 0, true, fmt.Errorf("%q is not a percentage between 1 and 100", value)
		}
		return n, true, nil
	}
	multiplier := int64(1)
	number := value
	if last := value[len(value)-1]; last < '0' || last > '9' {
		factor, ok := sizeSuffixes[strings.ToUpper(string(last))]
		if !ok {
			return 0, false, fmt.Errorf("%q has an unknown size suffix", value)
		}
		multiplier = factor
		number = value[:len(value)-1]
	}
	n, err := strconv.ParseInt(strings.TrimSpace(number), 10, 64)
	if err != nil || n <= 0 {
		return 0, false, fmt.Errorf("%q is not a size", value)
	}
	return n * multiplier, false, nil
}

// memoryCeilingBytes resolves a ceiling to bytes against the host's physical
// memory when it is a percentage.
func memoryCeilingBytes(value string, physical int64) (int64, error) {
	n, percent, err := parseMemoryCeiling(value)
	if err != nil || n == 0 {
		return 0, err
	}
	if !percent {
		return n, nil
	}
	if physical <= 0 {
		return 0, fmt.Errorf("platform: cannot resolve %s without the host's memory size", value)
	}
	return physical * n / percentWhole, nil
}

// Weight mapping. systemd's CPUWeight is a share (100 neutral, 400 four
// times the share, 50 half). Off systemd the closest lever is a priority
// band, so the same weight renders through one monotone table:
//
//	CPUWeight   nice (launchd)   Task Scheduler priority
//	   50            10                  9
//	  100             0                  7
//	  200            -3                  5
//	  400            -5                  4
//	 1000            -8                  4
//	 4000           -13                  2
//
// Below the neutral weight nice = -10*log2(weight/100) (half the share is
// nice 10); above it nice = -2.5*log2(weight/100) (four times the share is
// nice -5), both rounded half away from zero and clamped to -20..19.
func niceForWeight(weight int) int {
	if weight <= 0 {
		return 0
	}
	ratio := math.Log2(float64(weight) / neutralWeight)
	scale := niceScaleBelowNeutral
	if ratio > 0 {
		scale = niceScaleAboveNeutral
	}
	return min(max(int(math.Round(-scale*ratio)), niceMin), niceMax)
}

// windowsPriorityForWeight maps the same weight onto Task Scheduler's 0..10
// priority (lower is more urgent; 7 is the scheduler's default).
func windowsPriorityForWeight(weight int) int {
	switch nice := niceForWeight(weight); {
	case nice <= -10:
		return taskPriorityUrgent
	case nice <= -5:
		return taskPriorityHigh
	case nice <= -3:
		return taskPriorityRaised
	case nice <= 0:
		return taskPriorityDefault
	case nice <= niceLoweredCeiling:
		return taskPriorityLowered
	default:
		return taskPriorityLow
	}
}

// Occupancy is how full a ceiling is. The plan that introduced containment
// gave every ceiling a limit and no reading, so a slice could reach its task
// ceiling with every host-level bar green and the first symptom an unrelated
// component's startup error. Occupancy is the missing reading: it is
// observability only, never a mutation, so it admits any cgroup path.
//
// A limit field is Unlimited when the platform reports no ceiling; a current
// field is Unknown when the platform does not expose it.
type Occupancy struct {
	// Path is the cgroup path (Linux) or the native tree identity read.
	Path string
	// Tasks and TasksMax are the pids controller's current and maximum.
	Tasks    int64
	TasksMax int64
	// TasksMaxEvents counts task-creation denials in this tree (pids.events/max
	// on Linux), or Unknown when the counter is unavailable.
	TasksMaxEvents int64
	// Memory readings are bytes.
	MemoryBytes     int64
	MemoryHighBytes int64
	MemoryMaxBytes  int64
	// MemoryHighEvents counts throttle events since boot: a large and
	// growing count is sustained reclaim pressure inside the ceiling, which
	// no host-level bar sees.
	MemoryHighEvents int64
	// SwapBytes is the tree's swap use (memory.swap.current on Linux), or
	// Unknown where the platform does not expose it.
	SwapBytes int64
	// MemoryCacheBytes is the part of MemoryBytes that is file cache the
	// kernel drops under pressure (memory.stat file minus shmem on Linux).
	// The rest of MemoryBytes cannot be dropped without swapping.
	MemoryCacheBytes int64
	// CPUUsageMicros is the CPU time the tree has used since it was created,
	// in microseconds (cpu.stat usage_usec on Linux). Two readings a known
	// time apart give a rate.
	CPUUsageMicros int64
}

const (
	// Unlimited is a ceiling the platform reports as absent ("max").
	Unlimited int64 = -1
	// Unknown is a reading the platform does not expose.
	Unknown int64 = -2
)

// TaskSaturation is the fraction of the task ceiling in use, or
// SaturationUnknown when either side is missing. A caller compares it with a
// bar; it never decides on its own.
func (o Occupancy) TaskSaturation() float64 {
	return saturation(o.Tasks, o.TasksMax)
}

// MemorySaturation is the fraction of the hard memory ceiling in use.
func (o Occupancy) MemorySaturation() float64 {
	return saturation(o.MemoryBytes, o.MemoryMaxBytes)
}

// SaturationUnknown is returned when a reading or its ceiling is missing.
// It is negative so a threshold comparison never reads it as saturated.
const SaturationUnknown = -1.0

func saturation(current, limit int64) float64 {
	if current < 0 || limit <= 0 {
		return SaturationUnknown
	}
	return float64(current) / float64(limit)
}

// ScopeOccupancy reads how full one contained tree's ceilings are.
func ScopeOccupancy(ref ScopeRef) (Occupancy, error) { return scopeOccupancy(ref) }

// ScopeProcesses lists the process ids the native tree holds. Membership is
// the tree's own answer: a caller must never find a session's processes by
// matching a command line.
func ScopeProcesses(ref ScopeRef) ([]int, error) { return scopeProcesses(ref) }

// ScopeProcessesContext additionally verifies the gone state of a collected
// Linux test/agent scope: both its cgroup directory and active unit must be gone.
// Missing membership files alone are never interpreted as empty membership.
func ScopeProcessesContext(ctx context.Context, ref ScopeRef) ([]int, error) {
	return scopeProcessesContext(ctx, ref)
}

// ScopeChildren lists the contained trees nested directly inside one. On
// Linux these are the child cgroups: the session scopes a slice holds.
func ScopeChildren(ref ScopeRef) ([]ScopeRef, error) { return scopeChildren(ref) }

// AdoptIntoScope moves an already-started process into its own scope under a
// slice, without signalling it. The kernel moves a task between cgroups with
// no restart, so a service started as the child of whatever shell invoked it
// does not have to inherit that shell's ceiling.
//
// It exists because a scope outlives the process that minted it: a scenario
// server started from inside an agent session kept that session's scope alive
// after the agent exited, and its tasks and memory stayed charged to the
// agent slice for as long as it ran. Placement at birth is the fix; this is
// the seam that performs it. The kernel moves only the named process, never
// its existing children, so a caller placing a process it started holds it
// before exec (StartHeld) and adopts it before the target can fork.
func AdoptIntoScope(spec AdoptSpec) (ScopeRef, string, error) {
	if spec.PID <= 0 {
		return ScopeRef{Kind: ScopeKindNone}, MethodNone, fmt.Errorf("platform: adopt needs a pid")
	}
	if strings.TrimSpace(spec.Scope) == "" || strings.TrimSpace(spec.Slice) == "" {
		return ScopeRef{Kind: ScopeKindNone}, MethodNone, fmt.Errorf("platform: adopt needs a scope and a slice")
	}
	return adoptIntoScope(spec)
}

// AdoptSpec names the process to place and where to put it.
type AdoptSpec struct {
	PID   int
	Scope string
	Slice string
	// Description is what the unit calls itself to an operator reading
	// systemctl; an empty description is the scope name.
	Description string
	// Containment is the ceiling the new scope carries. A zero value
	// inherits the slice's.
	Containment Containment
}

// ServicesSlice is where long-running scenario and resource services belong:
// a slice of their own, sibling to the agent slice, so a service's lifetime
// is never tied to the session that happened to start it.
const ServicesSlice = "vrooli-services.slice"

// SliceCgroup resolves the cgroup path of a slice, so a caller can read what
// the slice holds without knowing how the native manager lays it out.
func SliceCgroup(slice string) (string, error) { return sliceCgroupPath(slice) }
