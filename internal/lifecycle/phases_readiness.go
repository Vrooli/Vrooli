package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	apilifecycle "github.com/vrooli/api-core/lifecycle"
	"github.com/vrooli/envkit-go"
	repocontract "github.com/vrooli/repo-contract-go"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/logx"
	"github.com/vrooli/vrooli/internal/network"
	"github.com/vrooli/vrooli/internal/packagegov"
	"github.com/vrooli/vrooli/internal/ports"
	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/tuning"
	"github.com/vrooli/vrooli/internal/values"
)

func (r *Runner) checkComponentReadinessNamed(scenarioSlug string, manifest scenario.ServiceManifest, name string, component scenario.Component, env map[string]string) error {
	probe := componentProbe{runner: r, slug: scenarioSlug, manifest: manifest, env: env}
	return probe.check(name, component)
}

// A probe lives for one readiness pass. All process checks share a single
// record scan, and every retry gets a fresh view of the launches.
type componentProbe struct {
	runner   *Runner
	slug     string
	manifest scenario.ServiceManifest
	env      map[string]string
	live     map[string]process.Record
	scanErr  error
}

func (p *componentProbe) check(name string, component scenario.Component) error {
	if derivedReadiness(component).Type != "process_alive" {
		return checkComponentReadinessNamed(p.manifest, name, component, p.env)
	}
	if strings.TrimSpace(p.slug) == "" {
		return fmt.Errorf("component %q process liveness requires a scenario slug", name)
	}
	if p.live == nil {
		records, err := p.runner.runtimeDeps().readScenarioRecords(p.runner.Home, p.slug)
		p.scanErr = err
		p.live = make(map[string]process.Record, len(records))
		for _, record := range process.LiveRecords(records) {
			p.live[record.Step] = record
		}
	}
	if p.scanErr != nil {
		return p.scanErr
	}
	record, ok := p.live["start-"+name]
	if !ok {
		return fmt.Errorf("component process is not alive")
	}
	if id := strings.TrimSpace(p.env[runtimeRegistryInstanceEnv]); id != "" {
		if id != record.RuntimeInstanceID || record.RuntimeGeneration <= 0 || record.RuntimeGeneration != runtimeGenerationFromEnv(p.env) {
			return fmt.Errorf("component process does not belong to the selected runtime generation")
		}
		if record.Generation == "" || record.Incarnation == "" {
			return fmt.Errorf("component process launch identity is missing")
		}
		current, err := process.Incarnation(record.PID)
		if err != nil || current != record.Incarnation {
			return fmt.Errorf("component process incarnation is unavailable or changed")
		}
	}
	return nil
}

func derivedReadiness(component scenario.Component) *scenario.ComponentReadiness {
	if component.Run.Readiness != nil {
		return component.Run.Readiness
	}
	if strings.TrimSpace(component.Run.Port) != "" {
		return &scenario.ComponentReadiness{Type: "port_open", TimeoutMS: componentReadinessTimeout}
	}
	return &scenario.ComponentReadiness{Type: "process_alive", TimeoutMS: componentReadinessTimeout}
}

func envPortValue(envVar string, env map[string]string) (int, bool) {
	value, exists := env[envVar]
	if !exists {
		return 0, false
	}
	port, err := strconv.Atoi(value)
	return port, err == nil && port > 0
}

func createComponentRuntimeDirectories(scenarioPath string, component scenario.Component) error {
	paths := append([]string(nil), component.Run.DataDirs...)
	if strings.TrimSpace(component.Run.LogDir) != "" {
		paths = append(paths, component.Run.LogDir)
	}
	for _, relative := range paths {
		dir, err := componentWorkingDir(scenarioPath, relative)
		if err != nil {
			return fmt.Errorf("runtime directory %q: %w", relative, err)
		}
		if _, err := config.EnsureOwnedDir(dir); err != nil {
			return fmt.Errorf("create runtime directory %q: %w", relative, err)
		}
	}
	return nil
}

