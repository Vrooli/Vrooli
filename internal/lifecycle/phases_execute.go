package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/vrooli/vrooli/internal/logx"
	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/scenario"
)

//nolint:gocyclo // phase execution coordinates setup, command, timeout, log, and cleanup outcomes.
func (r *Runner) executePhaseDetailed(ctx context.Context, item scenario.Scenario, phaseName string, env map[string]string, logWriter io.Writer, childWriter io.Writer, forceSetup bool) (PhaseResult, error) {
	if item.RetainedReleaseID != "" {
		if phaseName != phasesDevelop && phaseName != "stop" {
			return PhaseResult{}, fmt.Errorf("phase %s cannot mutate a retained runtime", phaseName)
		}
		verified, err := r.runtimeReleaseStore().Verify(ctxOrBackground(ctx), item.Slug, item.Variant, item.RetainedReleaseID)
		if err != nil {
			return PhaseResult{}, err
		}
		item, err = r.bindRetainedRuntime(item, verified)
		if err != nil {
			return PhaseResult{}, err
		}
		for _, key := range []string{"NODE_OPTIONS", "NODE_PATH"} {
			if env[key] != "" {
				return PhaseResult{}, fmt.Errorf("retained runtime cannot use external Node loader override %s", key)
			}
		}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if item.RetainedReleaseID == "" && phaseName != "stop" {
		binDir, err := EnsureNode(ctx, r.Home, item)
		if err != nil {
			return PhaseResult{}, fmt.Errorf("resolve the Node.js runtime of %s: %w", item.Slug, err)
		}
		if binDir != "" {
			env = cloneStringMap(env)
			if env == nil {
				env = make(map[string]string)
			}
			env[nodeRuntimePathEnv] = binDir
		}
	}
	if item.Packaged {
		env = packagedRunEnvironment(env)
	}
	if childWriter == nil {
		childWriter = logWriter
	}
	phase, ok := lookupPhase(item.Manifest, phaseName)
	derivedComponentPhase := len(item.Manifest.Components) > 0 && (phaseName == phasesSetup || phaseName == phasesDevelop)
	if !ok && !derivedComponentPhase {
		r.logDebug("Scenario phase not defined", logx.AttrScenario, item.Slug, logx.AttrPhase, phaseName)
		return undefinedPhaseResult(item.Slug, phaseName), nil
	}
	if !phaseDefined(phase) && !derivedComponentPhase {
		r.logDebug("Scenario phase empty; treating as undefined", logx.AttrScenario, item.Slug, logx.AttrPhase, phaseName)
		return undefinedPhaseResult(item.Slug, phaseName), nil
	}
	result := PhaseResult{
		Scenario: item.Slug,
		Phase:    phaseName,
		Defined:  true,
		Status:   PhaseExecutionSkipped,
	}
	steps := declaredPhaseSteps(item.Manifest, phaseName, phase.Steps)
	if phaseName == phasesSetup && !item.Packaged {
		buildItem, selectionErr := setupComponentSelection(item, env)
		if selectionErr != nil {
			return result, selectionErr
		}
		dependencyItem := buildItem
		if len(steps) > 0 {
			dependencyItem = item
		}
		// Reconcile repository-level generated owners before taking the
		// scenario-sized Proto lock to avoid lock inversion. Component-only
		// phases have a declared file-dependency closure. Authored setup steps
		// may consume generated owners outside that closure.
		//
		// An engaged serving instance whose capture froze its shared sources
		// builds against the frozen copies (generated outputs included), not
		// the repository's: regenerating the repository from working-tree
		// schemas would neither help it nor be safe (a broken candidate
		// schema would fail the live start).
		frozen, frozenSources, sourceErr := r.servingBuildSources(ctx, item, env)
		if sourceErr != nil {
			return result, sourceErr
		}
		if frozenSources {
			_, _ = fmt.Fprintf(logWriter, "serving-tree event=frozen-shared engagement=%q capture_id=%q proto_artifact_id=%q source_dir=%q\n", frozen.Slug, frozen.CaptureID, frozen.ProtoArtifactID, item.SourcePath())
		} else if !carriesBuilds(item) {
			// Release targets consume published package outputs from the immutable
			// bundle. Repo-wide regeneration belongs to the source build, not to a
			// release start that may have no package toolchains or manifests.
			if err := provisionGeneratedPackages(packageRepoRootFor(r, item), r.Home, childWriter, logWriter, derivedComponentPhase && len(steps) == 0); err != nil {
				return result, fmt.Errorf("provision repository-generated packages: %w", err)
			}
		}
		setupLockRelease, lockErr := r.acquireProtoSetupLock(ctx, dependencyItem, env, logWriter)
		if lockErr != nil {
			return result, lockErr
		}
		defer setupLockRelease()
		if err := r.provisionSharedPackages(ctx, dependencyItem, env, logWriter, childWriter); err != nil {
			return PhaseResult{}, err
		}
		verdicts, err := r.evaluateSetupVerdictsWithBuildEnvContext(ctx, buildItem, forceSetup, env)
		if err != nil {
			return result, err
		}
		built, err := r.buildDeclaredComponents(ctx, buildItem, env, childWriter, componentBuildPlan{force: forceSetup, verdicts: verdicts.ByComponent, capture: frozen})
		if err != nil {
			return result, err
		}
		result.ExecutedSteps += built
		if built > 0 {
			result.Status = PhaseExecutionCompleted
		}
	}
	lifecycleLogPath, err := process.ScenarioLifecycleLogPath(r.Home, instanceLogName(item))
	if err != nil {
		return result, err
	}
	for index, step := range steps {
		if len(step.Exec) == 0 {
			continue
		}
		ok, reason, err := stepConditionsMet(item, step.Condition, env)
		if err != nil {
			return result, err
		}
		if !ok {
			r.infof(logWriter, "[%d/%d] Skipping %s - %s", index+1, len(steps), step.Name, reason)
			r.logDebug("Skipping lifecycle step",
				logx.AttrScenario, item.Slug,
				logx.AttrPhase, phaseName,
				logx.AttrStep, step.Name,
				"reason", reason,
			)
			result.SkippedSteps++
			continue
		}
		if _, component, isComponent := componentForStep(item.Manifest, step.Name); isComponent {
			ok, reason, err = stepConditionsMet(item, component.Run.Condition, env)
			if err != nil {
				return result, err
			}
			if !ok {
				r.infof(logWriter, "[%d/%d] Skipping %s - %s", index+1, len(steps), step.Name, reason)
				result.SkippedSteps++
				continue
			}
		}

		r.infof(logWriter, "[%d/%d] %s", index+1, len(steps), step.Name)
		r.logDebug("Executing lifecycle step",
			logx.AttrScenario, item.Slug,
			logx.AttrPhase, phaseName,
			logx.AttrStep, step.Name,
			"background", step.Background,
		)

		if step.Background {
			if err := r.startTrackedProcessContext(ctx, item, phaseName, step, env); err != nil {
				return result, err
			}
			result.ExecutedSteps++
			result.Status = PhaseExecutionCompleted
			continue
		}

		sink := newStepSink(childWriter)
		stepErr := r.runStepWithRetry(ctx, item, phaseName, step, env, childWriter, sink, logWriter)
		sink.Flush()
		if stepErr != nil {
			if phaseName == "stop" {
				r.warnf(logWriter, "Stop step completed with non-zero exit: %s", step.Name)
				r.logWarn("Stop lifecycle step returned non-zero exit but execution will continue",
					logx.AttrScenario, item.Slug,
					logx.AttrPhase, phaseName,
					logx.AttrStep, step.Name,
				)
				result.ExecutedSteps++
				result.Status = PhaseExecutionCompleted
				continue
			}
			// A step may declare that its own failure is not the phase's
			// failure. Honour that before treating the error as fatal. A
			// cancelled context is never tolerable: the operator asked to stop.
			if stepOnError(step) == onErrorContinue && !errors.Is(stepErr, context.Canceled) {
				r.warnf(logWriter, "Step %s failed but declares on_error=continue: %v", step.Name, stepErr)
				r.logWarn("Lifecycle step failed but declares on_error=continue",
					logx.AttrScenario, item.Slug,
					logx.AttrPhase, phaseName,
					logx.AttrStep, step.Name,
					logx.AttrError, stepErr,
				)
				result.ExecutedSteps++
				result.FailedTolerated++
				result.Status = PhaseExecutionCompleted
				continue
			}
			// Replay the tail of the failing step to stderr so users never
			// have to rerun with --verbose just to see the compiler/linker
			// error. Skip replay on context.Canceled (the user interrupted
			// — the log file already has everything).
			if r.Verbosity != VerbosityVerbose && !errors.Is(stepErr, context.Canceled) && r.Err != nil {
				sink.ReplayTo(r.Err, item.Slug+" "+phaseName+" "+step.Name, lifecycleLogPath)
			}
			return result, newPhaseStepError(item.Slug, phaseName, step.Name, lifecycleLogPath, stepErr)
		}
		result.ExecutedSteps++
		result.Status = PhaseExecutionCompleted
	}

	return result, nil
}

// Step error policy. The manifest schema has always accepted on_error and
// retry, and the executor never read either: a step declaring itself tolerable
// still aborted its phase. These give the declared contract an implementation.
const (
	onErrorStop     = "stop"
	onErrorContinue = "continue"
	onErrorRetry    = "retry"

	// defaultRetryAttempts applies when a step asks to retry without saying
	// how many times.
	defaultRetryAttempts = 3
	// defaultRetryDelay is the pause before a second attempt when none is
	// declared.
	defaultRetryDelay = 500 * time.Millisecond
	// maxRetryDelay caps exponential growth so a mis-declared backoff cannot
	// stall a phase indefinitely.
	maxRetryDelay = 30 * time.Second
)

// stepOnError resolves a step's declared policy. An unset or unrecognised
// value is "stop", which is both the safe default and the historical behaviour.
func stepOnError(step scenario.PhaseStep) string {
	switch step.OnError {
	case onErrorContinue:
		return onErrorContinue
	case onErrorRetry:
		return onErrorRetry
	default:
		return onErrorStop
	}
}
