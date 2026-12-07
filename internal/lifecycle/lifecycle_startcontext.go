package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/logx"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// StartContext is the explicit cancellation-aware entry point. Start keeps
// the historical argument order for library compatibility; new callers should
// prefer this form so the operation context cannot be omitted accidentally.
func (r *Runner) StartContext(ctx context.Context, name string, opts StartOptions) (Result, error) {
	opts.Context = ctx
	return r.Start(name, opts)
}

func (r *Runner) latestStartOperationSnapshot(ctx context.Context, name, variant string) (*scenarioruntime.StartOperation, error) {
	store, err := r.runtimeDeps().runtimeRegistry(ctx, r.Home)
	if err != nil {
		return nil, err
	}
	op, readErr := store.GetLatestStartOperation(ctx, name, variant)
	if readErr == nil {
		op.Status = EvaluateStartOperation(op, r.runtimeDeps().isPIDRunning, r.runtimeDeps().now(), nil).Status
	}
	if readErr == nil && op.FenceOperationID == "" && op.IsTerminal() {
		// A newer failed preparation or successful warm reuse may never reach
		// negotiation. Its empty link must not hide the retained terminal owner
		// of a closed fence. A newer linked success still ends that lineage.
		if owner, ownerErr := store.GetStartOperationFenceRecoveryOwner(ctx, name, variant); ownerErr == nil {
			op = owner
		} else if !errors.Is(ownerErr, scenarioruntime.ErrNotFound) {
			readErr = ownerErr
		}
	}
	closeErr := store.Close()
	if errors.Is(readErr, scenarioruntime.ErrNotFound) {
		readErr = nil
	}
	if readErr != nil || closeErr != nil {
		return nil, errors.Join(readErr, closeErr)
	}
	if op.OperationID == "" {
		return nil, nil
	}
	return &op, nil
}

