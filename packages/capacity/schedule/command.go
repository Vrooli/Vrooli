package schedule

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/platform-go"
	internalcapacity "github.com/vrooli/vrooli/internal/capacity"
	capacity "github.com/vrooli/vrooli/packages/capacity"
)

// KindCommand is the job kind whose work is a process: Job.Command.
const KindCommand = "command"

// Environment a deferred command sees, beside internalcapacity.EnvDeferred.
const (
	EnvDeferredJobID   = "VROOLI_DEFERRED_JOB_ID"
	EnvDeferredAttempt = "VROOLI_DEFERRED_ATTEMPT"
)

// ExitTryLater is EX_TEMPFAIL. A command that exits with it refused to run
// for want of capacity: the job waits again without using an attempt. `vrooli
// capacity run` exits with it on a capacity refusal.
const ExitTryLater = 75

const (
	// DefaultKillGrace is how long a stopped command's process tree has between
	// the polite stop and the forced one.
	DefaultKillGrace = 10 * time.Second
	// DefaultLimitGrace is that time when the command reached its time limit:
	// long enough to save its work.
	DefaultLimitGrace = time.Minute
)

// Process is one child process with its own process tree.
type Process struct {
	Argv   []string
	Dir    string
	Env    []string
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	// KillGrace is the time between the polite stop and the forced one when
	// ctx ends. Zero is DefaultKillGrace.
	KillGrace time.Duration
	// LimitGrace is that time when ctx ended with ErrTimeLimit. Zero is
	// DefaultLimitGrace.
	LimitGrace time.Duration
	// Unit names the tree on hosts that can hold it in a unit of its own,
	// which is what makes its memory and its end measurable. Empty runs it
	// beside the caller.
	Unit string
	// Containment is the ceiling of that unit. Zero sets none.
	Containment platform.Containment
	// GPUMemory reads GPU memory by process id. Nil measures none.
	GPUMemory func(context.Context) (map[int]int64, error)
}

func (p Process) grace(cause error) time.Duration {
	if errors.Is(cause, ErrTimeLimit) {
		if p.LimitGrace > 0 {
			return p.LimitGrace
		}
		return DefaultLimitGrace
	}
	if p.KillGrace > 0 {
		return p.KillGrace
	}
	return DefaultKillGrace
}

// Ended is how a process tree ended and the most it used.
type Ended struct {
	// Code is the exit status, 128 plus the signal for a child a signal ended,
	// and -1 when it did not end by itself.
	Code int
	// Peak is the most the tree used. A zero pool was not measured.
	Peak capacity.Demand
	// MemoryKilled says the host's kernel ended part of the tree for memory.
	MemoryKilled bool
}

// tree observes a running process tree. A host that cannot observe one still
// runs it; its peaks are then what the operating system reports at its end.
type tree interface {
	// sample reads what the tree uses now. A negative value is unknown.
	sample() (ramBytes, cpuMicros int64)
	// owns reports whether a process belongs to the tree.
	owns(pid int) bool
	// memoryKilled reads, after the tree ended, whether the kernel ended part
	// of it for memory, and forgets the tree.
	memoryKilled() bool
}

const (
	sampleInterval = 500 * time.Millisecond
	// cpuWindow is the shortest stretch a CPU peak is averaged over: a peak is
	// what the work needs for a while, not one scheduling burst.
	cpuWindow = 5 * time.Second
	// gpuSampleInterval spaces GPU readings, each of which runs a vendor tool.
	gpuSampleInterval = 5 * time.Second
)

// meter keeps the peaks of a running tree.
type meter struct {
	tree      tree
	gpu       func(context.Context) (map[int]int64, error)
	peak      capacity.Demand
	cpuAt     time.Time
	cpuMicros int64
	gpuAt     time.Time
}