func portConflictError(port int, inspection network.PortInspection) error {
	holders := make([]string, 0, len(inspection.Listeners))
	for _, listener := range inspection.Listeners {
		holder := "listener with unknown process"
		if listener.PID > 0 {
			holder = fmt.Sprintf("pid %d", listener.PID)
		}
		if command := strings.TrimSpace(listener.Command); command != "" {
			holder += fmt.Sprintf(" (%s)", command)
		}
		holders = append(holders, holder)
	}
	return fmt.Errorf("port %d is already in use by %s", port, strings.Join(holders, ", "))
}

func backgroundProcessFailureError(waitErr error, logFile string) error {
	message := "background step failed during launch supervision"
	if waitErr != nil {
		message += ": " + waitErr.Error()
	}
	if line := lastLogLine(logFile); line != "" {
		message += "; last log line: " + line
	} else {
		message += "; no log output"
	}
	return errors.New(message)
}

func lastLogLine(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimRight(string(data), "\r\n"), "\n")
	for index := len(lines) - 1; index >= 0; index-- {
		if line := strings.TrimSpace(lines[index]); line != "" {
			return line
		}
	}
	return ""
}

func (r *Runner) runForegroundStep(ctx context.Context, item scenario.Scenario, phase string, step scenario.PhaseStep, env map[string]string, logWriter io.Writer) error {
	if r.deps.runForegroundStep != nil {
		return r.deps.runForegroundStep(ctx, item, phase, step, env, logWriter)
	}
	return r.runForegroundStepProcess(ctx, item, phase, step, env, logWriter)
}

func (r *Runner) runForegroundStepProcess(ctx context.Context, item scenario.Scenario, phase string, step scenario.PhaseStep, env map[string]string, logWriter io.Writer) error {
	// runErr is what the step's own command and preparation returned; a repair
	// that set node_modules aside settles on it when the function returns.
	var runErr error
	stepEnv := lifecycleStepEnv(phase, env)

	declared, _, err := declaredCommandForStep(item, step, stepEnv)
	if err != nil {
		return err
	}
	_, _, isComponent := componentForStep(item.Manifest, step.Name)
	retainedHook := item.RetainedReleaseID != "" && !isComponent
	if retainedHook {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
	}
	// A pnpm step follows the store node_modules is already linked against.
	// Setup runs with CI=true, under which a different store makes pnpm
	// silently recreate the whole node_modules.
	argv := append([]string{declared.program()}, declared.Argv[1:]...)
	guardedEnv, storeNote, err := packagegov.GuardPnpmStore(ctx, argv, declared.Dir, declared.Env)
	var mismatch *packagegov.PnpmStoreMismatchError
	if errors.As(err, &mismatch) {
		settle, repairErr := r.setAsideStaleModules(ctx, item, phase, mismatch, logWriter)
		if repairErr != nil {
			return errors.Join(err, repairErr)
		}
		defer func() { settle(runErr == nil) }()
		guardedEnv, storeNote, err = packagegov.GuardPnpmStore(ctx, argv, declared.Dir, declared.Env)
	}
	if err != nil {
		runErr = err
		return err
	}
	declared.Env = guardedEnv
	if storeNote != "" {
		fmt.Fprintf(logWriter, "lifecycle: %s\n", storeNote)
	}
	cmd := declared.command(ctx)
	cmd.Stdout = logWriter
	cmd.Stderr = logWriter
	if err := platform.ConfigureCommand(cmd, platform.ProcessOptions{Detached: retainedHook}); err != nil {
		runErr = err
		return err
	}
	if retainedHook {
		cmd.Cancel = func() error { return platform.SignalProcessGroup(cmd.Process.Pid, true) }
		cmd.WaitDelay = 5 * time.Second
	}
	runErr = cmd.Run()
	if retainedHook && runErr != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return runErr
}

type declaredStepCommand struct {
	Argv    []string
	Dir     string
	Env     []string
	Port    int
	PortKey string
}