// startLocked is the lock-free body of Start. Callers must already hold the
// per-scenario advisory lock for `name` (acquireScenarioLock). Used by Start
// and Restart to avoid double-acquiring the lock from the same goroutine.
func (r *Runner) startLocked(name string, opts StartOptions, session *startSession) (result Result, returnErr error) {
	if strings.TrimSpace(opts.lifecycleLogRunID) == "" {
		opts.lifecycleLogRunID = lifecycleRunID(time.Now().UTC())
	}
	if err := validateInstanceStorageRoot(opts.InstanceStorageRoot); err != nil {
		return Result{}, err
	}
	if err := r.normalizeStartVariantDependencies(name, &opts); err != nil {
		return Result{}, err
	}
	if opts.priorStartOperation == nil && opts.priorStartOperationErr == nil {
		op, err := r.latestStartOperationSnapshot(ctxOrBackground(opts.Context), name, opts.Variant)
		opts.priorStartOperation = op
		opts.priorStartOperationErr = err
	}
	preserveDependencyLeases := false
	defer func() {
		if preserveDependencyLeases && returnErr != nil {
			_ = r.releaseDependencyLeasesForConsumer(opts.Context, name, opts.Variant, "scenario restart failed")
		}
	}()
	var item scenario.Scenario
	var err error
	var restartStopStartedAt time.Time
	var recorder *startOperationRecorder
	var detachRecorder func()
	var providerFencePreparedForRestart bool
	var restartStopCompleted bool
	var retainedSelectionUpdated bool
	defer func() {
		// If an emergency replacement fails before the old process is stopped,
		// restore its process-local admission fence so a failed restart cannot
		// strand a healthy instance returning 503. Once stop completes, the
		// fence belongs to the replacement protocol and must remain in force.
		if returnErr != nil && opts.ForceLifecycle && providerFencePreparedForRestart && !restartStopCompleted {
			rollbackCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			resumeErr := opts.providerFence.resume(rollbackCtx)
			cancel()
			if resumeErr != nil {
				returnErr = errors.Join(returnErr, fmt.Errorf("reopen provider admission after pre-stop restart failure: %w", resumeErr))
			}
		}
	}()
	attachRecorder := func(candidate *startOperationRecorder) {
		recorder = candidate
		if candidate == nil {
			return
		}
		opts.startRecorder = candidate
		opts.lifecycleOperationID = candidate.operationID()
		detachRecorder = r.attachSink(candidate)
	}
	defer func() {
		if recorder != nil {
			rollbackReleaseID, rollbackOperationID, rollbackError := "", "", ""
			rollbackAttempted := returnErr != nil && retainedSelectionUpdated && opts.RetainedReleaseID != "" && opts.RetainedReleaseID != "source" &&
				opts.ExpectedRetainedReleaseID != "" && opts.ExpectedRetainedReleaseID != "source" &&
				opts.RetainedReleaseID != opts.ExpectedRetainedReleaseID
			if rollbackAttempted {
				rollbackCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				rollbackSelection, rollbackErr := r.runtimeReleaseStore().RollbackPrevious(
					rollbackCtx, name, opts.Variant, opts.RetainedReleaseID, opts.lifecycleOperationID+"-rollback",
				)
				cancel()
				if rollbackErr == nil {
					rollbackReleaseID, rollbackOperationID = rollbackSelection.ReleaseID, rollbackSelection.OperationID
				} else {
					rollbackError = rollbackErr.Error()
				}
				if rollbackErr != nil {
					returnErr = errors.Join(returnErr, fmt.Errorf("restore previous retained runtime selection after failed replacement: %w", rollbackErr))
				}
			}
			// Preparation and fence failures happen before startWithState can
			// publish its terminal event. They are failed attempts, not lost
			// initiators; attachers must receive the actual failure and recovery result.
			if returnErr != nil && !recorder.op.IsTerminal() {
				r.publish(ProgressEvent{
					Kind: EventOperationFailed, Scenario: name, Operation: defaultIfEmpty(opts.Operation, lifecycleOperationStart), Err: returnErr,
					RollbackSelectionReleaseID: rollbackReleaseID, RollbackSelectionOperationID: rollbackOperationID,
					RollbackSelectionError: rollbackError, RollbackSelectionAttempted: rollbackAttempted,
				})
			}
			recorder.close()
		}
		if detachRecorder != nil {
			detachRecorder()
		}
	}()
	if opts.RetainedReleaseID != "" || opts.ExpectedRetainedReleaseID != "" {
		candidate, beginErr := r.beginStartOperationRecord(name, opts)
		if beginErr != nil {
			return Result{}, beginErr
		}
		attachRecorder(candidate)
		if err := r.selectRequestedRuntime(name, opts); err != nil {
			return Result{}, err
		}
		retainedSelectionUpdated = true
	}
	if opts.stopFirst && name != "agent-manager" {
		item, err = r.loadScenarioVariant(name, opts.CustomPath, opts.Variant)
		if err != nil {
			return Result{}, err
		}
		// Admit this attempt before replacement preparation. Builds and drain
		// can take minutes while the old instance still serves; a waiter must
		// observe this operation rather than the previous successful start.
		if recorder == nil {
			candidate, beginErr := r.beginStartOperationRecord(name, opts)
			if beginErr != nil {
				return Result{}, beginErr
			}
			attachRecorder(candidate)
		}
		// Build and preflight before the stop: a restart whose replacement
		// cannot be built or whose host requirements fail must leave the
		// running instance serving (O14), as an ordinary stale replacement
		// does. When the build is fresh this costs only the layout, preflight
		// and freshness reads; the stop that follows is immediate.
		if err := r.prepareRestartBeforeStop(name, &opts); err != nil {
			return Result{}, err
		}
		// Fence the current provider after replacement preflight/build has
		// succeeded, but before issuing the stop. A failed drain must leave the
		// serving process untouched; a successful drain keeps provider admission
		// closed through replacement and is resumed only after the new instance
		// is healthy.
		linkFence := func(fenceID string) error {
			if recorder == nil {
				return fmt.Errorf("provider fence for %q requires a durable start-operation link", name)
			}
			return recorder.linkProviderFence(fenceID)
		}
		fenceStartedAt := r.runtimeDeps().now()
		recorder.beginAndFlushStep(startStepProviderFence, fenceStartedAt)
		opts.providerFence, err = r.prepareProviderFenceWithLink(opts.Context, item, opts.ForceLifecycle, opts.LifecycleOverrideReason, opts.providerFenceOperationID, opts.priorStartOperation, opts.priorStartOperationErr, linkFence)
		if err != nil {
			return Result{}, err
		}
		recorder.completeAndFlushStep(startStepProviderFence, r.runtimeDeps().now())
		providerFencePreparedForRestart = opts.providerFence != nil
		if opts.providerFence != nil {
			opts.providerFenceOperationID = opts.providerFence.operationID
			if recorder == nil {
				return Result{}, fmt.Errorf("provider fence for %q requires a durable start-operation link", name)
			}
			recorder.setProviderFence(opts.providerFence)
		}
		restartStopStartedAt = r.runtimeDeps().now()
		if err := r.stopLocked(name, StopOptions{
			Context: opts.Context, Variant: opts.Variant, CustomPath: opts.CustomPath, immediate: true,
		}); err != nil {
			return Result{}, err
		}
		restartStopCompleted = true
		if recorder != nil {
			recorder.markCompletedStep(startStepStop, restartStopStartedAt, r.runtimeDeps().now())
		}
		opts.stopFirst = false
		opts.restartAfterStop = true
		opts.reuseDependencyStateAfterStop = true
		preserveDependencyLeases = true
	}
	// Validate and converge the target descriptor after an explicit restart has
	// crossed the stop boundary. Ordinary starts retain the old preflight order.
	item, err = r.loadScenarioVariant(name, opts.CustomPath, opts.Variant)
	if err != nil {
		return Result{}, err
	}
	// Resolve engagement/source layout only after an explicit restart has
	// crossed the stop boundary. Engagement is a control-plane read and may
	// block; it must not keep an accepted provider effect alive during restart.
	if item, err = r.withSourceLayout(item); err != nil {
		return Result{}, err
	}
	// Create a durable attempt before any ordinary replacement stop. The record
	// is progress, except that its write-once fence link is the recovery proof
	// for a provider gate that must remain closed across a failed replacement.
	if recorder == nil {
		candidate, beginErr := r.beginStartOperationRecord(name, opts)
		if beginErr != nil {
			return Result{}, beginErr
		}
		attachRecorder(candidate)
	}
	if opts.hostRequirementsPreflighted == nil {
		if err := r.preflightStartTree(item, &opts); err != nil {
			return Result{}, fmt.Errorf("preflight host requirements for scenario %q: %w", name, err)
		}
	}

	_ = recorder // the deferred recorder remains attached for the full transaction
	r.publish(ProgressEvent{Kind: EventOperationStarted, Scenario: name, Operation: defaultIfEmpty(opts.Operation, lifecycleOperationStart)})
	r.logInfo("Scenario start requested",
		logx.AttrScenario, name,
		"best_effort", opts.BestEffort,
		"clean_stale", opts.CleanStale,
		"force_setup", opts.ForceSetup,
		"force_lifecycle", opts.ForceLifecycle,
		"lifecycle_override_reason", opts.LifecycleOverrideReason,
	)
	result, err = r.startWithState(name, opts, session)
	if err != nil {
		if cleanupErr := r.releaseStartSessionDemand(opts.Context, session); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("release dependency demand after failed start: %w", cleanupErr))
		}
		// When a durable recorder exists the enclosing defer first applies any
		// exact retained-selection rollback, then publishes the terminal failure
		// with its rollback result. Without a recorder preserve the event path.
		if recorder == nil {
			r.publish(ProgressEvent{Kind: EventOperationFailed, Scenario: name, Operation: defaultIfEmpty(opts.Operation, lifecycleOperationStart), Err: err})
		}
		r.logError("Scenario start failed", err, logx.AttrScenario, name)
		return Result{}, err
	}
	if opts.providerFence == nil && recorder != nil {
		opts.providerFence = recorder.providerFence
	}
	if err := opts.providerFence.resumeAtReplacement(opts.Context, result); err != nil {
		return Result{}, fmt.Errorf("resume lifecycle fence for %q: %w", name, err)
	}
	if !result.AlreadyRunning {
		// The reuse fast-path publishes its own AlreadyRunning completion
		// (with the "is already running" line) inside startScenario.
		r.publish(ProgressEvent{
			Kind: EventOperationCompleted, Scenario: name, Operation: defaultIfEmpty(opts.Operation, lifecycleOperationStart), Verdict: result.Health,
			RuntimeInstanceID: result.RuntimeInstanceID, RuntimeReleaseID: result.RuntimeReleaseID,
			RuntimeReleaseOperationID: result.RuntimeReleaseOperationID, RuntimeBuildIdentity: result.RuntimeBuildIdentity,
			HealthBuildIdentity: result.HealthBuildIdentity, HealthRuntimeReleaseID: result.HealthRuntimeReleaseID,
			HealthRuntimeReleaseOperationID: result.HealthRuntimeReleaseOperationID, HealthStartOperationID: result.HealthStartOperationID,
		})
	}
	r.logInfo("Scenario start completed",
		logx.AttrScenario, name,
		logx.AttrStatus, result.Health,
		"already_running", result.AlreadyRunning,
		"failed_dependencies", len(result.FailedDependencies),
	)
	return result, nil
}

