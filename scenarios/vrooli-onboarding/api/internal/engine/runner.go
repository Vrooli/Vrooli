package engine

import (
	"slices"

	readinessdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/readiness"

	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/checkup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

// The apply run is owned by a process of its own.
//
// Applying a selection starts scenarios, and a started scenario can restart
// this API -- vrooli-onboarding is a scenario like any other, it appears in its
// own selection closure, and other scenarios declare it as a startup
// dependency. While the executor ran inside the API's own process that was
// unsurvivable: the process was stopped part-way through its own apply, the run
// stayed "applying" forever with no one advancing it, every remaining item was
// silently skipped, and the person's screen lost the API it was asking
// moments after answering a consent prompt.
//
// Guarding the paths that lead to a restart is the wrong shape of fix. There is
// more than one, they behave differently, and each guard only patches the path
// it names. The invariant to restore is simpler: a long-running host mutation
// must not live inside a process that the mutation is allowed to restart. So
// the API accepts the run, writes it down, and hands it to a detached process;
// the API then only ever reads run state back. Restarting the API becomes an
// ordinary event that a screen reconnects across, rather than the end of the
// run.

// applyRunnerFlag is the argument that puts this binary into runner mode
// instead of server mode.
const applyRunnerFlag = "--apply-run"

// RunnerRequest reports the run this process was asked to execute.
// Returns false for a normal server start.
func RunnerRequest(args []string) (string, bool) {
	for i, arg := range args {
		switch {
		case arg == applyRunnerFlag:
			if i+1 < len(args) {
				return strings.TrimSpace(args[i+1]), true
			}
			return "", true
		case strings.HasPrefix(arg, applyRunnerFlag+"="):
			return strings.TrimSpace(strings.TrimPrefix(arg, applyRunnerFlag+"=")), true
		}
	}
	return "", false
}

// Run executes one persisted run and returns. It is the whole of
// runner mode: no listener, no router, no background services.
func Run(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%s requires an apply run id", applyRunnerFlag)
	}
	lockPath, err := applyRunnerLockPath(id)
	if err != nil {
		return fmt.Errorf("resolve apply runner lock: %w", err)
	}
	release, acquired, err := tryClaimApplyRunner(lockPath)
	if err != nil {
		return fmt.Errorf("claim apply runner: %w", err)
	}
	if !acquired {
		// A replay may start another detached process before the first has
		// published its PID. Exit quietly instead of holding one waiter per
		// retry for the lifetime of a long apply.
		return nil
	}
	defer release()

	// The run must be read only after taking its lock. A retried StartApply can
	// launch another process while the first is still starting; a pre-lock
	// pending snapshot would let both processes execute the same host effects.
	run, err := loadPersistedApplyRun(id)
	if err != nil {
		return fmt.Errorf("load apply run %s: %w", id, err)
	}
	if run.Status != applyRunPending {
		// Re-running a terminal run would repeat host mutations that already
		// happened. Claiming the run is what makes the handoff single-shot.
		return fmt.Errorf("apply run %s is %q, not pending", id, run.Status)
	}
	if !applyRunnerAlive(run) {
		// Readers have already said that this run was given up, and another one
		// may have been accepted since.
		return fmt.Errorf("apply run %s was accepted too long ago to start now", id)
	}

	run.RunnerPID = os.Getpid()
	run.Heartbeat = installation.Now().UTC().Format(time.RFC3339)
	updateApplyRun(run)

	stop := startApplyHeartbeat(id)
	defer stop()

	if err := executeApplyRun(ctx, run); err != nil {
		return err
	}
	// The change is done and lets the next one begin. Whether it was the last thing
	// missing is looked at after it.
	if run.Source != applyFromSelection {
		checkup.LookWhetherSetUp(ctx, run.Target)
	}
	return nil
}

func tryClaimApplyRunner(path string) (func(), bool, error) {
	file, err := platform.OpenLockFile(path, 0o600)
	if err != nil {
		return nil, false, err
	}
	release, err := platform.LockFile(file, true)
	if errors.Is(err, platform.ErrLockUnavailable) {
		_ = file.Close()
		return nil, false, nil
	}
	if err != nil {
		_ = file.Close()
		return nil, false, err
	}
	if err := platform.VerifyLockFile(file, path); err != nil {
		release()
		_ = file.Close()
		return nil, false, err
	}
	return func() { release(); _ = file.Close() }, true, nil
}

