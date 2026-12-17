package lifecycle

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/lifecycle/transition"
	"github.com/vrooli/vrooli/internal/logx"
	"github.com/vrooli/vrooli/internal/packagegov"
	resourcecontrol "github.com/vrooli/vrooli/internal/resources/control"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/tuning"
)

const (
	dependenciesParameterA = 2
	dependenciesParameterB = 3
	dependenciesParameterC = 8
)

type dependencyDecision struct {
	policy            string
	freshnessPolicy   string
	continueOnFailure bool
}

type dependencyBudgetContextKey struct{}

type resourceDependencyAction string

const (
	resourceDependencyFail    resourceDependencyAction = "fail"
	resourceDependencyDegrade resourceDependencyAction = "degrade"
	resourceDependencyReuse   resourceDependencyAction = "reuse"
	resourceDependencyStart   resourceDependencyAction = "start"
)

// Timeout/interval values for the dependency waits live in the lifecycle
// policy table (await.go: resourceReadyPolicy, dependencyLockPolicy).

// dependencyRestartReason explains why a dependency is being (re)started rather
// than reused. It is only ever called once the reuse fast-path has been
// rejected, so at least one of {not running, unhealthy, setup needed} always
// holds — there is no "nothing changed" arm to fall through to.
func dependencyRestartReason(running bool, healthy bool, setupNeeded bool, setupReasons []string) string {
	reasons := make([]string, 0, dependenciesParameterB)
	switch {
	case !running:
		reasons = append(reasons, "not running")
	case !healthy:
		reasons = append(reasons, "unhealthy")
	}
	if setupNeeded {
		if len(setupReasons) > 0 {
			reasons = append(reasons, "setup needed: "+strings.Join(setupReasons, "; "))
		} else {
			reasons = append(reasons, "setup needed")
		}
	}
	return strings.Join(reasons, "; ")
}

func resourceDependencyStartReason(status resourcecontrol.Status) string {
	reasons := make([]string, 0, dependenciesParameterB)
	if !status.Running {
		reasons = append(reasons, "not running")
	}
	if status.Healthy != nil && !*status.Healthy {
		reasons = append(reasons, "unhealthy")
	}
	if strings.TrimSpace(status.StatusCode) != "" && status.StatusCode != resourcecontrol.StatusCodeOK && status.StatusCode != resourcecontrol.StatusCodePlacementUndetermined {
		reasons = append(reasons, "status_code="+status.StatusCode)
	}
	if len(reasons) == 0 {
		return "not ready"
	}
	return strings.Join(reasons, "; ")
}