func (m *meter) read(ctx context.Context, now time.Time) {
	if m.tree == nil {
		return
	}
	ram, cpu := m.tree.sample()
	m.peak.RAMBytes = max(m.peak.RAMBytes, ram)
	if cpu >= 0 {
		if m.cpuAt.IsZero() {
			m.cpuAt, m.cpuMicros = now, cpu
		} else if window := now.Sub(m.cpuAt); window >= cpuWindow {
			m.peak.CPUMilli = max(m.peak.CPUMilli, (cpu-m.cpuMicros)*1000/window.Microseconds())
			m.cpuAt, m.cpuMicros = now, cpu
		}
	}
	if m.gpu == nil || now.Sub(m.gpuAt) < gpuSampleInterval {
		return
	}
	m.gpuAt = now
	readCtx, cancel := context.WithTimeout(ctx, gpuSampleInterval)
	defer cancel()
	used, err := m.gpu(readCtx)
	if err != nil {
		return
	}
	var total int64
	for pid, bytes := range used {
		if m.tree.owns(pid) {
			total += bytes
		}
	}
	m.peak.VRAMBytes = max(m.peak.VRAMBytes, total)
}

// finish adds what the operating system reports about the ended child: its
// largest process and its CPU time, which is all there is for a tree that
// could not be observed or ended before the first reading.
func (m *meter) finish(state *os.ProcessState, elapsed time.Duration) capacity.Demand {
	if state == nil {
		return m.peak
	}
	if m.peak.RAMBytes == 0 {
		m.peak.RAMBytes = largestProcessBytes(state)
	}
	if m.peak.CPUMilli == 0 && elapsed >= time.Millisecond {
		m.peak.CPUMilli = (state.UserTime() + state.SystemTime()).Microseconds() * 1000 / elapsed.Microseconds()
	}
	return m.peak
}

// RunProcess runs a child in its own process tree (a session and process group
// on Unix, a Job Object on Windows) and returns how it ended. When ctx ends the
// whole tree is stopped, politely and then by force, and ctx's error is
// returned. When the child exits, whatever it left behind in its tree is
// stopped too: the tree is the work, and no part of it outlives the claims it
// ran under. A non-nil error means the child did not run to an exit status.
func RunProcess(ctx context.Context, p Process) (Ended, error) {
	ended := Ended{Code: -1}
	if len(p.Argv) == 0 {
		return ended, errors.New("schedule: a process needs argv")
	}
	if err := ctx.Err(); err != nil {
		return ended, err
	}
	cmd := exec.Command(p.Argv[0], p.Argv[1:]...)
	if cmd.Err != nil {
		return ended, cmd.Err
	}
	cmd.Dir, cmd.Env = p.Dir, p.Env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = p.Stdin, p.Stdout, p.Stderr
	started := time.Now()
	cmd, observed, err := startObserved(ctx, cmd, p)
	if err != nil {
		return ended, err
	}
	pid := cmd.Process.Pid
	releaseTree, treeErr := platform.AssignProcessContainment(cmd.Process)
	if treeErr != nil {
		_ = platform.SignalProcessGroup(pid, true)
		_ = cmd.Wait()
		return ended, fmt.Errorf("contain process tree: %w", treeErr)
	}
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()

	readings := &meter{tree: observed, gpu: p.GPUMemory}
	ticker := time.NewTicker(sampleInterval)
	defer ticker.Stop()
	readings.read(ctx, time.Now())

	var waitErr error
	var force <-chan time.Time
	stopping, stopped := ctx.Done(), false
	for exited := false; !exited; {
		select {
		case waitErr = <-waited:
			exited = true
		case now := <-ticker.C:
			readings.read(context.WithoutCancel(ctx), now)
		case <-stopping:
			stopping, stopped = nil, true
			_ = platform.SignalProcessGroup(pid, false)
			force = time.After(p.grace(context.Cause(ctx)))
		case <-force:
			_ = platform.SignalProcessGroup(pid, true)
		}
	}
	_ = platform.SignalProcessGroup(pid, true)
	releaseTree()
	ended.Peak = readings.finish(cmd.ProcessState, time.Since(started))
	if observed != nil {
		ended.MemoryKilled = observed.memoryKilled()
	}
	if stopped {
		return ended, ctx.Err()
	}
	var exitErr *exec.ExitError
	if waitErr == nil {
		ended.Code = 0
	} else if errors.As(waitErr, &exitErr) {
		ended.Code = exitStatus(exitErr.ProcessState)
	}
	if ended.Code < 0 {
		return ended, waitErr
	}
	return ended, nil
}

