package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/lifecycle/retainedruntime"
	"github.com/vrooli/vrooli/internal/lifecycle/transition"
	"github.com/vrooli/vrooli/internal/logx"
	"github.com/vrooli/vrooli/internal/operatorstate"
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
	op, _, err := r.readPriorOperation(ctx, name, variant)
	return op, err
}

// A retained fence owner may be older than the latest operation. Only an
// interrupted latest operation is eligible to recover an unfinished cutover.
func (r *Runner) readPriorOperation(ctx context.Context, name, variant string) (*scenarioruntime.StartOperation, bool, error) {
	latest := true
	store, err := r.runtimeDeps().runtimeRegistry(ctx, r.Home)
	if err != nil {
		return nil, false, err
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
			latest = false
		} else if !errors.Is(ownerErr, scenarioruntime.ErrNotFound) {
			readErr = ownerErr
		}
	}
	closeErr := store.Close()
	if errors.Is(readErr, scenarioruntime.ErrNotFound) {
		readErr = nil
	}
	if readErr != nil || closeErr != nil {
		return nil, false, errors.Join(readErr, closeErr)
	}
	if op.OperationID == "" {
		return nil, false, nil
	}
	return &op, latest, nil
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
	if opts.priorStartOperation == nil && opts.priorStartOperationErr == nil {
		op, latest, err := r.readPriorOperation(ctxOrBackground(opts.Context), name, opts.Variant)
		opts.priorStartOperation = op
		opts.priorStartOperationErr = err
		if latest && interruptedRetainedCutover(op, opts) {
			if !supportsRetainedRecovery(opts) {
				return Result{}, fmt.Errorf("interrupted retained cutover requires matching start options")
			}
			return r.relaunchRetained(*op, opts)
		}
	}
	return r.startAttemptLocked(name, opts, session)
}