func (r *Runner) ensureDependencies(item scenario.Scenario, opts StartOptions, session *startSession) ([]string, error) {
	if len(item.Manifest.Dependencies.Scenarios) == 0 {
		return nil, nil
	}

	names := make([]string, 0, len(item.Manifest.Dependencies.Scenarios))
	for name := range item.Manifest.Dependencies.Scenarios {
		names = append(names, name)
	}
	slices.Sort(names)

	fanoutCtx, cancel := context.WithCancel(session.context())
	defer cancel()
	limit := dependencyConcurrencyLimit()
	sem := make(chan struct{}, limit)
	var wg sync.WaitGroup
	var mu sync.Mutex
	failed := []string{}
	var firstErr error
	for index, dependencyName := range names {
		index, dependencyName := index, dependencyName
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := fanoutCtx.Err(); err != nil {
				if dependencyCancellationOwnedBy(fanoutCtx, err) {
					r.publishDependencyCancellation(item.Slug, dependencyName, DependencyKindScenario, item.Manifest.Dependencies.Scenarios[dependencyName], opts.BestEffort, index, len(names), err)
				}
				return
			}
			select {
			case sem <- struct{}{}:
			case <-fanoutCtx.Done():
				if dependencyCancellationOwnedBy(fanoutCtx, fanoutCtx.Err()) {
					r.publishDependencyCancellation(item.Slug, dependencyName, DependencyKindScenario, item.Manifest.Dependencies.Scenarios[dependencyName], opts.BestEffort, index, len(names), fanoutCtx.Err())
				}
				return
			}
			defer func() { <-sem }()
			failedName, err := r.ensureDependency(fanoutCtx, item, opts, session, index, dependencyName, len(names))
			if err != nil {
				if dependencyCancellationOwnedBy(fanoutCtx, err) {
					r.publishDependencyCancellation(item.Slug, dependencyName, DependencyKindScenario, item.Manifest.Dependencies.Scenarios[dependencyName], opts.BestEffort, index, len(names), err)
					return
				}
				decision := resolveDependencyDecision(item.Manifest.Dependencies.Scenarios[dependencyName], opts.BestEffort)
				if decision.continueOnFailure {
					r.logWarn("Dependency operation failed within best-effort policy; continuing degraded",
						logx.AttrScenario, item.Slug,
						logx.AttrDependency, dependencyName,
						logx.AttrOperation, "start_dependency",
						"error", err.Error(),
					)
					mu.Lock()
					failed = append(failed, dependencyName)
					mu.Unlock()
					return
				}
				mu.Lock()
				if firstErr == nil {
					firstErr = err
					cancel()
				}
				mu.Unlock()
				return
			}
			if failedName != "" {
				mu.Lock()
				failed = append(failed, failedName)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	if err := fanoutCtx.Err(); err != nil {
		return nil, err
	}
	slices.Sort(failed)
	return failed, nil
}

func dependencyCancellationOwnedBy(ctx context.Context, err error) bool {
	if ctx == nil || err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		if isLocalDependencyBudget(ctx) {
			return false
		}
	}
	ownerErr := ctx.Err()
	return ownerErr != nil && errors.Is(err, ownerErr)
}

func withDependencyBestEffortTimeout(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	childDeadline, childHasDeadline := ctx.Deadline()
	parentDeadline, parentHasDeadline := parent.Deadline()
	if childHasDeadline && (!parentHasDeadline || childDeadline.Before(parentDeadline)) {
		ctx = context.WithValue(ctx, dependencyBudgetContextKey{}, true)
	}
	return ctx, cancel
}

func isLocalDependencyBudget(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	localBudget, _ := ctx.Value(dependencyBudgetContextKey{}).(bool)
	return localBudget
}

//nolint:gocyclo // dependency startup preserves freshness, ownership, and failure-policy branches.
func (r *Runner) ensureDependency(ctx context.Context, item scenario.Scenario, opts StartOptions, session *startSession, index int, dependencyName string, total int) (failedName string, returnErr error) {
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	default:
	}
	dependency := item.Manifest.Dependencies.Scenarios[dependencyName]
	callerContext := ctx
	consumerID := scenarioruntime.DependencyConsumerID(item.Slug, item.Variant)
	decision := resolveDependencyDecision(dependency, opts.BestEffort)
	if callerContext != nil {
		defer func() {
			// A consumer cancellation is authoritative even for try_start edges.
			// Only the dependency's own best-effort time budget may degrade.
			if callerContext.Err() != nil {
				failedName = ""
				returnErr = callerContext.Err()
			}
		}()
	}
	var cancelDependency context.CancelFunc
	if decision.continueOnFailure {
		ctx, cancelDependency = withDependencyBestEffortTimeout(ctx, tuning.DependencyBestEffortStartTimeout())
		defer cancelDependency()
	}
	if decision.policy == scenario.DependencyStartupPolicyIgnore {
		r.logDebug("Skipping ignored dependency", logx.AttrScenario, item.Slug, logx.AttrDependency, dependencyName)
		return "", nil
	}

	if session.contains(dependencyName) {
		if decision.continueOnFailure {
			r.logWarn("Deferring optional dependency already being started by an ancestor", logx.AttrScenario, item.Slug, logx.AttrDependency, dependencyName)
			return dependencyName, nil
		}
		return "", fmt.Errorf("circular scenario dependency detected involving %s", dependencyName)
	}

	dependencyItem, err := r.loadScenarioVariant(dependencyName, "", "")
	if err != nil {
		if decision.continueOnFailure {
			r.logWarn("Dependency could not be loaded; continuing in best-effort mode",
				logx.AttrScenario, item.Slug,
				logx.AttrDependency, dependencyName,
				logx.AttrOperation, "load_dependency",
			)
			return dependencyName, nil
		}
		return "", err
	}
	// Readiness is shared across this recursive start graph, but demand is
	// owned by each consumer. A sibling may already have started this runtime;
	// that lets us skip freshness/start arbitration, not the consumer's lease.
	reuse := func(afterWait bool) (string, error) {
		leaseID, err := r.acquireDependencyDemandLease(ctx, item, dependencyItem)
		if err != nil {
			if decision.continueOnFailure {
				r.logWarn("Could not retain optional dependency", logx.AttrScenario, item.Slug, logx.AttrDependency, dependencyName, "error", err.Error())
				return dependencyName, nil
			}
			return "", err
		}
		session.recordDependencyLease(consumerID, leaseID)
		session.markReady(dependencyName)
		r.publish(ProgressEvent{Kind: EventDependencyReused, Scenario: item.Slug, Dependency: dependencyName, AfterLockWait: afterWait, Index: index + 1, Total: total})
		return "", nil
	}
	if session.isReady(dependencyName) {
		return reuse(false)
	}

	dependencyView, err := r.lookupRegistryRuntime(ctx, dependencyItem)
	if err != nil {
		if decision.continueOnFailure {
			r.logWarn("Dependency registry lookup failed; continuing in best-effort mode",
				logx.AttrScenario, item.Slug,
				logx.AttrDependency, dependencyName,
				logx.AttrOperation, "lookup_dependency_runtime",
				"error", err.Error(),
			)
			return dependencyName, nil
		}
		return "", err
	}
	dependencyForceSetup := forceSetupFor(opts, dependencyItem.Slug)
	strictHealthy := r.registryRuntimeServingHealthy(ctx, dependencyItem, dependencyView, false)
	dependencyRunning := dependencyView.Authoritative
	// Optional edges and parent restarts cannot disrupt a serving dependency.
	reuseServing := opts.stopFirst || opts.restartAfterStop || decision.continueOnFailure
	if strictHealthy && reuseServing {
		return reuse(false)
	}
	// An explicit graph-wide force request still respects declared limits.
	if dependencyForceSetup && strings.TrimSpace(dependency.FreshnessPolicy) == "" {
		decision.freshnessPolicy = scenario.DependencyFreshnessPolicyRestartWhenStale
	}
	var freshnessStale bool
	var freshnessReasons []string
	if strictHealthy {
		obs := runtimeObservation{View: dependencyView, Facts: transition.Facts{Readiness: transition.Serving}}
		if err := r.observeFreshness(&obs, dependencyItem, dependencyForceSetup, session.withContext(ctx)); err != nil {
			if ctx.Err() != nil || decision.freshnessPolicy != scenario.DependencyFreshnessPolicyReuseRunning {
				return "", err
			}
			r.logWarn("Dependency freshness unknown", logx.AttrScenario, item.Slug, logx.AttrDependency, dependencyName, "error", err.Error())
			return reuse(false)
		}
		freshnessStale = obs.Facts.Freshness == transition.Stale
		freshnessReasons = obs.Reasons
		if !freshnessStale {
			return reuse(false)
		}
		handled, err := r.applyDependencyFreshnessPolicyContext(ctx, item, dependencyItem, decision, dependencyView, freshnessReasons)
		if err != nil {
			return "", err
		}
		if handled {
			return reuse(false)
		}
	}

	reason := dependencyRestartReason(dependencyRunning, strictHealthy, freshnessStale, freshnessReasons)
	r.publish(ProgressEvent{Kind: EventDependencyStarting, Scenario: item.Slug, Dependency: dependencyName, Reason: reason, Index: index + 1, Total: total})
	r.logInfo("Dependency start required",
		logx.AttrScenario, item.Slug,
		logx.AttrDependency, dependencyName,
		"reason", reason,
		"registry_running", dependencyRunning,
		"healthy", strictHealthy,
		"freshness_stale", freshnessStale,
		"freshness_reasons", freshnessReasons,
	)

	dependencyOpts := opts
	// The optional dependency has its own bounded degraded-start context. Keep
	// that context on StartOptions as well as on the recursive start session:
	// nested lifecycle paths use StartOptions for preflight, teardown, and
	// artifact work, and must not inherit the parent's much longer ceiling.
	dependencyOpts.Context = ctx
	dependencyOpts.CustomPath = ""
	// Retained selection is scoped to the explicitly addressed instance.
	// Dependencies use their own durable selection and never inherit a
	// parent's release ID or compare-and-set expectation.
	dependencyOpts.RetainedReleaseID = ""
	dependencyOpts.ExpectedRetainedReleaseID = ""
	dependencyOpts.CleanStale = false
	// Dependencies are shared live infrastructure: a shadow scenario adopts
	// the live dependency instances rather than spinning variant-scoped
	// copies, so the parent's variant must never leak onto a dependency
	// start. dependencyItem is loaded as live above; clear the carried
	// variant too so the "deps are always live" invariant is explicit.
	dependencyOpts.Variant = ""
	dependencyOpts.VariantDependencies = nil
	// A dependency started for a consumer is demand-managed. Its lease is
	// renewed while the consumer instance is active and released when it stops.
	// Explicit/core/manual starts retain their stronger supervision policy.
	dependencyOpts.DemandManaged = true
	// A recursive dependency start is a separate lifecycle operation. The
	// parent's recorder owns only the parent's durable progress and provider
	// fence link; inheriting it here makes the dependency's fence compete for
	// the parent's write-once recovery link. Keep the operation kind (restart
	// is intentionally inherited for restart-driven dependency replacement),
	// but give the dependency its own identity and recovery context.
	dependencyOpts = clearDependencyOperationOwnership(dependencyOpts)
	dependencyOpts.refreshDependency = dependencyRunning && strictHealthy && freshnessStale

	dependencyReadyForReuse := func() (bool, error) {
		view, err := r.lookupRegistryRuntime(ctx, dependencyItem)
		if err != nil {
			return false, err
		}
		if !r.registryRuntimeServingHealthy(ctx, dependencyItem, view, false) {
			return false, ctx.Err()
		}
		if !dependencyOpts.refreshDependency {
			return true, nil
		}
		// A different owner may have published artifacts since our first observation.
		obs := runtimeObservation{View: view, Facts: transition.Facts{Readiness: transition.Serving}}
		if err := r.observeFreshness(&obs, dependencyItem, dependencyForceSetup, newStartSession(ctx)); err != nil {
			return false, err
		}
		return obs.Facts.Freshness != transition.Stale, nil
	}

	// Acquire the per-scenario single-flight lock for this transitive
	// dependency. Without it, two top-level scenario starts that
	// share a dependency (e.g. our swarm-manager start and autoheal's
	// app-monitor restart both needing workspace-sandbox) would race
	// on the dependency's port claims — one finishing its acquire +
	// release cycle while the other was mid-startup, surfacing as
	// "claim is no longer reservable" at bind time. The lock is
	// scoped to this dep call and released as soon as the dep is
	// running, before its siblings are started, so DAG fan-out is
	// not held under a single lock.
	lockPolicy := dependencyLockPolicy
	if decision.continueOnFailure {
		lockPolicy = dependencyBestEffortLockPolicy
	}
	depRelease, reusedAfterWait, lockErr := r.acquireDependencyScenarioLockContextWithPolicy(ctx, dependencyName, dependencyReadyForReuse, lockPolicy)
	if lockErr != nil {
		if decision.continueOnFailure {
			r.logWarn("Dependency lock contention in best-effort mode",
				logx.AttrScenario, item.Slug,
				logx.AttrDependency, dependencyName,
				logx.AttrOperation, "start_dependency",
				"error", lockErr.Error(),
			)
			return dependencyName, nil
		}
		return "", lockErr
	}
	if reusedAfterWait {
		return reuse(true)
	}
	defer depRelease()
	// Another invocation may have refreshed the owner or added a consumer
	// during lock contention. Recheck disruption authority under the lock.
	if ready, checkErr := dependencyReadyForReuse(); checkErr == nil && ready {
		return reuse(false)
	}
	if dependencyOpts.refreshDependency && r.dependencyHasOtherLiveConsumers(ctx, dependencyItem.Slug, item) {
		r.publish(ProgressEvent{Kind: EventDependencyStalePolicy, Scenario: item.Slug, Dependency: dependencyName, Policy: scenario.DependencyFreshnessPolicyReuseRunning, Reason: "shared dependency acquired a consumer while waiting for its lock"})
		dependencyOpts.refreshDependency = false
		dependencyOpts.ForceSetup = false
	}

	beforeLeases := session.dependencyLeaseSet()
	leaseID, leaseErr := r.acquireDependencyDemandLease(ctx, item, dependencyItem)
	if leaseErr != nil {
		if decision.continueOnFailure {
			return dependencyName, nil
		}
		return "", leaseErr
	}
	_, depErr := r.startDependencyScenario(dependencyItem, dependencyOpts, session.withContext(ctx))
	if err := depErr; err != nil {
		_ = r.releaseDependencyDemandIfCandidate(ctx, session, item, leaseID, "dependency start failed")
		_ = r.releaseNewStartSessionDemand(ctx, session, beforeLeases, "dependency start failed")
		if decision.continueOnFailure {
			r.logWarn("Dependency failed to start; continuing in best-effort mode",
				logx.AttrScenario, item.Slug,
				logx.AttrDependency, dependencyName,
				logx.AttrOperation, "start_dependency",
				"error", err.Error(),
			)
			return dependencyName, nil
		}
		return "", err
	}
	session.recordDependencyLease(consumerID, leaseID)
	session.markReady(dependencyName)
	return "", nil
}