// CommandExecutor runs command jobs (KindCommand): the job's argv as a child
// process in its own process tree, stopped when the runner's context ends.
//
// The child's environment is the runner's, plus the job's explicit
// variables, plus EnvDeferred=1 (any claim the child takes for itself counts
// as deferred work and stays out of the forecast), EnvDeferredJobID and
// EnvDeferredAttempt. Its output is appended to <LogDir>/<job id>.log.
//
// Exit status 0 completes the job; ExitTryLater returns it to the queue
// without using an attempt; anything else is a failed attempt, typed by the
// evidence it left: the kernel's record of a memory kill, or what the GPU
// runtime printed. On hosts with user units each job runs in one of its own,
// so all of it is measured, and an attempt whose runner died can be found and
// stopped.
type CommandExecutor struct {
	// LogDir holds one log per job. Required.
	LogDir string
	// Environ is the runner's environment. Nil is os.Environ.
	Environ func() []string
	// KillGrace, LimitGrace, Containment and GPUMemory are passed to RunProcess.
	KillGrace   time.Duration
	LimitGrace  time.Duration
	Containment platform.Containment
	GPUMemory   func(context.Context) (map[int]int64, error)
	// UnitPrefix begins the name of each job's unit. Empty is DefaultUnitPrefix.
	// Two queues of one user need two prefixes.
	UnitPrefix string
	// Clock is a test seam for the log headers and measured seconds. Nil is
	// time.Now.
	Clock func() time.Time
}

// LogPath is where a job's output is appended.
func (e CommandExecutor) LogPath(jobID string) string {
	return filepath.Join(e.LogDir, safeFileName(jobID)+".log")
}

// DefaultUnitPrefix begins the unit names of the host queue's jobs.
const DefaultUnitPrefix = "vrooli-deferred"

// unit is a job's unit name. It is the same for every attempt, so the host
// itself refuses to run two of them at once.
func (e CommandExecutor) unit(jobID string) string {
	prefix := e.UnitPrefix
	if prefix == "" {
		prefix = DefaultUnitPrefix
	}
	digest := sha256.Sum256([]byte(jobID))
	return prefix + "-" + hex.EncodeToString(digest[:12])
}

// StopLeftover implements LeftoverStopper.
func (e CommandExecutor) StopLeftover(ctx context.Context, jobID string) error {
	return stopUnit(ctx, e.unit(jobID))
}

// Execute implements Executor.
func (e CommandExecutor) Execute(ctx context.Context, job Job) (Result, error) {
	if job.Command == nil || len(job.Command.Argv) == 0 {
		return Result{}, fmt.Errorf("job %s has no command", job.ID)
	}
	if strings.TrimSpace(e.LogDir) == "" {
		return Result{}, errors.New("command executor has no log directory")
	}
	if err := os.MkdirAll(e.LogDir, 0o755); err != nil {
		return Result{}, fmt.Errorf("prepare deferred log directory: %w", err)
	}
	log, err := os.OpenFile(e.LogPath(job.ID), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return Result{}, fmt.Errorf("open deferred job log: %w", err)
	}
	defer log.Close()

	now := time.Now
	if e.Clock != nil {
		now = e.Clock
	}
	started := now()
	var gpu func(context.Context) (map[int]int64, error)
	if job.Demand.VRAMBytes > 0 {
		gpu = e.GPUMemory
	}
	begins := int64(0)
	if info, err := log.Stat(); err == nil {
		begins = info.Size()
	}
	fmt.Fprintf(log, "== %s attempt %d: %s\n", started.UTC().Format(time.RFC3339), job.Attempts, strings.Join(job.Command.Argv, " "))
	ended, runErr := RunProcess(ctx, Process{
		Argv: job.Command.Argv, Dir: job.Command.Dir, Env: e.environment(job),
		Stdout: log, Stderr: log, KillGrace: e.KillGrace, LimitGrace: e.LimitGrace,
		Unit: e.unit(job.ID), Containment: e.Containment, GPUMemory: gpu,
	})
	code := ended.Code
	elapsed := now().Sub(started).Seconds()
	result := Result{ActualSeconds: elapsed, Peak: ended.Peak}
	switch {
	case runErr != nil:
		fmt.Fprintf(log, "== %s stopped after %.1fs: %v\n", now().UTC().Format(time.RFC3339), elapsed, stopReason(ctx, runErr))
		return result, runErr
	case code == 0:
		fmt.Fprintf(log, "== %s exit 0 after %.1fs\n", now().UTC().Format(time.RFC3339), elapsed)
		return result, nil
	case code == ExitTryLater:
		fmt.Fprintf(log, "== %s exit %d after %.1fs: refused for capacity, waiting again\n", now().UTC().Format(time.RFC3339), code, elapsed)
		return result, TryLater(fmt.Sprintf("exit %d", code))
	default:
		fmt.Fprintf(log, "== %s exit %d after %.1fs\n", now().UTC().Format(time.RFC3339), code, elapsed)
		failure := &FailureError{Kind: FailureCommand, ExitCode: &code, Detail: fmt.Sprintf("exit status %d (log %s)", code, e.LogPath(job.ID))}
		switch {
		case ended.MemoryKilled:
			failure.Kind = FailureOutOfMemory
			failure.Detail = fmt.Sprintf("the computer ran out of memory for it: it was ended after using at least %s (log %s)", bytesText(ended.Peak.RAMBytes), e.LogPath(job.ID))
		case gpuMemoryMessage(readTail(e.LogPath(job.ID), begins)):
			failure.Kind = FailureOutOfGPUMemory
			failure.Detail = "the graphics card ran out of memory for it: " + failure.Detail
		}
		return result, failure
	}
}

