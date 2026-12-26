package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/tuning"

	"github.com/vrooli/vrooli/internal/lifecycle/transition"
	"github.com/vrooli/vrooli/internal/logx"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// Attach/wait semantics (plan Phase 4). One primitive — awaiting the
// start-operation record reaching a terminal state — serves three callers:
// a concurrent `vrooli scenario start` (attaches instead of ErrScenarioBusy),
// the `vrooli scenario wait` verb, and the agent-manager Waiter behind
// park/wake. The owning start process remains the orchestrator; attachers
// only observe, re-verify, and (for `start`) take over when the owner dies.

// Wait verdicts. Health verdicts (healthy/degraded/running) reuse the
// health-status vocabulary; the rest name why the wait ended without one.
const (
	WaitVerdictHealthy    = "healthy"
	WaitVerdictDegraded   = "degraded"
	WaitVerdictRunning    = "running" // healthy-equivalent for no-checks scenarios
	WaitVerdictFailed     = "failed"
	WaitVerdictAbandoned  = "abandoned"
	WaitVerdictNotRunning = "not_running"
	WaitVerdictTimeout    = "timeout"
)

// WaitOptions bounds a WaitScenario call.
type WaitOptions struct {
	// Variant selects the instance (empty = live).
	Variant string
	// OperationID pins an earlier observation. Empty selects the latest attempt once.
	OperationID string
	// Timeout is a CEILING, not the expected wait: on expiry the caller
	// detaches with WaitVerdictTimeout and the awaited start is unaffected.
	// Zero applies scenarioWaitDefaultTimeout.
	Timeout time.Duration
	// OnTransition, when non-nil, is invoked whenever the observed operation
	// record changes step or dependency — the attach-side heartbeat.
	OnTransition func(StartOperationView)
}

// WaitOutcome is the single return of WaitScenario.
type WaitOutcome struct {
	Scenario string
	// Attached is true when the call actually waited on an in-flight
	// operation ("attached"); false when it evaluated current state
	// immediately ("registry").
	Attached bool
	// TimedOut is true when the ceiling elapsed (verdict WaitVerdictTimeout).
	TimedOut bool
	Verdict  string
	// Error carries the failure detail for failed/abandoned verdicts.
	Error string
	// Ports are the registry-bound ports when the verdict is a health one.
	Ports map[string]int
	// Operation is the record view backing the verdict; nil when no record
	// has ever existed for the instance.
	Operation *StartOperationView
	// Waited is how long the call blocked.
	Waited time.Duration
}

// Healthy reports whether the outcome verdict means "usable now".
func (o WaitOutcome) Healthy() bool {
	switch o.Verdict {
	case WaitVerdictHealthy, WaitVerdictDegraded, WaitVerdictRunning:
		return true
	}
	return false
}

var (
	// scenarioWaitDefaultTimeout is the default `scenario wait` ceiling —
	// generous because dependency-heavy restarts legitimately run for
	// minutes; agents pass --timeout to tighten it.
	scenarioWaitDefaultTimeout = tuning.ScenarioWaitTimeout()
	// attachPollPolicy paces reads of the operation record while attached to
	// an in-flight start. Backoff caps at 2s: the record is a local SQLite
	// read, but a multi-minute start does not need sub-second sampling.
	attachPollPolicy = AwaitPolicy{
		Interval:    tuning.HealthProbeInterval(),
		MaxInterval: tuning.LifecyclePollMaxInterval(),
	}
	// The grace period covers publication of a lock ticket only. Once
	// published, admission and completion share the ordinary wait ceiling.
	attachGracePolicy = AwaitPolicy{
		Timeout:  tuning.HealthCheckTimeout(),
		Interval: tuning.FastHealthPollInterval(),
	}
)

// WaitScenario attaches to the in-flight start operation of a scenario and
// blocks until it reaches a terminal state or the ceiling elapses. With no
// in-flight operation it evaluates current registry health and returns
// immediately. Infrastructure failures (registry unreadable, scenario
// unknown) are returned as errors; every orchestration outcome — including
// timeout — is a WaitOutcome verdict.
func (r *Runner) WaitScenario(name string, opts WaitOptions) (WaitOutcome, error) {
	return r.WaitScenarioContext(context.Background(), name, opts)
}