func (r *Runner) publishDependencyCancellation(scenarioSlug, dependencyName string, dependencyKind DependencyKind, dependency scenario.Dependency, bestEffort bool, index, total int, err error) {
	if err == nil {
		return
	}
	r.publish(ProgressEvent{
		Kind: EventDependencyCancelled, Scenario: scenarioSlug, Dependency: dependencyName,
		DependencyKind: dependencyKind, DependencyPolicy: resolveDependencyDecision(dependency, bestEffort).policy,
		Reason: err.Error(), Index: index + 1, Total: total,
	})
}

// startDependencyScenario owns the durable record for one recursive scenario
// start. Recursive starts enter at startScenario rather than startLocked, so
// they must establish the same operation identity, recovery snapshot, progress
// sink, and terminal receipt explicitly here.
func (r *Runner) startDependencyScenario(item scenario.Scenario, opts StartOptions, session *startSession) (result Result, returnErr error) {
	prior, priorErr := r.latestStartOperationSnapshot(ctxOrBackground(opts.Context), item.Slug, opts.Variant)
	opts.priorStartOperation = prior
	opts.priorStartOperationErr = priorErr
	recorder, err := r.beginStartOperationRecord(item.Slug, opts)
	if err != nil {
		return Result{}, err
	}
	var detach func()
	if recorder != nil {
		opts.startRecorder = recorder
		opts.lifecycleOperationID = recorder.operationID()
		detach = r.attachSink(recorder)
		defer func() {
			if returnErr != nil && !recorder.op.IsTerminal() {
				r.publish(ProgressEvent{Kind: EventOperationFailed, Scenario: item.Slug, Operation: defaultIfEmpty(opts.Operation, lifecycleOperationStart), Err: returnErr})
			}
			recorder.close()
			if detach != nil {
				detach()
			}
		}()
	}
	r.publish(ProgressEvent{Kind: EventOperationStarted, Scenario: item.Slug, Operation: defaultIfEmpty(opts.Operation, lifecycleOperationStart)})
	result, returnErr = r.startScenario(item, opts, session)
	if returnErr != nil {
		return Result{}, returnErr
	}
	// startScenario may have negotiated and linked a fence while replacing a
	// stale provider. startLocked normally resumes it after the healthy start;
	// recursive dependency starts bypass that wrapper and must finish the same
	// protocol here before publishing completion.
	if recorder != nil {
		if err := recorder.providerFence.resumeAtReplacement(opts.Context, result); err != nil {
			return Result{}, fmt.Errorf("resume lifecycle fence for dependency %q: %w", item.Slug, err)
		}
	}
	r.publishStartCompletion(item.Slug, opts, result)
	return result, nil
}

