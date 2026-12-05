package lifecycle

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/logx"
	"github.com/vrooli/vrooli/internal/ports"
	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

const (
	phasesTrue         = "true"
	nodeRuntimePathEnv = "VROOLI_INTERNAL_NODE_RUNTIME_PATH"
)

const (
	phasesDevelop = "develop"
	phasesSetup   = scenarioruntime.PhaseSetup
)

const (
	uiComponentRoleOrder       = 2
	startEnvironmentExtraSlots = 3
	componentReadinessTimeout  = 30000
)

type PhaseExecutionStatus string

const (
	PhaseExecutionCompleted       PhaseExecutionStatus = "completed"
	PhaseExecutionSkipped         PhaseExecutionStatus = "skipped"
	PhaseExecutionUndefined       PhaseExecutionStatus = "undefined"
	PhaseExecutionRunningDeferred PhaseExecutionStatus = "running_setup_deferred"
)

type PhaseResult struct {
	Scenario      string               `json:"scenario"`
	Phase         string               `json:"phase"`
	Defined       bool                 `json:"defined"`
	Status        PhaseExecutionStatus `json:"status"`
	ExecutedSteps int                  `json:"executed_steps"`
	SkippedSteps  int                  `json:"skipped_steps"`
	// FailedTolerated counts steps that failed but declared on_error=continue.
	// The phase succeeded; something in it did not. Callers that report "all
	// steps ran" would otherwise be quietly wrong.
	FailedTolerated int `json:"failed_tolerated,omitempty"`
	// Run-lifecycle bookkeeping, populated by RunPhaseDetailed so callers can
	// build a typed run result / persist a run record. RunID is the same id
	// written to the lifecycle log markers. ExitCode/Failed reflect the phase
	// step outcome (0 on success). LogFile is the scenario lifecycle log path.
	RunID     string    `json:"run_id,omitempty"`
	StartedAt time.Time `json:"started_at,omitempty"`
	EndedAt   time.Time `json:"ended_at,omitempty"`
	ExitCode  int       `json:"exit_code"`
	LogFile   string    `json:"log_file,omitempty"`
}

type PhaseStepError struct {
	Scenario string
	Phase    string
	Step     string
	LogPath  string
	Exit     int
	Err      error
}

func (e *PhaseStepError) Error() string {
	if e == nil {
		return ""
	}

	context := fmt.Sprintf("scenario %q phase %q", e.Scenario, e.Phase)
	if strings.TrimSpace(e.Step) != "" {
		context += fmt.Sprintf(" step %q", e.Step)
	}
	if e.Exit > 0 {
		context += fmt.Sprintf(" failed with exit code %d", e.Exit)
	} else {
		context += " failed"
	}
	if strings.TrimSpace(e.LogPath) != "" {
		context += fmt.Sprintf(" (log: %s)", e.LogPath)
	}
	if e.Err != nil {
		return context + ": " + e.Err.Error()
	}
	return context
}