func applyRunnerLockPath(id string) (string, error) {
	statePath, err := installation.SettingsPath()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(filepath.Dir(statePath), "apply-runs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create apply runner state directory: %w", err)
	}
	return filepath.Join(dir, id+".runner.lock"), nil
}

// startApplyHeartbeat restamps the run's liveness until the returned function
// is called. It reads the run back each tick rather than closing over a
// snapshot, so it never overwrites progress the executor has recorded.
func startApplyHeartbeat(id string) func() {
	done := make(chan struct{})
	var once sync.Once
	go func() {
		ticker := time.NewTicker(applyHeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				current, ok := applyRunSnapshot(id)
				if !ok || isTerminalApplyStatus(current.Status) {
					return
				}
				if err := restampApplyRunHeartbeat(id); err != nil {
					// A readback/write failure must not be masked by a stale
					// snapshot. The runner's next progress write will report it.
					return
				}
			}
		}
	}()
	return func() { once.Do(func() { close(done) }) }
}

func isTerminalApplyStatus(status applyRunStatus) bool { return status.Terminal() }

var applyRunnerExecutablePath string

// PrepareRunner keeps a stable copy of the API image outside
// the lifecycle-managed component path. Scenario setup may atomically replace
// or remove api/vrooli-onboarding-api while the old server is still serving;
// os.Executable then names a path that no longer exists, so a detached apply
// runner cannot be started. The copy is state-owned and is refreshed only when
// the API itself starts.
func PrepareRunner() error {
	source, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve apply runner source: %w", err)
	}
	statePath, err := installation.SettingsPath()
	if err != nil {
		return err
	}
	dir := filepath.Join(filepath.Dir(statePath), "apply-runs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create apply runner state directory: %w", err)
	}
	destination := filepath.Join(dir, "vrooli-onboarding-api-runner")
	temporary := destination + fmt.Sprintf(".tmp-%d", os.Getpid())
	input, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("open apply runner source: %w", err)
	}
	defer input.Close()
	output, err := os.OpenFile(temporary, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o700)
	if err != nil {
		return fmt.Errorf("create apply runner image: %w", err)
	}
	if _, err := io.Copy(output, input); err != nil {
		_ = output.Close()
		_ = os.Remove(temporary)
		return fmt.Errorf("copy apply runner image: %w", err)
	}
	if err := output.Close(); err != nil {
		_ = os.Remove(temporary)
		return fmt.Errorf("close apply runner image: %w", err)
	}
	if err := os.Rename(temporary, destination); err != nil {
		_ = os.Remove(temporary)
		return fmt.Errorf("publish apply runner image: %w", err)
	}
	applyRunnerExecutablePath = destination
	return nil
}

// Spawn starts the detached executor for an accepted run.
//
// Setsid puts the runner in its own session so it is not in the API's process
// group: stopping the scenario signals the group, and a runner that shared it
// would die exactly when it must not. The binary is resolved through
// os.Executable so a runner keeps executing the image it started with even
// after a scenario restart swaps the file underneath it.
//
// The context is not passed to the child: a detached runner establishes its own
// storage routing from the environment, exactly as a freshly started API does.
// It is in the signature so that an in-process substitute -- the one behaviour
// tests use -- can carry the request's routed-storage selection, which is the
// only thing distinguishing a test root from the default one.
var Spawn = func(_ context.Context, id string) error {
	executable := strings.TrimSpace(applyRunnerExecutablePath)
	if executable == "" {
		var err error
		executable, err = os.Executable()
		if err != nil {
			return fmt.Errorf("resolve runner executable: %w", err)
		}
	}
	logFile, err := applyRunnerLog(id)
	if err != nil {
		return err
	}

	command := exec.Command(executable, applyRunnerFlag, id)
	command.Env = os.Environ()
	// The runner inherits no working directory from the request. It resolves
	// everything from the roots it is configured with.
	if roots, rootErr := installation.ResolveRoots(); rootErr == nil && strings.TrimSpace(roots.RepoRoot) != "" {
		command.Dir = roots.RepoRoot
	}
	command.Stdin = nil
	command.Stdout = logFile
	command.Stderr = logFile
	command.SysProcAttr = platform.DetachedProcessAttrs()

	if err := command.Start(); err != nil {
		_ = logFile.Close()
		return fmt.Errorf("start apply runner: %w", err)
	}
	// The parent keeps no claim on the child. Reaping it here would block the
	// request; the run's own persisted state is the completion signal.
	go func() {
		_ = command.Wait()
		_ = logFile.Close()
	}()
	return nil
}