func clearDependencyOperationOwnership(opts StartOptions) StartOptions {
	// Parent replacement authority and its already-stopped state never
	// transfer to a different target.
	opts.stopFirst = false
	opts.restartAfterStop = false
	opts.reuseDependencyStateAfterStop = false
	opts.refreshDependency = false
	opts.ForceLifecycle = false
	opts.LifecycleOverrideReason = ""
	opts.InstanceStorageRoot = ""
	opts.startRecorder = nil
	opts.lifecycleLogRunID = ""
	opts.lifecycleOperationID = ""
	opts.providerFenceOperationID = ""
	opts.providerFence = nil
	opts.priorStartOperation = nil
	opts.priorStartOperationErr = nil
	return opts
}

func buildConcurrencyBudget(available int64, reservations []int64) int {
	if available <= 0 || len(reservations) == 0 {
		return dependenciesParameterA
	}
	used := int64(0)
	count := 0
	for _, reservation := range reservations {
		if reservation <= 0 || used+reservation > available {
			continue
		}
		used += reservation
		count++
	}
	if count < 1 {
		count = 1
	}
	if count > dependenciesParameterC {
		count = dependenciesParameterC
	}
	return count
}

func dependencyConcurrencyLimit() int {
	maxReservation := int64(0)
	registry := BuilderRegistry()
	for _, spec := range registry {
		if spec.MemoryReservationBytes > maxReservation {
			maxReservation = spec.MemoryReservationBytes
		}
	}
	if maxReservation <= 0 {
		return dependenciesParameterA
	}
	facts, err := hostinventory.HostMemoryFacts()
	if err != nil || !facts.Trustworthy || facts.AvailableBytes == 0 {
		return dependenciesParameterA
	}
	return buildConcurrencyBudget(int64(facts.AvailableBytes), []int64{maxReservation})
}

func (r *Runner) acquireDependencyScenarioLock(dependencyName string, dependencyReady func() (bool, error)) (func(), bool, error) {
	return r.acquireDependencyScenarioLockContext(context.Background(), dependencyName, dependencyReady)
}

func (r *Runner) acquireDependencyScenarioLockContext(ctx context.Context, dependencyName string, dependencyReady func() (bool, error)) (func(), bool, error) {
	return r.acquireDependencyScenarioLockContextWithPolicy(ctx, dependencyName, dependencyReady, dependencyLockPolicy)
}