// WaitScenarioContext binds only the observer to the caller's lifetime.
// Cancellation closes its reader without writing to the owning operation.
func (r *Runner) WaitScenarioContext(ctx context.Context, name string, opts WaitOptions) (WaitOutcome, error) {
	if err := ctx.Err(); err != nil {
		return WaitOutcome{}, err
	}
	key, err := scenarioruntime.ParseInstanceKey(name, opts.Variant)
	if err != nil {
		return WaitOutcome{}, err
	}
	item, err := r.loadScenarioVariant(key.Scenario, "", key.Variant)
	if err != nil {
		return WaitOutcome{}, err
	}
	deps := r.runtimeDeps()
	store, err := deps.runtimeRegistry(ctx, r.Home)
	if err != nil {
		return WaitOutcome{}, err
	}
	defer store.Close()
	return r.waitForAttempt(ctx, item, store, opts, nil)
}

// Hold a connection, never a transaction, across polls. Each read sees
// independently committed progress, even when another attempt becomes latest.
func (r *Runner) waitForAttempt(ctx context.Context, item scenario.Scenario, store scenarioRuntimeStore, opts WaitOptions, admission *pendingStart) (WaitOutcome, error) {
	policy := attachPollPolicy
	policy.Timeout = opts.Timeout
	if policy.Timeout <= 0 {
		policy.Timeout = scenarioWaitDefaultTimeout
	}
	deps := r.runtimeDeps()
	started := deps.now()
	outcome := WaitOutcome{Scenario: item.Slug}
	id := opts.OperationID
	var lastKey string
	var estimates map[string]time.Duration
	err := AwaitContext(ctx, r.awaitClock(), policy, func() (bool, error) {
		op, err := readAttempt(ctx, store, item, id)
		if admission != nil && outcome.Operation == nil {
			if errors.Is(err, scenarioruntime.ErrNotFound) {
				// Lock publication precedes admission. Never switch to another
				// record while waiting for the exact owner to publish.
				if r.scenarioLockOwner(admission.holder.Scenario).start == admission.holder.start && deps.isPIDRunning(admission.holder.HolderPID) {
					return false, nil
				}
				// Release may have raced the first read. Check once more after
				// observing it before concluding the owner died pre-admission.
				op, err = readAttempt(ctx, store, item, id)
				if errors.Is(err, scenarioruntime.ErrNotFound) {
					return false, errAdmissionLost
				}
			}
			if err == nil && !admission.matches(op) {
				return false, admission.holder
			}
		}
		if errors.Is(err, scenarioruntime.ErrNotFound) {
			if id != "" {
				return false, fmt.Errorf("start operation %q is unavailable: %w", id, err)
			}
			return true, nil
		}
		if err != nil {
			return false, err
		}
		if outcome.Operation == nil && !op.IsTerminal() {
			// Historical estimates are advisory and stable for this attempt.
			estimates, _ = store.PhaseDurationEstimates(ctx, item.Slug, item.Variant)
		}
		view := EvaluateStartOperation(op, deps.isPIDRunning, deps.now().UTC(), estimates)
		outcome.Operation = &view
		id = op.OperationID
		if !view.Terminal() {
			outcome.Attached = true
		}
		if outcome.Attached && opts.OnTransition != nil {
			if key := view.CurrentStep + "\x00" + view.DependencyCurrent; key != lastKey {
				lastKey = key
				opts.OnTransition(view)
			}
		}
		return view.Terminal(), nil
	})
	outcome.Waited = deps.now().Sub(started)
	if errors.Is(err, ErrAwaitExpired) {
		outcome.TimedOut = true
		outcome.Verdict = WaitVerdictTimeout
		return outcome, nil
	}
	if err != nil {
		return WaitOutcome{}, err
	}
	err = r.resolveWaitVerdict(ctx, &outcome, item, opts.OperationID != "" || outcome.Attached)
	return outcome, err
}