// program is where the step's program is on the PATH the step is given:
// Vrooli's own tool folders and the app's chosen Node come first there. The
// PATH of whoever started vrooli knows nothing of that Node, and in a bare
// shell it lacks the folders too. A program that isn't found keeps its name,
// and starting it says so.
func (c declaredStepCommand) program() string {
	name := c.Argv[0]
	if filepath.Base(name) == name {
		if found, err := shell.LookPathIn(name, c.Env); err == nil {
			return found
		}
	}
	return name
}

// command prepares the step's process. Its own name stays the declared one.
func (c declaredStepCommand) command(ctx context.Context) *exec.Cmd {
	cmd := shell.NewCommandContext(ctx, c.program(), c.Argv[1:]...)
	cmd.Args[0] = c.Argv[0]
	cmd.Dir = c.Dir
	cmd.Env = c.Env
	cmd.Stdin = strings.NewReader("")
	return cmd
}

func componentForStep(manifest scenario.ServiceManifest, stepName string) (string, scenario.Component, bool) {
	name := strings.TrimPrefix(strings.TrimSpace(stepName), "start-")
	component, ok := manifest.Components[name]
	return name, component, ok
}

func declaredCommandForStep(item scenario.Scenario, step scenario.PhaseStep, baseEnv []string) (declaredStepCommand, bool, error) {
	name, component, isComponent := componentForStep(item.Manifest, step.Name)
	if isComponent {
		argv, err := ResolveComponentArgvForVariant(component.Run.Argv, item.SourcePath(), item.Slug, item.Variant, item.Manifest.Components)
		if err != nil {
			return declaredStepCommand{}, false, err
		}
		environment := envSliceMap(baseEnv)
		unexpanded := append([]string(nil), argv...)
		argv, err = expandDeclaredValues(argv, environment)
		if err != nil {
			return declaredStepCommand{}, false, fmt.Errorf("component %s run.argv: %w", step.Name, err)
		}
		if item.RetainedReleaseID != "" {
			if argv[0] != unexpanded[0] || (len(argv) > 2 && argv[1] == "--no-global-search-paths" && argv[2] != unexpanded[2]) {
				return declaredStepCommand{}, false, fmt.Errorf("retained runtime command paths cannot change during environment expansion")
			}
		}
		dir, err := componentWorkingDir(item.SourcePath(), component.Run.CWD)
		if err != nil {
			return declaredStepCommand{}, false, err
		}
		commandEnv := append([]string(nil), baseEnv...)
		keys := make([]string, 0, len(component.Run.Env))
		for key := range component.Run.Env {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		for _, key := range keys {
			value, err := ports.ExpandTemplate(component.Run.Env[key], environment)
			if err != nil {
				return declaredStepCommand{}, false, fmt.Errorf("component %s run.env.%s: %w", step.Name, key, err)
			}
			commandEnv = values.SetEnv(commandEnv, key, value)
			environment[key] = value
		}
		if item.RetainedReleaseID != "" {
			sidecars, err := retainedSidecarEnvironment(item, name)
			if err != nil {
				return declaredStepCommand{}, false, err
			}
			if sidecars != "" {
				commandEnv = values.SetEnv(commandEnv, apilifecycle.RetainedSidecarsEnv, sidecars)
			}
		}
		portKey := ""
		port := 0
		if strings.TrimSpace(component.Run.Port) != "" {
			portKey = item.Manifest.PortEnvVar(component.Run.Port)
			if portKey == "" {
				return declaredStepCommand{}, false, fmt.Errorf("component %s run.port %q is not declared", step.Name, component.Run.Port)
			}
			port, _ = strconv.Atoi(environment[portKey])
		}
		return declaredStepCommand{Argv: argv, Dir: dir, Env: commandEnv, Port: port, PortKey: portKey}, true, nil
	}
	if len(step.Exec) == 0 {
		return declaredStepCommand{}, false, nil
	}
	environment := envSliceMap(baseEnv)
	argv, err := expandDeclaredValues(step.Exec, environment)
	if err != nil {
		return declaredStepCommand{}, false, fmt.Errorf("step %s exec: %w", step.Name, err)
	}
	root := item.SourcePath()
	if item.RetainedReleaseID != "" {
		// An advisory owner command uses the live project's canonical settings
		// and state context even when its executable comes from a retained tree.
		root = item.Path
	}
	dir := ""
	if step.InternalAbsoluteCWD {
		if !filepath.IsAbs(step.CWD) {
			return declaredStepCommand{}, false, fmt.Errorf("step %s internal absolute cwd must be absolute", step.Name)
		}
		dir = filepath.Clean(step.CWD)
	} else {
		dir, err = componentWorkingDir(root, step.CWD)
		if err != nil {
			return declaredStepCommand{}, false, err
		}
	}
	commandEnv := append([]string(nil), baseEnv...)
	keys := make([]string, 0, len(step.Env))
	for key := range step.Env {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		value, err := ports.ExpandTemplate(step.Env[key], environment)
		if err != nil {
			return declaredStepCommand{}, false, fmt.Errorf("step %s env.%s: %w", step.Name, key, err)
		}
		commandEnv = values.SetEnv(commandEnv, key, value)
		environment[key] = value
	}
	return declaredStepCommand{Argv: argv, Dir: dir, Env: commandEnv}, true, nil
}

func expandDeclaredValues(values []string, environment map[string]string) ([]string, error) {
	out := make([]string, len(values))
	for index, value := range values {
		expanded, err := ports.ExpandTemplate(value, environment)
		if err != nil {
			return nil, fmt.Errorf("argv[%d]: %w", index, err)
		}
		out[index] = expanded
	}
	if len(out) == 0 || strings.TrimSpace(out[0]) == "" {
		return nil, errors.New("declared argv requires an executable")
	}
	return out, nil
}

func envSliceMap(values []string) map[string]string {
	out := make(map[string]string, len(values))
	for _, value := range values {
		key, resolved, ok := strings.Cut(value, "=")
		if ok {
			out[key] = resolved
		}
	}
	return out
}

// lifecycleStepEnv assembles a scenario step's environment from the documented
// host pass-through set (scenario_env.go) and the lifecycle overlay. The
// caller's other variables, including any authentication setting, credential,
// or agent identity, never reach the step.
//
// It also makes setup safe for server-owned execution. Setup may invoke
// package managers and other tools that prompt when they detect stale state; a
// lifecycle request has no interactive stdin to answer such prompts, so fail
// deterministically instead.
func lifecycleStepEnv(phase string, overrides map[string]string) []string {
	return lifecycleStepEnvFrom(os.Environ(), phase, overrides)
}

func lifecycleStepEnvFrom(caller []string, phase string, overrides map[string]string) []string {
	overlay := make(envkit.Env, 0, len(overrides))
	nodeBinDir := ""
	portableMediaBinDir := ""
	for key, value := range overrides {
		switch key {
		case nodeRuntimePathEnv:
			nodeBinDir = value
			continue
		case portableMediaPathEnv:
			portableMediaBinDir = value
			continue
		}
		overlay = append(overlay, key+"="+value)
	}
	inherited, _ := scenarioInheritedEnv(caller)
	stepEnv := envkit.WithOverlay(envkit.Env(inherited), envkit.ForeignScenario, overlay)
	stepEnv = values.SetEnv(stepEnv, "PATH", hostreqkit.AugmentUserToolPath(
		values.EnvValue(stepEnv, "HOME"),
		values.EnvValue(stepEnv, "PATH"),
		values.EnvValue(stepEnv, "LOCALAPPDATA"),
	))
	if strings.TrimSpace(nodeBinDir) != "" {
		stepEnv = values.SetEnv(stepEnv, "PATH", nodeBinDir+string(os.PathListSeparator)+values.EnvValue(stepEnv, "PATH"))
	}
	if strings.TrimSpace(portableMediaBinDir) != "" {
		stepEnv = values.SetEnv(stepEnv, "PATH", portableMediaBinDir+string(os.PathListSeparator)+values.EnvValue(stepEnv, "PATH"))
	}
	stepEnv = values.SetEnv(stepEnv, "LIFECYCLE_PHASE", phase)
	stepEnv = values.SetEnv(stepEnv, "VROOLI_LIFECYCLE_MANAGED", phasesTrue)
	if tempDir := governedGoTempDir(stepEnv); tempDir != "" {
		// Go requires GOTMPDIR to exist. Keeping the directory under the
		// declared runtime-home root makes interrupted WORK dirs visible to
		// storage-manager instead of scattering them across /tmp.
		if err := os.MkdirAll(tempDir, tuning.PermPrivateDir); err == nil {
			stepEnv = values.SetEnv(stepEnv, "GOTMPDIR", tempDir)
		}
	}
	if phase == phasesSetup {
		stepEnv = values.SetEnv(stepEnv, "CI", phasesTrue)
		stepEnv = values.SetEnv(stepEnv, "VROOLI_LIFECYCLE_NONINTERACTIVE", phasesTrue)
	}
	// Every toolchain a step spawns inherits the build-width floor; the
	// overlay composes with an inherited GOFLAGS and never replaces it.
	return envkit.Toolchain(stepEnv, envkit.ToolchainOptions{Width: tuning.BuildWidth()})
}

func governedGoTempDir(env []string) string {
	if existing := strings.TrimSpace(values.EnvValue(env, "GOTMPDIR")); existing != "" {
		return ""
	}
	runtimeHome := strings.TrimSpace(values.EnvValue(env, "VROOLI_HOME"))
	if runtimeHome == "" {
		home := strings.TrimSpace(values.EnvValue(env, "HOME"))
		if home == "" {
			return ""
		}
		root, err := repocontract.VrooliUserRoot(home)
		if err != nil {
			return ""
		}
		runtimeHome = root
	}
	return filepath.Join(runtimeHome, "tmp", "go-work")
}

// runWithLifecycleLog opens the scenario lifecycle log file and invokes fn
// with two writers: logWriter is for orchestrator-level output (slog text
// and [INFO]/[WARNING] step headers) — it tees the log file and the
// console, gated by the current verbosity; childWriter is for raw tool
// stdout (vite/pnpm) — it tees the log file and reaches the console only
// at VerbosityVerbose. The log file always receives everything, and a console
// whose reader has gone is dropped rather than failing the run (logFirstTee).
func (r *Runner) runWithLifecycleLog(ctx lifecycleLogContext, fn func(logWriter, childWriter io.Writer) error) (RunMeta, error) {
	if strings.TrimSpace(ctx.Scenario) == "" {
		ctx.Scenario = scenarioruntime.HealthStatusUnknown
	}
	if strings.TrimSpace(ctx.Operation) == "" {
		ctx.Operation = operationViewStart
	}
	if strings.TrimSpace(ctx.Phase) == "" {
		ctx.Phase = scenarioruntime.HealthStatusUnknown
	}
	path, err := process.ScenarioLifecycleLogPath(r.Home, ctx.Scenario)
	if err != nil {
		return RunMeta{}, err
	}
	if _, err := config.EnsureOwnedDir(filepath.Dir(path)); err != nil {
		return RunMeta{}, err
	}
	file, err := config.OpenOwnedFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, tuning.PermFile)
	if err != nil {
		return RunMeta{}, err
	}
	defer file.Close()
	_ = config.ChownToInvokingUser(path)

	startedAt := time.Now().UTC()
	runID := strings.TrimSpace(ctx.RunID)
	if runID == "" {
		runID = lifecycleRunID(startedAt)
	}
	// The logs root can be reclaimed under disk pressure at any time; the
	// retained copy keeps the last runs of each instance (O18).
	retained := openRetainedRunLog(r.Home, ctx, runID)
	defer retained.close()
	sink := teeRetained(file, retained)
	logWriter, childWriter := newLogFirstTees(sink, r.consoleOut(), r.childStdoutConsole())
	writeLifecycleRunStart(sink, ctx, runID, startedAt)
	err = fn(logWriter, childWriter)
	endedAt := time.Now().UTC()
	writeLifecycleRunEnd(sink, ctx, runID, startedAt, endedAt, err)
	if err != nil && retained != nil {
		r.logInfo("Lifecycle run failed; its log is retained", logx.AttrScenario, ctx.Scenario, "run_id", runID, "retained_log", retained.path)
	}
	return RunMeta{RunID: runID, StartedAt: startedAt, EndedAt: endedAt}, err
}