func (r *Runner) acquireDependencyScenarioLockContextWithPolicy(ctx context.Context, dependencyName string, dependencyReady func() (bool, error), policy AwaitPolicy) (func(), bool, error) {
	release, err := r.tryAcquireScenarioLock(dependencyName)
	if err == nil {
		return release, false, nil
	}
	if !errors.Is(err, ErrScenarioBusy) {
		return nil, false, err
	}

	lastErr := err
	r.logInfo("Dependency lifecycle lock is busy; waiting for concurrent invocation to finish",
		logx.AttrDependency, dependencyName,
		"wait_timeout", policy.Timeout.String(),
		"error", err.Error(),
	)

	var acquired func()
	reused := false
	// The caller just failed an acquire; re-attempts are spaced one interval
	// apart, so the first tick only checks readiness and the first re-acquire
	// happens after the first sleep.
	firstTick := true
	awaitErr := AwaitContext(ctx, r.awaitClock(), policy, func() (bool, error) {
		if dependencyReady != nil {
			ready, readyErr := dependencyReady()
			if readyErr == nil && ready {
				r.logInfo("Dependency became ready while lifecycle lock was held",
					logx.AttrDependency, dependencyName,
				)
				reused = true
				return true, nil
			}
			if readyErr != nil {
				r.logDebug("Dependency readiness check failed while waiting for lifecycle lock",
					logx.AttrDependency, dependencyName,
					"error", readyErr.Error(),
				)
			}
		}
		if firstTick {
			firstTick = false
			return false, nil
		}
		release, acquireErr := r.tryAcquireScenarioLock(dependencyName)
		if acquireErr == nil {
			acquired = release
			return true, nil
		}
		if !errors.Is(acquireErr, ErrScenarioBusy) {
			return false, acquireErr
		}
		lastErr = acquireErr
		return false, nil
	})
	if awaitErr == nil {
		if reused {
			return nil, true, nil
		}
		return acquired, false, nil
	}
	if errors.Is(awaitErr, ErrAwaitExpired) {
		return nil, false, fmt.Errorf("dependency %q lifecycle lock remained busy for %s: %w", dependencyName, policy.Timeout, lastErr)
	}
	return nil, false, awaitErr
}

// applyDependencyFreshnessPolicy handles a running, healthy, but stale
// dependency according to its freshness_policy. It returns handled=true when the
// running process was kept (reuse_running, or rebuild_only after rebuilding the
// artifact in place); handled=false means the caller should proceed to a full
// restart (restart_when_stale). Arbitration (option 1, reduce-only) degrades a
// restart_when_stale edge to rebuild_only when other live scenarios depend on
// the same instance, so this start never bounces a process others rely on.
func (r *Runner) applyDependencyFreshnessPolicy(startingScenario string, dep scenario.Scenario, decision dependencyDecision, view registryRuntimeView, freshnessReasons []string) (bool, error) {
	return r.applyDependencyFreshnessPolicyContext(context.Background(), scenario.Scenario{Slug: startingScenario}, dep, decision, view, freshnessReasons)
}

func (r *Runner) applyDependencyFreshnessPolicyContext(ctx context.Context, consumer, dep scenario.Scenario, decision dependencyDecision, view registryRuntimeView, freshnessReasons []string) (bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	startingScenario := consumer.Slug
	policy := decision.freshnessPolicy
	if strings.TrimSpace(policy) == "" {
		policy = scenario.DependencyFreshnessPolicyReuseRunning
	}
	reasonStr := strings.Join(freshnessReasons, "; ")
	arbitrated := false

	if policy == scenario.DependencyFreshnessPolicyRestartWhenStale &&
		r.dependencyHasOtherLiveConsumers(ctx, dep.Slug, consumer) {
		r.logInfo("Freshness arbitration: degrading restart to rebuild-only (shared dependency has other live consumers)",
			logx.AttrScenario, dep.Slug, "freshness_reason", reasonStr)
		policy = scenario.DependencyFreshnessPolicyRebuildOnly
		arbitrated = true
	}

	switch policy {
	case scenario.DependencyFreshnessPolicyReuseRunning:
		r.publish(ProgressEvent{Kind: EventDependencyStalePolicy, Scenario: startingScenario, Dependency: dep.Slug, Policy: scenario.DependencyFreshnessPolicyReuseRunning, Reason: reasonStr})
		r.logWarn("Reusing stale dependency per freshness_policy",
			logx.AttrScenario, dep.Slug, "freshness_policy", scenario.DependencyFreshnessPolicyReuseRunning, "freshness_reason", reasonStr)
		return true, nil
	case scenario.DependencyFreshnessPolicyRebuildOnly:
		r.publish(ProgressEvent{Kind: EventDependencyStalePolicy, Scenario: startingScenario, Dependency: dep.Slug, Policy: scenario.DependencyFreshnessPolicyRebuildOnly, Reason: reasonStr})
		r.logInfo("Rebuilding stale dependency without restart",
			logx.AttrScenario, dep.Slug, "freshness_policy", scenario.DependencyFreshnessPolicyRebuildOnly, "freshness_reason", reasonStr)
		if err := r.rebuildDependencyArtifactsContext(ctx, dep, view); err != nil {
			// A healthy dependency may be serving from the very node_modules
			// tree setup would replace. If pnpm cannot select that tree's store,
			// preserve the live dependency and let this consumer continue with
			// the available runtime. The package-manager guard has not mutated
			// the tree; retrying via a restart would only turn this safe refusal
			// into an outage for every consumer of the dependency.
			var storeMismatch *packagegov.PnpmStoreMismatchError
			if errors.As(err, &storeMismatch) {
				reason := "pnpm store mismatch; preserving the healthy serving dependency"
				r.publish(ProgressEvent{Kind: EventDependencyStalePolicy, Scenario: startingScenario, Dependency: dep.Slug, Policy: scenario.DependencyFreshnessPolicyReuseRunning, Reason: reason})
				r.logWarn("Serving healthy dependency because setup cannot safely replace its pnpm-linked node_modules",
					logx.AttrScenario, dep.Slug,
					"pnpm_recorded_store", storeMismatch.Recorded,
					"pnpm_selected_store", storeMismatch.Effective,
				)
				return true, nil
			}
			if arbitrated && (errors.Is(err, ErrOwnerMaintenanceRequired) || errors.Is(err, ErrScenarioBusy)) {
				reason := "execution owner admission open; serving stale build"
				if errors.Is(err, ErrScenarioBusy) {
					reason = "dependency lock busy; serving stale build"
				}
				r.publish(ProgressEvent{Kind: EventDependencyStalePolicy, Scenario: startingScenario, Dependency: dep.Slug, Policy: scenario.DependencyFreshnessPolicyReuseRunning, Reason: reason})
				r.logWarn("Serving stale dependency because rebuild-only could not acquire maintenance",
					logx.AttrScenario, dep.Slug, "freshness_policy", scenario.DependencyFreshnessPolicyReuseRunning, "reason", reason)
				return true, nil
			}
			return false, err
		}
		return true, nil
	case scenario.DependencyFreshnessPolicyRestartWhenStale:
		return false, nil
	default:
		return false, fmt.Errorf("unknown dependency freshness policy %q", policy)
	}
}