// resolveWaitVerdict maps a terminal (or absent) operation record plus the
// live registry state onto the outcome verdict. Success claims are always
// re-verified against the registry fast-path rather than trusted from the
// record.
func (r *Runner) resolveWaitVerdict(ctx context.Context, outcome *WaitOutcome, item scenario.Scenario, pinned bool) error {
	if view := outcome.Operation; view != nil {
		switch view.Status {
		case scenarioruntime.StartOperationStatusFailed:
			outcome.Verdict = WaitVerdictFailed
			outcome.Error = view.Error
			return nil
		case scenarioruntime.StartOperationStatusAbandoned:
			outcome.Verdict = WaitVerdictAbandoned
			outcome.Error = defaultIfEmpty(view.Error, "start abandoned before completion; re-run `vrooli scenario start`")
			return nil
		}
	}
	// Succeeded record or no record at all: the registry is the authority on
	// what is actually running now.
	registryView, err := r.lookupRegistryRuntime(ctx, item)
	if err != nil {
		r.logWarn("Wait verdict registry re-verify failed", logx.AttrScenario, item.Slug, "error", err.Error())
		return fmt.Errorf("runtime registry unavailable while verifying scenario %q: %w", item.Slug, err)
	}
	if !registryView.Authoritative {
		outcome.Verdict = WaitVerdictNotRunning
		outcome.Error = "scenario is not running"
		return nil
	}
	if pinned && outcome.Operation != nil && !waitMatchesInstance(*outcome.Operation, registryView.Instance) {
		outcome.Verdict = WaitVerdictFailed
		outcome.Error = "cannot verify the awaited operation against the currently serving instance"
		return nil
	}
	snapshot := r.observeScenarioHealth(ctx, item, registryView.Ports, map[string]string{
		buildIdentityEnv:             registryView.Instance.BuildIdentity,
		runtimeReleaseIDEnv:          registryView.Instance.RuntimeReleaseID,
		runtimeReleaseOperationIDEnv: registryView.Instance.RuntimeReleaseOperationID,
		startOperationIDEnv:          registryView.Instance.StartOperationID,
	})
	if err := ctx.Err(); err != nil {
		return err
	}
	health := snapshot.Status
	outcome.Ports = registryView.Ports
	if !healthSnapshotReady(snapshot) {
		outcome.Verdict = WaitVerdictFailed
		outcome.Error = "scenario is running but is not ready: " + snapshot.Error
		return nil
	}
	switch health {
	case WaitVerdictHealthy:
		outcome.Verdict = WaitVerdictHealthy
	case WaitVerdictDegraded:
		outcome.Verdict = WaitVerdictDegraded
	case "unknown", WaitVerdictRunning, "", scenarioruntime.HealthStatusNotConfigured:
		// No health checks configured: registry authority is the best truth.
		outcome.Verdict = WaitVerdictRunning
	default:
		outcome.Verdict = WaitVerdictFailed
		outcome.Error = fmt.Sprintf("scenario is running but health evaluates %q", health)
	}
	return nil
}

// Reuse records identify the serving generation, which can have a different
// launch operation. Older records can still be proven by the launch ID.
func waitMatchesInstance(view StartOperationView, instance scenarioruntime.Instance) bool {
	for _, step := range view.Steps {
		if step.Name == scenarioruntime.StartStepRuntimeIdentity && step.Status == scenarioruntime.StartStepDone {
			if id := step.Evidence["runtime_instance_id"]; id != "" {
				return id == instance.InstanceID
			}
		}
	}
	return view.OperationID != "" && view.OperationID == instance.StartOperationID
}

func readAttempt(ctx context.Context, store scenarioRuntimeStore, item scenario.Scenario, id string) (scenarioruntime.StartOperation, error) {
	if id == "" {
		return store.GetLatestStartOperation(ctx, item.Slug, item.Variant)
	}
	op, err := store.GetStartOperation(ctx, id)
	if err != nil {
		return op, err
	}
	key := scenarioruntime.InstanceKey{Scenario: item.Slug, Variant: item.Variant}.Normalize()
	if op.Scenario != key.Scenario || op.Variant != key.Variant || op.OperationID != id {
		return scenarioruntime.StartOperation{}, fmt.Errorf("start operation %q belongs to a different scenario instance", id)
	}
	return op, nil
}

// attachToInFlightStart handles a Start that lost the scenario lock: when the
// holder is a live in-flight start (its operation record exists), wait for
// its verdict; when the owner dies mid-flight, report takeover so the caller
// retries the lock and resumes the start. A busy lock with no matching
// announcement is a true conflict (e.g. a concurrent stop) and
// keeps ErrScenarioBusy.
type attachResult struct {
	takeOver bool
	result   Result
	err      error
}