func startLifecycleLogContext(scenarioName, operation, phase string, runIDs ...string) lifecycleLogContext {
	if strings.TrimSpace(operation) == "" {
		operation = "start"
	}
	ctx := lifecycleLogContext{Scenario: scenarioName, Operation: operation, Phase: phase}
	if len(runIDs) > 0 {
		ctx.RunID = strings.TrimSpace(runIDs[0])
	}
	return ctx
}

func lifecycleRunID(t time.Time) string {
	return fmt.Sprintf("%s-%d", t.Format("20060102-150405.000000000"), os.Getpid())
}

func writeLifecycleRunStart(w io.Writer, ctx lifecycleLogContext, runID string, startedAt time.Time) {
	cwd, _ := os.Getwd()
	_, _ = fmt.Fprintln(w)
	_, _ = fmt.Fprintln(w, "=== VROOLI LIFECYCLE RUN START ===")
	_, _ = fmt.Fprintf(w, "run_id: %s\n", runID)
	_, _ = fmt.Fprintf(w, "scenario: %s\n", ctx.Scenario)
	_, _ = fmt.Fprintf(w, "operation: %s\n", ctx.Operation)
	_, _ = fmt.Fprintf(w, "phase: %s\n", ctx.Phase)
	_, _ = fmt.Fprintf(w, "started_at: %s\n", startedAt.Format(time.RFC3339Nano))
	_, _ = fmt.Fprintf(w, "pid: %d\n", os.Getpid())
	if cwd != "" {
		_, _ = fmt.Fprintf(w, "cwd: %s\n", cwd)
	}
	_, _ = fmt.Fprintln(w, "==================================")
}