func (r *Runner) rebuildDependencyArtifactsContext(ctx context.Context, item scenario.Scenario, view registryRuntimeView) error {
	if ctx == nil {
		ctx = context.Background()
	}
	// Freshness arbitration happens before dependency-start locking. Rebuilding
	// here is also a lifecycle mutation, so it must use the same target lock.
	release, err := r.tryAcquireScenarioLock(recordSlug(item))
	if err != nil {
		return err
	}
	defer release()
	if _, err := r.requireOwnerMaintenance(ctx, item, 0); err != nil {
		return err
	}
	env := envFromRuntimeView(item.Manifest, view)
	if _, err := r.runWithLifecycleLog(startLifecycleLogContext(instanceLogName(item), "rebuild", "setup"), func(logWriter, childWriter io.Writer) error {
		_, execErr := r.executePhaseDetailed(ctx, item, "setup", env, logWriter, childWriter, false)
		return execErr
	}); err != nil {
		return err
	}
	return nil
}

func envFromRuntimeView(manifest scenario.ServiceManifest, view registryRuntimeView) map[string]string {
	env := map[string]string{}
	for name, port := range view.Ports {
		if p, ok := manifest.Ports[name]; ok && strings.TrimSpace(p.EnvVar) != "" {
			env[p.EnvVar] = strconv.Itoa(port)
		}
	}
	return env
}

// dependencyHasOtherLiveConsumers reports whether any active scenario other than
// the one currently starting (and other than the dependency itself) declares a
// non-ignored dependency on depSlug. Used by reduce-only arbitration. On any
// enumeration failure it returns true — the safe choice is to never bounce a
// shared dependency when we cannot prove it is unshared.
func (r *Runner) dependencyHasOtherLiveConsumers(ctx context.Context, depSlug string, starting scenario.Scenario) bool {
	deps := r.runtimeDeps()
	store, err := deps.runtimeRegistry(ctx, r.Home)
	if err != nil {
		return true
	}
	defer store.Close()

	// A running release may still depend on an edge removed from source.
	// Respect outstanding leases, including consumers in other variants.
	self := scenarioruntime.DependencyConsumerID(starting.Slug, starting.Variant)
	leases, err := store.ListDemandLeases(ctx, scenarioruntime.DemandLeaseFilter{
		Scenario: depSlug, Variant: scenarioruntime.DefaultVariant, Statuses: []string{scenarioruntime.DemandLeaseActive},
	})
	if err != nil {
		return true
	}
	for _, lease := range leases {
		if lease.ConsumerID != self && lease.ExpiresAt.After(deps.now()) {
			return true
		}
	}

	instances, err := store.ListInstances(ctx, scenarioruntime.InstanceFilter{Statuses: scenarioruntime.ActiveInstanceStatuses()})
	if err != nil {
		return true
	}

	checked := map[string]bool{}
	for _, inst := range instances {
		if inst.Scenario == depSlug || scenarioruntime.DependencyConsumerID(inst.Scenario, inst.Variant) == self || checked[inst.Scenario] {
			continue
		}
		checked[inst.Scenario] = true
		consumer, err := r.loadScenario(inst.Scenario, "")
		if err != nil {
			return true
		}
		dep, ok := consumer.Manifest.Dependencies.Scenarios[depSlug]
		if ok && dep.NormalizedStartupPolicy() != scenario.DependencyStartupPolicyIgnore {
			return true
		}
	}
	return false
}

func resolveDependencyDecision(dependency scenario.Dependency, bestEffort bool) dependencyDecision {
	policy := dependency.NormalizedStartupPolicy()
	return dependencyDecision{
		policy:            policy,
		freshnessPolicy:   dependency.NormalizedFreshnessPolicy(),
		continueOnFailure: bestEffort || policy == scenario.DependencyStartupPolicyTryStart,
	}
}

// decideResourceDependencyAction is the resource dependency state transition
// after policy filtering. Required disabled resources fail; optional disabled
// resources and optional resources deferred during restart preparation degrade;
// a serving resource is reused; everything else must be started.
func decideResourceDependencyAction(decision dependencyDecision, status resourcecontrol.Status, optionalStartDeferred bool) resourceDependencyAction {
	if status.Resource.Exists && !status.Resource.Enabled {
		if decision.continueOnFailure {
			return resourceDependencyDegrade
		}
		return resourceDependencyFail
	}
	if resourceDependencyReady(status) {
		return resourceDependencyReuse
	}
	if optionalStartDeferred && decision.continueOnFailure {
		return resourceDependencyDegrade
	}
	return resourceDependencyStart
}