func applyRunnerLog(id string) (*os.File, error) {
	statePath, err := installation.SettingsPath()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(filepath.Dir(statePath), "apply-runs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return os.OpenFile(filepath.Join(dir, id+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
}

// observedRun reports a run as a reader should see it, replacing a
// non-terminal status whose executor is gone with an explicit "interrupted".
//
// This is computed on read and never written back. A reader that persisted its
// own verdict would race the runner: a slow heartbeat during a long item would
// be recorded as death, and the still-healthy runner would then be reporting
// progress on a run the store had already buried.
func observedRun(run applyRun) applyRun {
	if isTerminalApplyStatus(run.Status) {
		return run
	}
	if applyRunnerAlive(run) {
		return run
	}
	if err := run.TransitionStatus(applyRunInterrupted); err != nil {
		return run
	}
	if run.Error == "" {
		run.Error = "the process executing this apply is no longer running, so the remaining items were not attempted"
	}
	for index := range run.Items {
		item := &run.Items[index]
		if item.Outcome != applyItemApplying {
			continue
		}
		if err := item.TransitionOutcome(applyItemIndeterminate); err != nil {
			continue
		}
		item.ErrorCode = "effect_outcome_unknown"
		item.Error = "the apply process stopped while this item was in progress; the control plane cannot confirm whether its effect completed"
		item.Remediation = "Review this target item before retrying; repeating an unobserved desired-state action may run it again"
		item.Disposition = applyDisposition(item.Outcome)
		run.Blockers = append(run.Blockers, readinessdomain.CompletionBlocker{
			Kind:        "apply_item",
			Name:        item.ID,
			Reason:      item.Error,
			Remediation: item.Remediation,
		})
	}
	run.Blockers = append(run.Blockers, readinessdomain.CompletionBlocker{
		Kind:        "apply",
		Name:        "apply-runner",
		Reason:      "the apply run was interrupted before it finished",
		Remediation: "Review completed and uncertain items, then apply the retained selection again. Effects without a current observation may be repeated.",
	})
	return run
}

// applyRunnerAlive reports whether the run still has a working executor.
//
// A run that has not yet recorded a heartbeat counts from the moment it was
// accepted, because its runner is still starting. Only a run whose heartbeat has
// gone quiet past the stale window, and whose recorded process is gone, is
// declared interrupted -- both signals are required, because a heartbeat can
// lag on a slow filesystem and a pid can be reused.
func applyRunnerAlive(run applyRun) bool {
	last := run.Heartbeat
	if last == "" {
		last = run.StartedAt
	}
	beat, err := time.Parse(time.RFC3339, last)
	if err != nil {
		return true
	}
	if installation.Now().UTC().Sub(beat.UTC()) < staleApplyHeartbeat {
		return true
	}
	if run.RunnerPID <= 0 {
		return false
	}
	alive, err := processAliveObserved(run.RunnerPID)
	if err != nil {
		// A failed or forbidden observation cannot prove the runner is gone.
		// Keep ownership active so recovery never races a possibly running effect.
		return true
	}
	return alive
}

var processAliveObserved = func(pid int) (bool, error) {
	return platform.ProcessAliveObserved(pid)
}

// Unfinished looks at the last run that began.
func Unfinished(context.Context) (bool, error) {
	ids, err := applyRunIDs()
	if err != nil {
		return false, err
	}
	for _, id := range slices.Backward(ids) {
		run, err := loadPersistedApplyRun(id)
		if err != nil {
			continue
		}
		return !observedRun(run).Status.Terminal(), nil
	}
	return false, nil
}