// normalizeStartVariantDependencies validates the selected instance's routing
// override at the shared start/restart boundary, before explicit restart can
// prepare a provider fence or stop the serving instance.
func (r *Runner) normalizeStartVariantDependencies(name string, opts *StartOptions) error {
	if len(opts.VariantDependencies) == 0 {
		return nil
	}
	item, err := r.loadScenarioVariant(name, opts.CustomPath, opts.Variant)
	if err != nil {
		return err
	}
	names, err := normalizeVariantDependencies(item, opts.VariantDependencies)
	if err != nil {
		return err
	}
	opts.VariantDependencies = names
	return nil
}

func (r *Runner) startWithState(name string, opts StartOptions, session *startSession) (Result, error) {
	item, err := r.loadScenarioVariant(name, opts.CustomPath, opts.Variant)
	if err != nil {
		return Result{}, err
	}
	// Stamp the requested variant onto the descriptor so every downstream
	// registry/lock/port/storage derivation addresses this instance. Empty ⇒
	// live, so the pre-variant path is unchanged.
	if item, err = r.withSourceLayout(item); err != nil {
		return Result{}, err
	}
	// Port policy is enforced here rather than inside scenario.ReadService so
	// that Stop, Status, List, and other observation-only paths can still
	// operate on manifests whose ports pre-date the canonical bands.
	if err := scenario.ValidateManifestPorts(item.ServicePath, item.Manifest.Ports); err != nil {
		return Result{}, err
	}
	return r.startScenario(item, opts, session)
}