func (r *Runner) ensureResourceDependencies(item scenario.Scenario, opts StartOptions) ([]string, error) {
	deps := r.runtimeDeps()
	ctx := opts.Context
	if ctx == nil {
		ctx = context.Background()
	}
	if len(item.Manifest.Dependencies.Resources) == 0 {
		return nil, nil
	}

	failed := []string{}
	names := make([]string, 0, len(item.Manifest.Dependencies.Resources))
	for name := range item.Manifest.Dependencies.Resources {
		names = append(names, name)
	}
	slices.Sort(names)

	for index, resourceName := range names {
		dependency := item.Manifest.Dependencies.Resources[resourceName]
		decision := resolveDependencyDecision(dependency, opts.BestEffort)
		if err := ctx.Err(); err != nil {
			r.publishDependencyCancellation(item.Slug, resourceName, DependencyKindResource, dependency, opts.BestEffort, index, len(names), err)
			return nil, err
		}
		if decision.policy == scenario.DependencyStartupPolicyIgnore {
			r.logDebug("Skipping ignored resource dependency", logx.AttrScenario, item.Slug, logx.AttrDependency, resourceName)
			continue
		}

		status, err := deps.resourceStatus(ctx, resourceName, false)
		if ctx.Err() != nil {
			err = ctx.Err()
			r.publishDependencyCancellation(item.Slug, resourceName, DependencyKindResource, dependency, opts.BestEffort, index, len(names), err)
			return nil, err
		}
		if err != nil {
			if err := r.resourceDependencyFailure(&failed, item, resourceName, decision,
				"Resource dependency status failed; continuing in best-effort mode", "status_resource_dependency",
				fmt.Errorf("status resource dependency %s: %w", resourceName, err)); err != nil {
				return nil, err
			}
			continue
		}

		// Restart preparation sets restartAfterStop before dependency checks for
		// the execution owner. Keep this policy tied to that lifecycle phase
		// rather than to a scenario name.
		action := decideResourceDependencyAction(decision, status, opts.restartAfterStop)
		switch action {
		case resourceDependencyFail:
			reason := fmt.Sprintf("resource %s is disabled by operator state (scenario=%s startup_policy=%s)", resourceName, item.Slug, decision.policy)
			return nil, errors.New(reason)
		case resourceDependencyDegrade:
			if !status.Resource.Enabled && status.Resource.Exists {
				reason := fmt.Sprintf("resource %s is disabled by operator state (scenario=%s startup_policy=%s)", resourceName, item.Slug, decision.policy)
				r.logWarn("Skipping disabled resource dependency", logx.AttrScenario, item.Slug, logx.AttrDependency, resourceName, "reason", reason)
			} else {
				// Restarting the execution owner must not wait for optional model
				// pulls or restart a shared resource. Let its own lifecycle recover it.
				r.logWarn("Optional resource unavailable during Agent Manager restart; continuing without starting it", logx.AttrScenario, item.Slug, logx.AttrDependency, resourceName)
			}
			failed = append(failed, resourceName)
			continue
		case resourceDependencyReuse:
			r.publish(ProgressEvent{Kind: EventResourceReused, Scenario: item.Slug, Dependency: resourceName, Index: index + 1, Total: len(names)})
			r.logDebug("Resource dependency already running and healthy", logx.AttrScenario, item.Slug, logx.AttrDependency, resourceName)
			if !opts.restartAfterStop {
				if err := r.ensureResourceConfig(ctx, item.Slug, resourceName, dependency); err != nil {
					if ctx.Err() != nil {
						r.publishDependencyCancellation(item.Slug, resourceName, DependencyKindResource, dependency, opts.BestEffort, index, len(names), ctx.Err())
						return nil, ctx.Err()
					}
					if err := r.resourceDependencyFailure(&failed, item, resourceName, decision,
						"Resource dependency ensure failed; continuing in best-effort mode", "ensure_resource_config", err); err != nil {
						return nil, err
					}
				}
			}
			continue
		case resourceDependencyStart:
			// Continue into host requirement, start, readiness, and config handling.
		}

		reason := resourceDependencyStartReason(status)
		r.publish(ProgressEvent{Kind: EventResourceStarting, Scenario: item.Slug, Dependency: resourceName, Reason: reason, Index: index + 1, Total: len(names)})
		r.logInfo("Resource dependency start required",
			logx.AttrScenario, item.Slug,
			logx.AttrDependency, resourceName,
			"reason", reason,
			"running", status.Running,
			"healthy", status.Healthy,
			"status_code", status.StatusCode,
		)

		if err := r.enforceResourceHostRequirements(ctx, resourceName); err != nil {
			if ctx.Err() != nil {
				r.publishDependencyCancellation(item.Slug, resourceName, DependencyKindResource, dependency, opts.BestEffort, index, len(names), ctx.Err())
				return nil, ctx.Err()
			}
			if err := r.resourceDependencyFailure(&failed, item, resourceName, decision,
				"Resource dependency host requirements failed; continuing in best-effort mode", "enforce_resource_host_requirements",
				fmt.Errorf("enforce host requirements for resource dependency %s: %w", resourceName, err)); err != nil {
				return nil, err
			}
			continue
		}
		if ctx.Err() != nil {
			r.publishDependencyCancellation(item.Slug, resourceName, DependencyKindResource, dependency, opts.BestEffort, index, len(names), ctx.Err())
			return nil, ctx.Err()
		}
		if err := deps.runResource(ctx, resourceName, []string{"start"}, r.consoleOut(), r.consoleErr()); err != nil {
			if ctx.Err() != nil {
				r.publishDependencyCancellation(item.Slug, resourceName, DependencyKindResource, dependency, opts.BestEffort, index, len(names), ctx.Err())
				return nil, ctx.Err()
			}
			if err := r.resourceDependencyFailure(&failed, item, resourceName, decision,
				"Resource dependency failed to start; continuing in best-effort mode", "start_resource_dependency",
				fmt.Errorf("start resource dependency %s: %w", resourceName, err)); err != nil {
				return nil, err
			}
			continue
		}

		_, err = r.waitForResourceDependencyReadyContext(ctx, resourceName)
		if err == nil {
			if ensureErr := r.ensureResourceConfig(ctx, item.Slug, resourceName, dependency); ensureErr != nil {
				if ctx.Err() != nil {
					r.publishDependencyCancellation(item.Slug, resourceName, DependencyKindResource, dependency, opts.BestEffort, index, len(names), ctx.Err())
					return nil, ctx.Err()
				}
				if err := r.resourceDependencyFailure(&failed, item, resourceName, decision,
					"Resource dependency ensure failed; continuing in best-effort mode", "ensure_resource_config", ensureErr); err != nil {
					return nil, err
				}
			}
			continue
		}
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			if ctx.Err() != nil {
				err = ctx.Err()
			}
			r.publishDependencyCancellation(item.Slug, resourceName, DependencyKindResource, dependency, opts.BestEffort, index, len(names), err)
			return nil, err
		}
		if err := r.resourceDependencyFailure(&failed, item, resourceName, decision,
			"Resource dependency remained unavailable after start attempt; continuing in best-effort mode", "verify_started_resource_dependency", err); err != nil {
			return nil, err
		}
		continue
	}

	return failed, nil
}