func (e *PhaseStepError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func (e *PhaseStepError) ExitCode() int {
	if e == nil {
		return 1
	}
	if e.Exit > 0 {
		return e.Exit
	}
	return extractExitCode(e.Err)
}

func (r *Runner) RunPhase(name, phaseName string, opts PhaseOptions) error {
	_, err := r.RunPhaseDetailed(name, phaseName, opts)
	return err
}

func (r *Runner) RunPhaseDetailed(name, phaseName string, opts PhaseOptions) (PhaseResult, error) {
	return r.runPhaseDetailed(name, phaseName, opts, false)
}

// agentManagerUIOnlySetup recognizes the one bounded setup selection that
// builds only the declared UI component. It is safe to prepare the UI bundle
// without taking the execution owner's API maintenance fence: no API component
// or authored setup command can run from this filtered manifest. All other
// Agent Manager setup selections retain the owner fence.
func agentManagerUIOnlySetup(original, selected scenario.Scenario) bool {
	if original.Slug != "agent-manager" || len(selected.Manifest.Components) != 1 || len(original.Manifest.Components) <= len(selected.Manifest.Components) {
		return false
	}
	ui, ok := selected.Manifest.Components["ui"]
	if !ok || ui.Role != "ui" {
		return false
	}
	api, ok := original.Manifest.Components["api"]
	if !ok || api.Role != "api" {
		return false
	}
	phase, _ := lookupPhase(original.Manifest, phasesSetup)
	for _, step := range declaredPhaseSteps(original.Manifest, phasesSetup, phase.Steps) {
		if len(step.Exec) > 0 {
			return false
		}
	}
	return true
}

// RunSetupIfStopped admits setup only when no variant has a starting, running,
// or stopping registry instance. Admission and setup share the lifecycle lock,
// so a concurrent start cannot invalidate the decision before setup finishes.
func (r *Runner) RunSetupIfStopped(name string, opts PhaseOptions) (PhaseResult, error) {
	return r.runPhaseDetailed(name, phasesSetup, opts, true)
}

// SetupAdmissionBlockers names the instances ("scenario@variant") that would
// make RunSetupIfStopped defer, other than the given variant ("" or "live" for
// the canonical instance). A caller that intends to stop that variant and run
// setup checks this first, so it never stops an instance it cannot set up and
// restart.
func (r *Runner) SetupAdmissionBlockers(name, exceptVariant string) ([]string, error) {
	item, err := r.loadScenario(name, "")
	if err != nil {
		return nil, err
	}
	if exceptVariant == "" {
		exceptVariant = scenarioruntime.DefaultVariant
	}
	return r.activeInstanceKeys(context.Background(), item.Slug, exceptVariant)
}

// activeInstanceKeys lists active or stopping instances of slug, skipping
// exceptVariant when it is non-empty. Stopped-only setup is admitted only when this
// is empty.
func (r *Runner) activeInstanceKeys(ctx context.Context, slug, exceptVariant string) ([]string, error) {
	instances, err := r.activeInstances(ctx, slug)
	if err != nil {
		return nil, err
	}
	var keys []string
	for _, instance := range instances {
		variant := instance.Variant
		if variant == "" {
			variant = scenarioruntime.DefaultVariant
		}
		if exceptVariant != "" && variant == exceptVariant {
			continue
		}
		keys = append(keys, instance.Scenario+"@"+variant)
	}
	return keys, nil
}

// activeInstances lists the registry's starting, running and stopping
// instances of slug. A registry that cannot be read is an error, never "none".
func (r *Runner) activeInstances(ctx context.Context, slug string) ([]scenarioruntime.Instance, error) {
	store, err := r.runtimeDeps().runtimeRegistry(ctx, r.Home)
	if err != nil {
		return nil, fmt.Errorf("admit stopped-only setup for %q: %w", slug, err)
	}
	instances, err := store.ListInstances(ctx, scenarioruntime.InstanceFilter{
		Scenario: slug,
		Statuses: append(scenarioruntime.ActiveInstanceStatuses(), scenarioruntime.StatusStopping),
	})
	_ = store.Close()
	if err != nil {
		return nil, fmt.Errorf("admit stopped-only setup for %q: %w", slug, err)
	}
	return instances, nil
}

func (r *Runner) runPhaseDetailed(name, phaseName string, opts PhaseOptions, stoppedOnly bool) (PhaseResult, error) {
	ctx := opts.Context
	if ctx == nil {
		ctx = context.Background()
	}
	r.logInfo("Scenario phase requested", logx.AttrScenario, name, logx.AttrPhase, phaseName, logx.AttrProjectMode, opts.ProjectMode)
	item, err := r.loadScenario(name, opts.CustomPath)
	if err != nil {
		r.logError("Failed to load scenario for phase", err, logx.AttrScenario, name, logx.AttrPhase, phaseName)
		return PhaseResult{}, err
	}
	if item, err = r.withSourceLayout(item); err != nil {
		return PhaseResult{}, err
	}
	if item.RetainedReleaseID != "" {
		return PhaseResult{}, fmt.Errorf("standalone phase %q cannot mutate a retained runtime; select source explicitly first", phaseName)
	}
	release, err := r.acquireScenarioLock(item.Slug)
	if err != nil {
		wrapped := fmt.Errorf("scenario %q phase %q blocked by concurrent lifecycle operation: %w", item.Slug, phaseName, err)
		r.logError("Scenario phase blocked by concurrent lifecycle operation", wrapped,
			logx.AttrScenario, item.Slug,
			logx.AttrPhase, phaseName,
			logx.AttrOperation, "phase",
		)
		return PhaseResult{}, wrapped
	}
	defer release()

	if stoppedOnly {
		blockers, err := r.activeInstanceKeys(ctx, item.Slug, "")
		if err != nil {
			return PhaseResult{}, err
		}
		if len(blockers) > 0 {
			return PhaseResult{Scenario: item.Slug, Phase: phaseName, Status: PhaseExecutionRunningDeferred}, nil
		}
	}

	setupItem := item
	if phaseName == phasesSetup {
		setupItem, err = setupComponentSelection(item, nil)
		if err != nil {
			return PhaseResult{}, err
		}
		if !agentManagerUIOnlySetup(item, setupItem) {
			if _, err := r.requireOwnerMaintenance(ctx, item, 0); err != nil {
				return PhaseResult{}, err
			}
		}
	}
	if phaseRequiresBootstrap(phaseName) {
		bootstrapOpts := StartOptions{CustomPath: opts.CustomPath}
		if _, _, err := r.bootstrapScenarioDependencies(item, bootstrapOpts, newStartSession(ctx)); err != nil {
			return PhaseResult{}, err
		}
	}

	var envResult ports.Environment
	if opts.ProjectMode {
		envResult, err = r.Ports.BuildProjectEnvironment(item)
		if err != nil {
			return PhaseResult{}, err
		}
	} else {
		// A standalone phase does not own the scenario's listener lifecycle.
		// Fixed-port orphan cleanup belongs to executeStart, after start
		// arbitration, and must not terminate a currently serving instance.
		envResult, err = r.prepareScenarioEnvironmentWithCleanup(ctx, item, disabledRuntimeRegistrySession(), false)
		if err != nil {
			return PhaseResult{}, err
		}
	}

	env := make(map[string]string, len(envResult.EnvVars)+startEnvironmentExtraSlots)
	for key, value := range envResult.EnvVars {
		env[key] = value
	}
	if opts.ProjectMode {
		if err := r.applyManifestAuthentication(ctx, item, env); err != nil {
			return PhaseResult{}, err
		}
	}
	if opts.ManageRuntime {
		env["TEST_MANAGE_RUNTIME"] = phasesTrue
	} else if opts.AllowSkipMissingRuntime {
		env["TEST_ALLOW_SKIP_MISSING_RUNTIME"] = phasesTrue
	}
	if strings.TrimSpace(os.Getenv("GOWORK")) == "" {
		mode := strings.ToLower(strings.TrimSpace(os.Getenv("VROOLI_SCENARIO_GOWORK")))
		if mode != "on" && mode != "auto" {
			env["GOWORK"] = "off"
		}
	}

	var result PhaseResult
	logPath, _ := process.ScenarioLifecycleLogPath(r.Home, instanceLogName(item))
	meta, runErr := r.runWithLifecycleLog(lifecycleLogContext{Scenario: instanceLogName(item), Operation: "phase", Phase: phaseName, RunID: strings.TrimSpace(opts.RunID)}, func(logWriter, childWriter io.Writer) error {
		var executeErr error
		result, executeErr = r.executePhaseDetailed(ctx, setupItem, phaseName, env, logWriter, childWriter, false)
		return executeErr
	})
	result.RunID = meta.RunID
	result.StartedAt = meta.StartedAt
	result.EndedAt = meta.EndedAt
	result.LogFile = logPath
	result.ExitCode = extractExitCode(runErr)
	if runErr != nil {
		r.logError("Scenario phase failed", runErr, logx.AttrScenario, item.Slug, logx.AttrPhase, phaseName)
		return result, runErr
	}
	r.logInfo("Scenario phase completed",
		logx.AttrScenario, item.Slug,
		logx.AttrPhase, phaseName,
		logx.AttrStatus, result.Status,
		"executed_steps", result.ExecutedSteps,
		"skipped_steps", result.SkippedSteps,
	)
	return result, nil
}

// RunPhaseDetailedContext is the explicit cancellation-aware phase entry
// point. The legacy method remains available to callers that do not need a
// cancellation context.
func (r *Runner) RunPhaseDetailedContext(ctx context.Context, name, phaseName string, opts PhaseOptions) (PhaseResult, error) {
	opts.Context = ctx
	return r.RunPhaseDetailed(name, phaseName, opts)
}

func phaseRequiresBootstrap(phaseName string) bool {
	switch strings.TrimSpace(phaseName) {
	case phasesDevelop:
		return true
	default:
		return false
	}
}

// ExecutePhaseDetailed runs a phase's steps. logWriter receives orchestrator
// messages (infof/warnf headers, slog text if routed there); childWriter
// receives raw child-process stdout for foreground steps. Callers that do
// not need to split the two can pass the same writer for both
// (tests/io.Discard). Production callers should provide a logWriter that
// tees to the scenario lifecycle log file plus the console at the current
// verbosity, and a childWriter that tees to the log file plus the console
// only at verbose — see runWithLifecycleLog.
func (r *Runner) ExecutePhaseDetailed(item scenario.Scenario, phaseName string, env map[string]string, logWriter io.Writer, childWriter io.Writer) (PhaseResult, error) {
	return r.executePhaseDetailed(context.Background(), item, phaseName, env, logWriter, childWriter, false)
}
