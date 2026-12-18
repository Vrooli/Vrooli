package lifecycle

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/ports"
	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/tuning"
	"github.com/vrooli/vrooli/internal/values"
)

const backgroundLaunchGracePeriod = 100 * time.Millisecond

func runtimeGenerationFromEnv(env map[string]string) int64 {
	generation, _ := strconv.ParseInt(strings.TrimSpace(env[runtimeRegistryGenerationEnv]), 10, 64)
	return generation
}

func (r *Runner) componentIsFresh(ctx context.Context, item scenario.Scenario, name string, component scenario.Component, buildEnv map[string]string) (bool, error) {
	deps := r.scenarioHostProbeDeps(item)
	artifacts, err := componentFreshnessArtifactsForItemWithBuildEnv(ctx, r.Root, item, name, component, deps, buildEnv)
	if err != nil {
		return false, err
	}
	for _, artifact := range artifacts {
		verdict, err := r.evaluateArtifactFreshnessContext(ctx, artifact, deps)
		if err != nil {
			return false, err
		}
		if verdict.Stale {
			return false, nil
		}
	}
	return true, nil
}

func componentPublishTarget(target string, directory bool) string {
	if directory {
		return filepath.Dir(target)
	}
	return target
}

func runtimeGOOS() string {
	return runtime.GOOS
}

func (r *Runner) startTrackedProcess(item scenario.Scenario, phase string, step scenario.PhaseStep, env map[string]string) error {
	return r.startTrackedProcessContext(context.Background(), item, phase, step, env)
}

// reclaimSameInstanceListener terminates a listener on a component port only
// when its environment positively identifies it as this exact scenario and
// variant. It is the start-side half of the restart contract: ports.ensurePortBindable
// admits this case so a restart can proceed, and this function makes that
// admission true by clearing the previous incarnation's process. A listener
// that belongs to another scenario or variant is never signalled.
func (r *Runner) reclaimSameInstanceListener(ctx context.Context, item scenario.Scenario, port int) error {
	deps := r.runtimeDeps()
	inspection := deps.inspectPort(port)
	if !inspection.Inspection.Available || len(inspection.Listeners) == 0 {
		return nil
	}
	key := scenarioruntime.InstanceKey{Scenario: item.Slug, Variant: item.Variant}.Normalize()
	targets := make([]int, 0, len(inspection.Listeners))
	for _, listener := range inspection.Listeners {
		if listener.PID <= 0 {
			continue
		}
		env, err := deps.readProcessEnv(listener.PID)
		if err != nil {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(env["VROOLI_LIFECYCLE_MANAGED"]), "true") {
			continue
		}
		listenerKey := scenarioruntime.InstanceKey{
			Scenario: strings.TrimSpace(env["VROOLI_SCENARIO"]),
			Variant:  strings.TrimSpace(env[scenarioruntime.EnvVariant]),
		}.Normalize()
		if listenerKey == key {
			targets = append(targets, listener.PID)
		}
	}
	if len(targets) == 0 {
		return nil
	}
	r.logWarn("Reclaiming previous instance listener before component start",
		"scenario", key.Slug(),
		"port", port,
		"pids", targets,
	)
	return r.terminatePIDs(ctx, targets)
}