func (r *Runner) resourceDependencyFailure(failed *[]string, item scenario.Scenario, resourceName string, decision dependencyDecision, message, operation string, requiredErr error) error {
	if errors.Is(requiredErr, context.Canceled) {
		return requiredErr
	}
	if !decision.continueOnFailure {
		return requiredErr
	}
	r.logWarn(message,
		logx.AttrScenario, item.Slug,
		logx.AttrDependency, resourceName,
		logx.AttrOperation, operation,
		"error", requiredErr.Error(),
	)
	*failed = append(*failed, resourceName)
	return nil
}

// ensureResourceConfig calls the resource CLI's `ensure` verb with the
// dependency's generic config when the resource manifest advertises
// `supports_ensure`. Errors are wrapped with context and returned to the
// caller, which applies the dependency's continueOnFailure policy.
func (r *Runner) ensureResourceConfig(ctx context.Context, scenarioSlug, resourceName string, dependency scenario.Dependency) error {
	if len(dependency.Config) == 0 {
		return nil
	}
	// A deployed release is already built and its resource was started by the
	// deployment plan. Running source-oriented resource `ensure` here can pull
	// development-only host requirements (for example protoc-gen-es) onto a
	// minimal VPS and block an otherwise valid release start.
	if os.Getenv(buildinfo.ArtifactModeEnvVar) == "1" {
		return nil
	}
	deps := r.runtimeDeps()
	manifest, err := deps.resourceManifest(resourceName)
	if err != nil {
		return fmt.Errorf("load resource manifest %s: %w", resourceName, err)
	}
	if !manifest.Capabilities.SupportsEnsure {
		r.logDebug("Resource does not advertise supports_ensure; skipping ensure",
			logx.AttrScenario, scenarioSlug, logx.AttrDependency, resourceName)
		return nil
	}

	payload := map[string]any{}
	if len(dependency.Config) != 0 {
		if err := json.Unmarshal(dependency.Config, &payload); err != nil {
			return fmt.Errorf("decode resource dependency %s config: %w", resourceName, err)
		}
	}
	cfg, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode resource dependency %s config: %w", resourceName, err)
	}
	encoded := base64.StdEncoding.EncodeToString(cfg)
	args := []string{"ensure", "--config-base64", encoded}
	r.publish(ProgressEvent{Kind: EventResourceEnsureConfig, Scenario: scenarioSlug, Dependency: resourceName})
	r.logInfo("Running resource ensure",
		logx.AttrScenario, scenarioSlug,
		logx.AttrDependency, resourceName,
		logx.AttrOperation, "ensure_resource_config",
		"config_bytes", len(cfg),
	)
	if err := deps.runResourceCLI(ctx, resourceName, args, r.consoleOut(), r.consoleErr()); err != nil {
		r.logWarn("Resource ensure failed",
			logx.AttrScenario, scenarioSlug,
			logx.AttrDependency, resourceName,
			logx.AttrOperation, "ensure_resource_config",
			"error", err.Error(),
		)
		return fmt.Errorf("ensure resource dependency %s: %w", resourceName, err)
	}
	return nil
}

func (r *Runner) waitForResourceDependencyReady(resourceName string) (resourcecontrol.Status, error) {
	return r.waitForResourceDependencyReadyContext(context.Background(), resourceName)
}

func (r *Runner) waitForResourceDependencyReadyContext(ctx context.Context, resourceName string) (resourcecontrol.Status, error) {
	deps := r.runtimeDeps()

	var lastStatus resourcecontrol.Status
	var lastErr error
	err := AwaitContext(ctx, r.awaitClock(), resourceReadyPolicy, func() (bool, error) {
		status, statusErr := deps.resourceStatus(ctx, resourceName, false)
		if statusErr != nil {
			// Transient probe failures are retried through the policy bound;
			// only the last one is surfaced at expiry.
			lastErr = statusErr
			return false, nil
		}
		lastStatus = status
		return resourceDependencyReady(status), nil
	})
	if err == nil {
		return lastStatus, nil
	}
	if lastErr != nil {
		return lastStatus, fmt.Errorf("status started resource dependency %s: %w", resourceName, lastErr)
	}
	// The resource's own status message carries its diagnosis and remedy
	// (for example a restart for an image that changed under a running
	// service), so surface it rather than only the raw fields.
	if message := strings.TrimSpace(lastStatus.Message); message != "" {
		return lastStatus, fmt.Errorf(
			"resource dependency %s is not ready after start: %s (running=%t health=%q status_code=%q)",
			resourceName, message, lastStatus.Running, lastStatus.Health, lastStatus.StatusCode,
		)
	}
	return lastStatus, fmt.Errorf(
		"resource dependency %s is not ready after start (running=%t health=%q status_code=%q)",
		resourceName,
		lastStatus.Running,
		lastStatus.Health,
		lastStatus.StatusCode,
	)
}

func resourceDependencyReady(status resourcecontrol.Status) bool {
	if !status.Running {
		return false
	}
	// Healthy=false can describe a serving resource that is operating below
	// its declared accelerator backend. Serving is the readiness contract for
	// lifecycle reuse; Healthy remains the operator-facing degradation signal.
	if status.Serving != nil {
		return *status.Serving
	}
	if status.Healthy != nil {
		return *status.Healthy
	}
	return status.StatusCode == "" || status.StatusCode == resourcecontrol.StatusCodeOK
}