func stopReason(ctx context.Context, err error) error {
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	return err
}

func bytesText(n int64) string {
	if n <= 0 {
		return "an unknown amount"
	}
	return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
}

// tailKept is how much of an attempt's output is read for why it gave up.
const tailKept = 16 << 10

// Tail is the end of what a job printed, across its attempts. Empty when there
// is no log.
func (e CommandExecutor) Tail(jobID string) string { return readTail(e.LogPath(jobID), 0) }

// readTail reads the end of what one attempt wrote. The command writes to the
// file itself: a pipe would keep the runner waiting for any process that
// outlives the command.
func readTail(path string, begins int64) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return ""
	}
	raw, err := io.ReadAll(io.NewSectionReader(file, max(begins, info.Size()-tailKept), tailKept))
	if err != nil {
		return ""
	}
	return string(raw)
}

// gpuMemoryMessages are what GPU runtimes print when an allocation does not
// fit: CUDA and PyTorch, Metal, Vulkan, HIP, Blender's Cycles and llama.cpp.
var gpuMemoryMessages = []string{
	"cuda out of memory", "cuda error: out of memory", "cuda_error_out_of_memory", "cudaerrormemoryallocation",
	"torch.outofmemoryerror", "torch.cuda.outofmemoryerror", "mps backend out of memory",
	"kiogpucommandbuffercallbackerroroutofmemory", "hip out of memory", "hiperroroutofmemory",
	"vk_error_out_of_device_memory", "system is out of gpu memory", "unable to allocate cuda",
	"failed to allocate cuda", "ggml_gallocr_reserve_n: failed to allocate cuda", "ggml_metal_buffer_type_alloc_buffer: error",
}

func gpuMemoryMessage(output string) bool {
	output = strings.ToLower(output)
	return slices.ContainsFunc(gpuMemoryMessages, func(message string) bool { return strings.Contains(output, message) })
}

// environment is the runner's environment, then the job's explicit variables
// in key order, then the deferred-work markers. Later entries win.
func (e CommandExecutor) environment(job Job) []string {
	environ := os.Environ
	if e.Environ != nil {
		environ = e.Environ
	}
	env := append([]string(nil), environ()...)
	keys := make([]string, 0, len(job.Command.Env))
	for key := range job.Command.Env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		env = append(env, key+"="+job.Command.Env[key])
	}
	return append(env,
		internalcapacity.EnvDeferred+"=1",
		EnvDeferredJobID+"="+job.ID,
		EnvDeferredAttempt+"="+strconv.Itoa(job.Attempts),
	)
}

// safeFileName keeps a job id usable as one path element.
func safeFileName(id string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			return r
		}
		return '_'
	}, id)
}