func writeLifecycleRunEnd(w io.Writer, ctx lifecycleLogContext, runID string, startedAt, endedAt time.Time, err error) {
	status := "completed"
	if err != nil {
		status = scenarioruntime.StatusFailed
	}
	_, _ = fmt.Fprintln(w)
	_, _ = fmt.Fprintln(w, "=== VROOLI LIFECYCLE RUN END ===")
	_, _ = fmt.Fprintf(w, "run_id: %s\n", runID)
	_, _ = fmt.Fprintf(w, "scenario: %s\n", ctx.Scenario)
	_, _ = fmt.Fprintf(w, "operation: %s\n", ctx.Operation)
	_, _ = fmt.Fprintf(w, "phase: %s\n", ctx.Phase)
	_, _ = fmt.Fprintf(w, "status: %s\n", status)
	if err != nil {
		var phaseErr *PhaseStepError
		if errors.As(err, &phaseErr) {
			if strings.TrimSpace(phaseErr.Step) != "" {
				_, _ = fmt.Fprintf(w, "step: %s\n", phaseErr.Step)
			}
			if exit := phaseErr.ExitCode(); exit > 0 {
				_, _ = fmt.Fprintf(w, "exit_code: %d\n", exit)
			}
		}
		_, _ = fmt.Fprintf(w, "error: %s\n", firstErrorLine(err))
	}
	_, _ = fmt.Fprintf(w, "ended_at: %s\n", endedAt.Format(time.RFC3339Nano))
	_, _ = fmt.Fprintf(w, "duration: %s\n", endedAt.Sub(startedAt).Round(time.Millisecond))
	_, _ = fmt.Fprintln(w, "================================")
}

func firstErrorLine(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.TrimSpace(err.Error())
	if idx := strings.IndexByte(msg, '\n'); idx >= 0 {
		msg = strings.TrimSpace(msg[:idx])
	}
	return msg
}