func (r *Runner) startTrackedProcessContext(ctx context.Context, item scenario.Scenario, phase string, step scenario.PhaseStep, env map[string]string) error {
	// Record/log directories are keyed by the instance record slug so two
	// variants running the same step (e.g. phasesDevelop) never overwrite each
	// other's record/PID/log files. Live ⇒ bare slug (unchanged). See §1a / P1.
	slug := recordSlug(item)
	processID := fmt.Sprintf("vrooli.%s.%s.%s", phase, slug, step.Name)
	logDir, err := process.ScenarioLogsDir(r.Home, slug)
	if err != nil {
		return err
	}
	if _, err := config.EnsureOwnedDir(logDir); err != nil {
		return err
	}
	logFile := filepath.Join(logDir, processID+".log")
	if _, err := os.Stat(logFile); err == nil {
		_ = os.Rename(logFile, logFile+".bak") //nolint:forbidigo // intentional log rotation
	}

	// O_APPEND lets the runtime supervisor's log bound (process.BoundLogs)
	// truncate this file while the detached process still writes to it: an
	// append writer continues at the new end of file instead of its old offset.
	file, err := config.OpenOwnedFile(logFile, os.O_CREATE|os.O_TRUNC|os.O_WRONLY|os.O_APPEND, tuning.PermFile)
	if err != nil {
		return newPhaseStepError(item.Slug, phase, step.Name, logFile, err)
	}
	defer file.Close()

	stepEnv := lifecycleStepEnv(phase, env)
	var generationBytes [16]byte
	if _, err := rand.Read(generationBytes[:]); err != nil {
		return newPhaseStepError(item.Slug, phase, step.Name, logFile, err)
	}
	generation := hex.EncodeToString(generationBytes[:])
	stepEnv = values.SetEnv(stepEnv, "VROOLI_COMPONENT_GENERATION", generation)
	stepEnv = values.SetEnv(stepEnv, "VROOLI_PROCESS_ID", processID)
	stepEnv = values.SetEnv(stepEnv, "VROOLI_PHASE", phase)
	stepEnv = values.SetEnv(stepEnv, "VROOLI_SCENARIO", item.Slug)
	stepEnv = values.SetEnv(stepEnv, "VROOLI_STEP", step.Name)
	stepEnv = values.SetEnv(stepEnv, "VROOLI_LIFECYCLE_MANAGED", phasesTrue)

	declared, _, err := declaredCommandForStep(item, step, stepEnv)
	if err != nil {
		return newPhaseStepError(item.Slug, phase, step.Name, logFile, err)
	}
	if _, component, ok := componentForStep(item.Manifest, step.Name); ok {
		if err := r.waitForComponentDependencies(item, component, env); err != nil {
			return newPhaseStepError(item.Slug, phase, step.Name, logFile, err)
		}
		if err := createComponentRuntimeDirectories(item.SourcePath(), component); err != nil {
			return newPhaseStepError(item.Slug, phase, step.Name, logFile, err)
		}
	}
	port := declared.Port
	if port > 0 {
		// The allocator deliberately treats a listener that still identifies as
		// this exact instance as a restart-in-progress rather than a foreign
		// conflict. Complete that contract here: a listener that outlived its
		// tracked process record must be reclaimed before the new component
		// starts. Otherwise allocation succeeds and this check fails the start
		// with a port conflict the stop path should already have cleared.
		if err := r.reclaimSameInstanceListener(ctx, item, port); err != nil {
			return newPhaseStepError(item.Slug, phase, step.Name, logFile, err)
		}
		if inspection := r.runtimeDeps().inspectPort(port); len(inspection.Listeners) > 0 {
			return newPhaseStepError(item.Slug, phase, step.Name, logFile, portConflictError(port, inspection))
		}
	}

	// Background steps are intentionally detached daemons. Their process group
	// must outlive this orchestration context so the runtime supervisor can own
	// and tear them down after the phase returns.
	cmd := shell.NewCommandContext(context.Background(), declared.Argv[0], declared.Argv[1:]...)
	cmd.Dir = declared.Dir
	cmd.Env = declared.Env
	cmd.Stdin = strings.NewReader("")
	cmd.Stdout = file
	cmd.Stderr = file
	workingDir := declared.Dir
	commandText := strings.Join(declared.Argv, " ")
	if err := platform.ConfigureCommand(cmd, platform.ProcessOptions{Detached: true}); err != nil {
		return newPhaseStepError(item.Slug, phase, step.Name, logFile, err)
	}

	// The step is held before its program executes so its scope placement
	// covers everything it forks: a shell, `go run` or a launcher that
	// re-executes itself would otherwise leave its first children in the
	// caller's (often an agent session's) scope.
	held, err := platform.StartHeld(cmd, nil)
	if err != nil {
		return newPhaseStepError(item.Slug, phase, step.Name, logFile, err)
	}
	abandon := func() {
		held.Abort()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
	containmentRelease, err := platform.AssignProcessContainment(cmd.Process)
	if err != nil {
		abandon()
		return newPhaseStepError(item.Slug, phase, step.Name, logFile, fmt.Errorf("assign process containment: %w", err))
	}
	r.registerContainment(cmd.Process.Pid, containmentRelease)
	if err := r.placeServiceProcess(slug, step.Name, generation, cmd.Process.Pid); err != nil {
		// The held step never executed, so it has no descendants to signal.
		abandon()
		r.releaseContainment(cmd.Process.Pid)
		return newPhaseStepError(item.Slug, phase, step.Name, logFile, err)
	}
	if err := held.Release(); err != nil {
		abandon()
		r.releaseContainment(cmd.Process.Pid)
		return newPhaseStepError(item.Slug, phase, step.Name, logFile, err)
	}
	waitResult := make(chan error, 1)
	go func() {
		waitErr := cmd.Wait()
		// Waiting is part of owning a detached child: without this goroutine,
		// services killed by a later Stop remain zombies until the lifecycle
		// runner itself exits.
		r.releaseContainment(cmd.Process.Pid)
		waitResult <- waitErr
	}()

	record := process.Record{
		Generation:        generation,
		RuntimeInstanceID: strings.TrimSpace(env[runtimeRegistryInstanceEnv]),
		RuntimeGeneration: runtimeGenerationFromEnv(env),
		PID:               cmd.Process.Pid,
		PGID:              cmd.Process.Pid,
		ProcessID:         processID,
		Phase:             phase,
		Scenario:          item.Slug,
		Step:              step.Name,
		Command:           commandText,
		WorkingDir:        workingDir,
		LogFile:           logFile,
		Port:              port,
		PortKey:           declared.PortKey,
		StartedAt:         time.Now().UTC(),
		Status:            process.RecordStatusRunning,
	}
	// Unsupported or already exited processes retain an empty identity and
	// therefore cannot enter the exact-generation component-stop protocol.
	record.Incarnation, _ = process.Incarnation(cmd.Process.Pid)
	if err := process.WriteScenarioRecord(r.Home, slug, step.Name, record); err != nil {
		_ = r.runtimeDeps().signalProcessGroup(cmd.Process.Pid, true)
		_ = cmd.Process.Kill()
		<-waitResult
		return newPhaseStepError(item.Slug, phase, step.Name, logFile, err)
	}
	if err := recordRuntimeProcessRef(ctx, r.runtimeDeps(), r.Home, env, record); err != nil {
		_ = r.runtimeDeps().signalProcessGroup(cmd.Process.Pid, true)
		_ = cmd.Process.Kill()
		<-waitResult
		_ = process.RemoveScenarioRecord(r.Home, slug, step.Name)
		return newPhaseStepError(item.Slug, phase, step.Name, logFile, err)
	}

	waitErr, exited, launchErr := awaitBackgroundLaunch(ctx, waitResult)
	if exited {
		return newPhaseStepError(item.Slug, phase, step.Name, logFile, backgroundProcessFailureError(waitErr, logFile))
	}
	if launchErr != nil {
		// Failed launch supervision must not leave the newly launched daemon
		// running. Its detached process group is the exact containment boundary.
		cleanupErr := r.runtimeDeps().signalProcessGroup(cmd.Process.Pid, true)
		var cleanupWaitErr error
		select {
		case cleanupWaitErr = <-waitResult:
			cleanupErr = nil // the child exited; a racing signal error is immaterial
		case <-time.After(5 * time.Second):
			if killErr := cmd.Process.Kill(); killErr != nil && !errors.Is(killErr, os.ErrProcessDone) {
				cleanupErr = errors.Join(cleanupErr, fmt.Errorf("force-kill background process %d: %w", cmd.Process.Pid, killErr))
			}
			select {
			case cleanupWaitErr = <-waitResult:
			case <-time.After(5 * time.Second):
				cleanupWaitErr = fmt.Errorf("process %d did not exit after launch supervision failed", cmd.Process.Pid)
			}
		}
		exitErr := errors.Join(launchErr, cleanupErr, backgroundProcessFailureError(cleanupWaitErr, logFile))
		return newPhaseStepError(
			item.Slug,
			phase,
			step.Name,
			logFile,
			exitErr,
		)
	}
	return nil
}

// awaitBackgroundLaunch gives a detached child a short scheduler grace period
// and observes its single Wait result. A process that disappears a few ticks
// after StartHeld.Release must fail launch; a process surviving this window is
// handed to the normal health phase for readiness verification.
func awaitBackgroundLaunch(ctx context.Context, waitResult <-chan error) (waitErr error, exited bool, launchErr error) {
	if ctx == nil {
		ctx = context.Background()
	}
	timer := time.NewTimer(backgroundLaunchGracePeriod)
	defer timer.Stop()
	select {
	case waitErr := <-waitResult:
		return waitErr, true, nil
	case <-ctx.Done():
		return nil, false, ctx.Err()
	case <-timer.C:
		return nil, false, nil
	}
}

func (r *Runner) waitForComponentDependencies(item scenario.Scenario, component scenario.Component, env map[string]string) error {
	for _, dependency := range component.Run.DependsOn {
		target, exists := item.Manifest.Components[dependency.Component]
		if !exists {
			return fmt.Errorf("component dependency %q is not declared", dependency.Component)
		}
		records, err := process.ReadScenarioRecords(r.Home, recordSlug(item))
		if err != nil {
			return err
		}
		started := false
		for _, record := range process.LiveRecords(records) {
			if record.Step == "start-"+dependency.Component {
				started = true
				break
			}
		}
		if !started {
			return fmt.Errorf("component dependency %q has not started", dependency.Component)
		}
		if dependency.Wait == "ready" {
			if err := r.awaitComponentReadinessNamed(recordSlug(item), item.Manifest, dependency.Component, target, env); err != nil {
				return fmt.Errorf("component dependency %q readiness: %w", dependency.Component, err)
			}
		}
	}
	return nil
}

func (r *Runner) awaitComponentReadinessNamed(scenarioSlug string, manifest scenario.ServiceManifest, name string, component scenario.Component, env map[string]string) error {
	readiness := derivedReadiness(component)
	timeout := time.Duration(readiness.TimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = tuning.LifecycleOperationTimeout()
	}
	var lastErr error
	err := Await(r.awaitClock(), AwaitPolicy{Timeout: timeout, Interval: tuning.FastHealthPollInterval()}, func() (bool, error) {
		lastErr = r.checkComponentReadinessNamed(scenarioSlug, manifest, name, component, env)
		return lastErr == nil, nil
	})
	if err != nil {
		return fmt.Errorf("timed out after %s: %w", timeout, lastErr)
	}
	return nil
}

func checkComponentReadiness(manifest scenario.ServiceManifest, component scenario.Component, env map[string]string) error {
	return checkComponentReadinessNamed(manifest, "component", component, env)
}

func checkComponentReadinessNamed(manifest scenario.ServiceManifest, name string, component scenario.Component, env map[string]string) error {
	readiness := derivedReadiness(component)
	if readiness == nil {
		return nil
	}
	if readiness.Type == "process_alive" {
		return fmt.Errorf("component %q process liveness requires a runner", name)
	}
	portValue, exists := envPortValue(manifest.PortEnvVar(component.Run.Port), env)
	if !exists {
		return fmt.Errorf("run.port %q has no allocated value", component.Run.Port)
	}
	switch readiness.Type {
	case "port_open":
		conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(portValue)), tuning.HealthProbeInterval())
		if err != nil {
			return err
		}
		return conn.Close()
	case "http":
		path, err := ports.ExpandTemplate(readiness.Path, env)
		if err != nil {
			return err
		}
		if path == "" {
			path = "/"
		}
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		client := http.Client{Timeout: tuning.HealthProbeInterval()}
		response, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d%s", portValue, path))
		if err != nil {
			return err
		}
		defer response.Body.Close()
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			return fmt.Errorf("HTTP %d", response.StatusCode)
		}
		return nil
	default:
		return fmt.Errorf("unsupported readiness type %q", readiness.Type)
	}
}
