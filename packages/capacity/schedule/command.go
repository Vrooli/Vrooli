package schedule

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/platform-go"
	internalcapacity "github.com/vrooli/vrooli/internal/capacity"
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

// DefaultKillGrace is how long a stopped command's process tree has between
// the polite stop and the forced one.
const DefaultKillGrace = 10 * time.Second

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
}

// RunProcess runs a child in its own process tree (a session and process group
// on Unix, a Job Object on Windows) and returns its exit status. When ctx ends
// the whole tree is stopped, politely and then by force, and ctx's error is
// returned. When the child exits, whatever it left behind in its tree is
// stopped too: the tree is the work, and no part of it outlives the claims it
// ran under. A non-nil error means the child did not run to an exit status.
func RunProcess(ctx context.Context, p Process) (int, error) {
	if len(p.Argv) == 0 {
		return -1, errors.New("schedule: a process needs argv")
	}
	cmd := exec.Command(p.Argv[0], p.Argv[1:]...)
	cmd.Dir, cmd.Env = p.Dir, p.Env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = p.Stdin, p.Stdout, p.Stderr
	cmd.SysProcAttr = platform.DetachedProcessAttrs()
	if err := ctx.Err(); err != nil {
		return -1, err
	}
	if err := cmd.Start(); err != nil {
		return -1, err
	}
	pid := cmd.Process.Pid
	releaseTree, treeErr := platform.AssignProcessContainment(cmd.Process)
	if treeErr != nil {
		_ = platform.SignalProcessGroup(pid, true)
		_ = cmd.Wait()
		return -1, fmt.Errorf("contain process tree: %w", treeErr)
	}
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()

	var waitErr error
	select {
	case waitErr = <-waited:
	case <-ctx.Done():
		grace := p.KillGrace
		if grace <= 0 {
			grace = DefaultKillGrace
		}
		_ = platform.SignalProcessGroup(pid, false)
		select {
		case <-waited:
		case <-time.After(grace):
			_ = platform.SignalProcessGroup(pid, true)
			<-waited
		}
		_ = platform.SignalProcessGroup(pid, true)
		releaseTree()
		return -1, ctx.Err()
	}
	_ = platform.SignalProcessGroup(pid, true)
	releaseTree()
	if waitErr == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) && exitErr.ExitCode() >= 0 {
		return exitErr.ExitCode(), nil
	}
	return -1, waitErr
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
// without using an attempt; anything else is a failed attempt.
type CommandExecutor struct {
	// LogDir holds one log per job. Required.
	LogDir string
	// Environ is the runner's environment. Nil is os.Environ.
	Environ func() []string
	// KillGrace is passed to RunProcess.
	KillGrace time.Duration
	// Clock is a test seam for the log headers and measured seconds. Nil is
	// time.Now.
	Clock func() time.Time
}

// LogPath is where a job's output is appended.
func (e CommandExecutor) LogPath(jobID string) string {
	return filepath.Join(e.LogDir, safeFileName(jobID)+".log")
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
	fmt.Fprintf(log, "== %s attempt %d: %s\n", started.UTC().Format(time.RFC3339), job.Attempts, strings.Join(job.Command.Argv, " "))
	code, runErr := RunProcess(ctx, Process{
		Argv: job.Command.Argv, Dir: job.Command.Dir, Env: e.environment(job),
		Stdout: log, Stderr: log, KillGrace: e.KillGrace,
	})
	elapsed := now().Sub(started).Seconds()
	result := Result{ActualSeconds: elapsed}
	switch {
	case runErr != nil:
		fmt.Fprintf(log, "== %s stopped after %.1fs: %v\n", now().UTC().Format(time.RFC3339), elapsed, runErr)
		return result, runErr
	case code == 0:
		fmt.Fprintf(log, "== %s exit 0 after %.1fs\n", now().UTC().Format(time.RFC3339), elapsed)
		return result, nil
	case code == ExitTryLater:
		fmt.Fprintf(log, "== %s exit %d after %.1fs: refused for capacity, waiting again\n", now().UTC().Format(time.RFC3339), code, elapsed)
		return result, TryLater(fmt.Sprintf("exit %d", code))
	default:
		fmt.Fprintf(log, "== %s exit %d after %.1fs\n", now().UTC().Format(time.RFC3339), code, elapsed)
		return result, fmt.Errorf("exit status %d (log %s)", code, e.LogPath(job.ID))
	}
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