func (r *Runner) attachToInFlightStart(ctx context.Context, item scenario.Scenario, request startTicket, contendedAt time.Time, busyErr error) attachResult {
	var holder *ScenarioBusyError
	if !errors.As(busyErr, &holder) {
		return attachResult{err: busyErr}
	}
	if holder.start.id != "" && holder.start.digest != request.digest {
		return attachResult{err: busyErr}
	}
	deps := r.runtimeDeps()
	store, err := deps.runtimeRegistry(ctx, r.Home)
	if err != nil {
		return attachResult{err: err}
	}
	defer store.Close()

	// The lock can be observed just before its owner writes the announcement.
	// A plain PID alone never proves equivalent intent.
	if holder.start.id == "" {
		err = AwaitContext(ctx, r.awaitClock(), attachGracePolicy, func() (bool, error) {
			current := r.scenarioLockOwner(holder.Scenario)
			if current.start.id != "" {
				holder = current
				return true, nil
			}
			return false, nil
		})
		if err != nil && !errors.Is(err, ErrAwaitExpired) {
			return attachResult{err: err}
		}
		if holder.start.id == "" {
			if !busyLockHolderProvenLive(busyErr) {
				op, readErr := readAttempt(ctx, store, item, "")
				if readErr == nil && EvaluateStartOperation(op, deps.isPIDRunning, deps.now(), nil).Status == scenarioruntime.StartOperationStatusAbandoned {
					return attachResult{takeOver: true}
				}
			}
			return attachResult{err: busyErr}
		}
	}
	if holder.start.digest != request.digest || holder.HolderPID <= 0 {
		return attachResult{err: busyErr}
	}
	r.logInfo("Attaching to in-flight scenario start", logx.AttrScenario, item.Slug, "operation_id", holder.start.id)
	outcome, err := r.waitForAttempt(ctx, item, store, WaitOptions{
		OperationID:  holder.start.id,
		OnTransition: r.renderAttachTransition,
	}, &pendingStart{holder: holder, contendedAt: contendedAt})
	if errors.Is(err, errAdmissionLost) {
		return attachResult{takeOver: true}
	}
	if err != nil {
		return attachResult{err: err}
	}
	result := outcome.startResult(item)
	switch {
	case outcome.Verdict == WaitVerdictAbandoned:
		// Owner died mid-flight: the caller retries the lock and takes over.
		r.logWarn("In-flight start abandoned by its owner; taking over", logx.AttrScenario, item.Slug)
		return attachResult{takeOver: true}
	case outcome.TimedOut:
		return attachResult{result: result, err: fmt.Errorf("attached operation %q for %q did not finish within %s", holder.start.id, item.Slug, scenarioWaitDefaultTimeout)}
	case outcome.Healthy():
		return attachResult{result: result}
	default:
		return attachResult{result: result, err: fmt.Errorf("in-flight start of %q finished %s: %s", item.Slug, outcome.Verdict, outcome.Error)}
	}
}

// renderAttachTransition is the attacher-side heartbeat: modest console
// lines derived from the owner's operation record.
func (r *Runner) renderAttachTransition(view StartOperationView) {
	if r.Verbosity == VerbosityVerbose || r.Out == nil {
		return
	}
	if line := view.TransitionLine(); line != "" {
		fmt.Fprintln(r.Out, line)
	}
}

func (outcome WaitOutcome) startResult(item scenario.Scenario) Result {
	result := Result{Scenario: item, StartOperation: outcome.Operation, AllocatedPorts: outcome.Ports, Health: outcome.Verdict}
	if outcome.Operation != nil {
		for _, step := range outcome.Operation.Steps {
			if step.Name == scenarioruntime.StartStepRuntimeIdentity {
				e := step.Evidence
				result.AlreadyRunning = e["action"] == "reuse"
				if names := e["failed_dependencies"]; names != "" {
					result.FailedDependencies = strings.Split(names, ",")
				}
				if names := e["failed_resources"]; names != "" {
					result.FailedResources = strings.Split(names, ",")
				}
				result.Freshness = transition.Freshness(e["freshness"])
				if reason := e["freshness_reason"]; reason != "" {
					result.FreshnessReasons = []string{reason}
				}
				result.RuntimeInstanceID = e["runtime_instance_id"]
				result.RuntimeBuildIdentity = e["expected_build_identity"]
				result.RuntimeReleaseID = e["selected_release_id"]
				result.RuntimeReleaseOperationID = e["release_selection_operation_id"]
				result.HealthBuildIdentity = e["served_build_identity"]
				result.HealthStartOperationID = e["served_start_operation_id"]
				result.HealthRuntimeReleaseID = e["served_release_id"]
				result.HealthRuntimeReleaseOperationID = e["served_release_selection_operation_id"]
			}
		}
	}
	return result
}