// One invocation admits exactly one operation. A failed retained restart can
// hand off to a single selection-free recovery attempt under the same lock.
func (r *Runner) startAttemptLocked(name string, opts StartOptions, session *startSession) (result Result, returnErr error) {
	// Both normal launches and retained recovery accept zero-value options.
	// Every operation in this attempt, including cold admission, needs a context.
	opts.Context = ctxOrBackground(opts.Context)
	releaseLeasesOnFailure := false
	defer func() {
		if releaseLeasesOnFailure && returnErr != nil && !errors.Is(returnErr, errCandidateMayBeRunning) {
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
	var selectionChange retainedruntime.SelectionChange
	var cutover *retainedCutover
	var launchSucceeded bool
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
			opts.lifecycleOperationID = ""
			return
		}
		opts.startRecorder = candidate
		opts.lifecycleOperationID = candidate.operationID()
		detachRecorder = r.attachSink(candidate)
	}
	defer func() {
		relaunch := false
		if recorder != nil {
			rollbackReleaseID, rollbackOperationID, rollbackError := "", "", ""
			rollbackAttempted := returnErr != nil && !launchSucceeded && selectionChange.RetainedReplacement() && !errors.Is(returnErr, errCandidateMayBeRunning)
			if rollbackAttempted {
				rollbackCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				rollbackSelection, rollbackErr := r.restoreRuntimeSelection(rollbackCtx, selectionChange, opts.CustomPath)
				cancel()
				if rollbackErr == nil {
					rollbackReleaseID, rollbackOperationID = rollbackSelection.ReleaseID, rollbackSelection.OperationID
					relaunch = restartStopCompleted && cutover != nil && opts.Context.Err() == nil
					if relaunch {
						returnErr = fmt.Errorf("%w (prior retained selection restored; check the recovery start for readiness)", returnErr)
					} else {
						returnErr = fmt.Errorf("%w (prior retained selection restored; check scenario status and start the selected release if stopped)", returnErr)
					}
				} else {
					rollbackError = rollbackErr.Error()
					returnErr = errors.Join(returnErr, fmt.Errorf("retained rollback blocked; check current selection, ownership and state compatibility before retrying: %w", rollbackErr))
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
			view := EvaluateStartOperation(recorder.op, r.runtimeDeps().isPIDRunning, r.runtimeDeps().now(), nil)
			result.StartOperation = &view
		}
		if detachRecorder != nil {
			detachRecorder()
		}
		if relaunch {
			recovered, err := r.relaunchRetained(recorder.op, opts)
			if err != nil {
				returnErr = errors.Join(returnErr, fmt.Errorf("automatic retained recovery failed; inspect ownership and provider admission: %w", err))
			} else {
				releaseLeasesOnFailure = false
				returnErr = fmt.Errorf("%w (prior release recovered in instance %s)", returnErr, recovered.RuntimeInstanceID)
			}
		}
	}()
	if opts.RetainedReleaseID != "" || opts.ExpectedRetainedReleaseID != "" {
		candidate, beginErr := r.beginStartOperationRecord(name, opts)
		if beginErr != nil {
			return Result{}, beginErr
		}
		attachRecorder(candidate)
		if selectionChange, err = r.selectRequestedRuntime(name, opts); err != nil {
			return Result{}, err
		}
		if selectionChange.RetainedReplacement() {
			cutover, err = r.observeRetainedCutover(name, opts, selectionChange)
			if err != nil {
				r.logWarn("Automatic retained relaunch unavailable", logx.AttrScenario, name, "reason", err.Error())
			}
			r.publish(ProgressEvent{Kind: EventRuntimeIdentitySelected, Scenario: name,
				RuntimeReleaseID: opts.RetainedReleaseID, RuntimeReleaseOperationID: opts.lifecycleOperationID})
		}
	}
	if opts.stopFirst && !isExecutionOwner(name) {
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
		// running instance serving (O14), as an ordinary unhealthy replacement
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
		if err := r.fenceReplacement(item, &opts); err != nil {
			return Result{}, err
		}
		providerFencePreparedForRestart = opts.providerFence != nil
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
		if err := recorder.recordRetainedStop(cutover, opts.providerFence); err != nil {
			return Result{}, err
		}
		opts.stopFirst = false
		opts.restartAfterStop = true
		opts.reuseDependencyStateAfterStop = true
		releaseLeasesOnFailure = true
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
	// A subsequent admission failure must not point selection away from
	// the replacement that is already serving.
	launchSucceeded = true
	releaseLeasesOnFailure = false
	if opts.providerFence == nil && recorder != nil {
		opts.providerFence = recorder.providerFence
	}
	if opts.providerFence == nil && opts.priorStartOperationErr == nil {
		if err := recoverColdAdmission(opts.Context, result, opts.priorStartOperation, recorder.linkProviderFence); err != nil {
			return Result{}, errors.Join(errCandidateMayBeRunning, fmt.Errorf("recover provider admission for %q: %w", name, err))
		}
	}
	if err := opts.providerFence.resumeAtReplacement(opts.Context, result); err != nil {
		return Result{}, errors.Join(errCandidateMayBeRunning, fmt.Errorf("resume lifecycle fence for %q: %w", name, err))
	}
	r.publishStartCompletion(name, opts, result)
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

// startScenario is the one door every start goes through: asked for by name, by
// another app that needs it, or as the second half of a restart.
func (r *Runner) startScenario(item scenario.Scenario, opts StartOptions, session *startSession) (result Result, returnErr error) {
	mode, err := r.admitMode(session.context(), item, &opts)
	if err != nil {
		return Result{}, err
	}
	if mode == operatorstate.ModeWhenNeeded {
		// Without a hold it would be put to sleep the moment it answers.
		if err := r.keepAwake(session.context(), item); err != nil {
			return Result{}, err
		}
		defer func() {
			if returnErr == nil {
				returnErr = r.keepAwake(session.context(), item)
			}
		}()
	}
	if _, err := item.Manifest.ArtifactHealthChecks(); err != nil {
		return Result{}, fmt.Errorf("validate scenario %q artifact health: %w", item.Slug, err)
	}
	if opts.recoveryOf != "" && (item.RetainedReleaseID != opts.recoverySelection.ReleaseID || item.RetainedSelectionOperationID != opts.recoverySelection.OperationID) {
		return Result{}, retainedruntime.ErrSelectionConflict
	}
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
	// Agent Manager's ordinary restart preserves executors, so dependencies
	// must be checked while its owner still serves. A healthy existing resource
	// is reused without a potentially unbounded model/configuration ensure,
	// matching the normal post-stop restart behavior for other scenarios.
	// Other explicit restarts retain their interruption-first contract.
	preparingOwnerRestart := opts.stopFirst && isExecutionOwner(item.Slug)
	if (!opts.stopFirst || preparingOwnerRestart) && !opts.reuseDependencyStateAfterStop {
		dependencyOpts := opts
		if preparingOwnerRestart {
			dependencyOpts.restartAfterStop = true
		}
		failedDeps, failedResources, err = r.bootstrapScenarioDependencies(item, dependencyOpts, branch)
		if err != nil {
			return Result{}, err
		}
	}

	forceSetup := forceSetupFor(opts, item.Slug)
	observed, err := r.observeRuntime(item, opts, forceSetup, branch)
	if err != nil {
		return Result{}, err
	}
	switch action := transition.Decide(observed.Facts); action {
	case transition.Block:
		return Result{}, observed.View.blockedTransition(item.Slug)
	case transition.Launch:
	case transition.Reuse:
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
		snapshot, instance := observed.Snapshot, observed.View.Instance
		if err := r.recordReusedHealth(session.context(), item, instance, snapshot); err != nil {
			return Result{}, err
		}
		health := snapshot.Status
		if health == scenarioruntime.HealthStatusNotConfigured {
			health = scenarioruntime.StatusRunning
		}
		r.logInfo("Reusing serving scenario", logx.AttrScenario, item.Slug, logx.AttrStatus, health, "registry_instance", instance.InstanceID, "freshness", observed.Facts.Freshness, "reasons", observed.Reasons)
		return Result{
			Scenario: item, AllocatedPorts: observed.View.Ports, Health: health, FailedDependencies: failedDeps, FailedResources: failedResources,
			AlreadyRunning: true, Freshness: observed.Facts.Freshness, FreshnessReasons: observed.Reasons,
			RuntimeInstanceID: instance.InstanceID, RuntimeReleaseID: instance.RuntimeReleaseID, RuntimeReleaseOperationID: instance.RuntimeReleaseOperationID, RuntimeBuildIdentity: instance.BuildIdentity,
			HealthBuildIdentity: snapshot.BuildIdentity, HealthRuntimeReleaseID: snapshot.RuntimeReleaseID, HealthRuntimeReleaseOperationID: snapshot.RuntimeReleaseOperationID, HealthStartOperationID: snapshot.StartOperationID,
		}, nil
	case transition.Replace, transition.Reconcile:
		r.logDebug("Stopping existing instance before start", logx.AttrScenario, item.Slug, "action", action, "facts", observed.Facts)
		// Build the replacement while the current instance still owns the
		// serving process, so a failed build leaves it serving. An explicit
		// restart that reaches here (Agent Manager's self-restart; other
		// scenarios prepare in prepareRestartBeforeStop) builds first only
		// when its build is stale or forced.
		if observed.View.Authoritative && string(observed.View.Instance.Status) != scenarioruntime.StatusFailed &&
			(!opts.stopFirst || observed.Facts.Freshness == transition.Stale || forceSetup) {
			if err := r.prepareReplacementArtifacts(ctxOrBackground(opts.Context), item, observed.View, forceSetup, opts.Operation, opts.lifecycleLogRunID, observed.BuildEnv); err != nil {
				return Result{}, err
			}
			// The replacement was staged while serving. Do not force it twice.
			forceSetup = false
		}
		if err := r.fenceReplacement(item, &opts); err != nil {
			return Result{}, err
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
	default:
		return Result{}, fmt.Errorf("cannot start %s with incomplete observations: %+v", item.Slug, observed.Facts)
	}
	if opts.stopFirst && !preparingOwnerRestart {
		failedDeps, failedResources, err = r.bootstrapScenarioDependencies(item, opts, branch)
		if err != nil {
			return Result{}, err
		}
	}
	// A replacement just published artifacts. Its earlier freshness observations
	// belong to the old generation. Only the evaluation cache is discarded.
	if observed.View.Authoritative {
		branch = newStartSession(branch.context())
	}
	return r.executeStart(item, opts, forceSetup, branch, failedDeps, failedResources)
}

// fenceReplacement links admission to this exact durable attempt before any
// teardown. Top-level, recovery and recursive replacement share this protocol.
func (r *Runner) fenceReplacement(item scenario.Scenario, opts *StartOptions) error {
	if opts.providerFence != nil {
		return nil
	}
	rec := opts.startRecorder
	missing := func() error {
		return fmt.Errorf("provider fence for %q requires a durable start-operation link", item.Slug)
	}
	link := func(id string) error {
		if rec == nil {
			return missing()
		}
		return rec.linkProviderFence(id)
	}
	rec.beginAndFlushStep(startStepProviderFence, r.runtimeDeps().now())
	fence, err := r.prepareProviderFenceWithLink(opts.Context, item, opts.ForceLifecycle, opts.LifecycleOverrideReason, opts.providerFenceOperationID, opts.priorStartOperation, opts.priorStartOperationErr, link)
	if err != nil {
		return err
	}
	if fence != nil {
		if rec == nil {
			return missing()
		}
		opts.providerFence = fence
		opts.providerFenceOperationID = fence.operationID
		rec.setProviderFence(fence)
	}
	rec.completeAndFlushStep(startStepProviderFence, r.runtimeDeps().now())
	return nil
}