func (r *Runner) startScenario(item scenario.Scenario, opts StartOptions, session *startSession) (Result, error) {
	branch := session.childStack(item.Slug)
	// --clean-stale: reconcile stale runtime registry state (expired claims,
	// dead-owner instances) before the top-level start so a previous crash
	// doesn't block port allocation. Dependencies skip this (len(stack) > 0):
	// one reconcile per user-initiated start is enough.
	if opts.CleanStale && len(branch.stack) == 1 {
		r.logDebug("Reconciling stale runtime registry state before scenario start", logx.AttrScenario, item.Slug)
		if cleanErr := r.runtimeDeps().cleanStaleLocks(); cleanErr != nil {
			return Result{}, cleanErr
		}
	}
	if len(item.Manifest.Dependencies.Scenarios) > 0 {
		if err := r.snapshotDependencyDemandLeases(branch.context(), item, branch); err != nil {
			return Result{}, err
		}
	}
	var failedDeps, failedResources []string
	var err error
	// Agent Manager's ordinary restart preserves executors, so dependencies
	// must be checked while its owner still serves. A healthy existing resource
	// is reused without a potentially unbounded model/configuration ensure,
	// matching the normal post-stop restart behavior for other scenarios.
	// Other explicit restarts retain their interruption-first contract.
	preparingAgentRestart := opts.stopFirst && item.Slug == "agent-manager"
	if (!opts.stopFirst || preparingAgentRestart) && !opts.reuseDependencyStateAfterStop {
		dependencyOpts := opts
		if preparingAgentRestart {
			dependencyOpts.restartAfterStop = true
		}
		failedDeps, failedResources, err = r.bootstrapScenarioDependencies(item, dependencyOpts, branch)
		if err != nil {
			return Result{}, err
		}
	}

	forceSetup := forceSetupFor(opts, item.Slug)
	var observed runtimeObservation
	if !opts.restartAfterStop {
		observed, err = r.observeRuntime(item, forceSetup, branch)
		if err != nil {
			return Result{}, err
		}
	}
	plan := planStart(observed.planInput())
	if opts.stopFirst {
		plan = startPlan{Action: actionReplace, Causes: restartCauses{explicitRestart: true}}
	}
	switch plan.Action {
	case actionReuse:
		if !opts.DemandManaged && observed.View.Instance.SupervisionPolicy == scenarioruntime.SupervisionPolicyDemand {
			store, err := r.runtimeDeps().runtimeRegistry(session.context(), r.Home)
			if err != nil {
				return Result{}, err
			}
			_, retainErr := store.RetainExplicitInstance(session.context(), observed.View.Instance.InstanceID, observed.View.Instance.Generation)
			_ = store.Close()
			if retainErr != nil {
				return Result{}, fmt.Errorf("retain explicitly started scenario: %w", retainErr)
			}
		}
		health := scenario.EvaluateHealth(item.Manifest.HealthConfig(), observed.View.Ports)
		// A reused process can be addressed through a different component profile
		// than the one that produced its stored health row. Refresh the row using
		// this selected profile so status does not keep reporting filtered checks.
		healthSnapshot := r.observeScenarioAvailability(session.context(), item, observed.View.Ports, map[string]string{
			buildIdentityEnv:             observed.View.Instance.BuildIdentity,
			runtimeReleaseIDEnv:          observed.View.Instance.RuntimeReleaseID,
			runtimeReleaseOperationIDEnv: observed.View.Instance.RuntimeReleaseOperationID,
			startOperationIDEnv:          observed.View.Instance.StartOperationID,
		})
		if err := r.recordReusedHealth(session.context(), item, observed.View.Instance, healthSnapshot); err != nil {
			return Result{}, err
		}
		r.publish(ProgressEvent{Kind: EventOperationCompleted, Scenario: item.Slug, Verdict: health, AlreadyRunning: true})
		r.logInfo("Scenario already running and healthy",
			logx.AttrScenario, item.Slug,
			logx.AttrStatus, health,
			"registry_instance", observed.View.Instance.InstanceID,
		)
		return Result{
			Scenario:           item,
			AllocatedPorts:     observed.View.Ports,
			Health:             health,
			FailedDependencies: failedDeps,
			FailedResources:    failedResources,
			AlreadyRunning:     true,
		}, nil
	case actionReplace:
		// Running-but-unfit, or a stale registry row whose leftover claims
		// would collide with a fresh start.
		r.logDebug("Stopping existing instance before start",
			logx.AttrScenario, item.Slug, "reason", plan.Causes.String())
		// Build the replacement while the current instance still owns the
		// serving process, so a failed build leaves it serving. An explicit
		// restart that reaches here (Agent Manager's self-restart; other
		// scenarios prepare in prepareRestartBeforeStop) builds first only
		// when its build is stale or forced.
		if observed.View.Authoritative && string(observed.View.Instance.Status) != scenarioruntime.StatusFailed &&
			(!opts.stopFirst || observed.FreshnessStale || forceSetup) {
			if err := r.prepareReplacementArtifacts(ctxOrBackground(opts.Context), item, observed.View, forceSetup, opts.Operation, opts.lifecycleLogRunID); err != nil {
				return Result{}, err
			}
			if opts.stopFirst {
				forceSetup = false
			}
		}
		if opts.providerFence == nil {
			linkFence := func(fenceID string) error {
				if opts.startRecorder == nil {
					return fmt.Errorf("provider fence for %q requires a durable start-operation link", item.Slug)
				}
				return opts.startRecorder.linkProviderFence(fenceID)
			}
			fenceStartedAt := r.runtimeDeps().now()
			opts.startRecorder.beginAndFlushStep(startStepProviderFence, fenceStartedAt)
			opts.providerFence, err = r.prepareProviderFenceWithLink(opts.Context, item, opts.ForceLifecycle, opts.LifecycleOverrideReason, opts.providerFenceOperationID, opts.priorStartOperation, opts.priorStartOperationErr, linkFence)
			if err != nil {
				return Result{}, err
			}
			opts.startRecorder.completeAndFlushStep(startStepProviderFence, r.runtimeDeps().now())
			if opts.providerFence != nil {
				opts.providerFenceOperationID = opts.providerFence.operationID
				if opts.startRecorder == nil {
					return Result{}, fmt.Errorf("provider fence for %q requires a durable start-operation link", item.Slug)
				}
				opts.startRecorder.setProviderFence(opts.providerFence)
			}
		}
		if err := r.stopLocked(item.Slug, StopOptions{Context: opts.Context, Variant: item.Variant, CustomPath: opts.CustomPath, immediate: opts.stopFirst}); err != nil {
			return Result{}, err
		}
		if err := r.waitForInstanceReleased(opts.Context, item.Slug, item.Variant); err != nil {
			return Result{}, err
		}
		// The dependency graph was bootstrapped before replacing a stale or
		// unhealthy owner. Keep its current holds through the replacement, but
		// release holds for dependencies removed from the new manifest.
		consumerID := scenarioruntime.DependencyConsumerID(item.Slug, item.Variant)
		branch.markDependencyConsumerStopped(consumerID)
		currentLeases := branch.dependencyLeaseSetForConsumer(consumerID)
		if err := r.releaseDependencyLeasesForConsumerExcept(opts.Context, item.Slug, item.Variant, "scenario restart", currentLeases); err != nil {
			return Result{}, fmt.Errorf("release prior dependency demand: %w", err)
		}
	}
	if opts.stopFirst && !preparingAgentRestart {
		failedDeps, failedResources, err = r.bootstrapScenarioDependencies(item, opts, branch)
		if err != nil {
			return Result{}, err
		}
	}
	return r.executeStart(item, opts, forceSetup, branch, failedDeps, failedResources)
}
