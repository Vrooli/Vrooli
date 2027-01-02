package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/logx"
	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/repocontractmeta"
	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/tuning"
)

// applyManifestAuthentication is retained for package-local characterization
// tests that exercise only manifest expansion. Production lifecycle paths use
// Runner.applyManifestAuthentication, which obtains gated metadata from
// tunnel-manager first.
func applyManifestAuthentication(item scenario.Scenario, env map[string]string) error {
	return (&Runner{}).applyManifestAuthentication(context.Background(), item, env)
}

// checkStopPath runs under the instance lock. Registry teardown selects by
// slug and variant, so every active generation must match the requested directory.
func (r *Runner) checkStopPath(ctx context.Context, key scenarioruntime.InstanceKey, path string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	store, err := r.runtimeDeps().runtimeRegistry(ctx, r.Home)
	if err != nil {
		return err
	}
	defer store.Close()
	instances, err := store.ListInstances(ctx, scenarioruntime.InstanceFilter{
		Scenario: key.Scenario, Variant: key.Variant,
		Statuses: append(scenarioruntime.ActiveInstanceStatuses(), scenarioruntime.StatusStopping),
	})
	if err != nil {
		return err
	}
	if len(instances) == 0 {
		return nil
	}
	requested, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("resolve stop path: %w", err)
	}
	for _, instance := range instances {
		actual, err := os.Stat(instance.WorkingDir)
		if err != nil {
			return fmt.Errorf("verify runtime directory for %s: %w", key.Slug(), err)
		}
		if !requested.IsDir() || !os.SameFile(requested, actual) {
			return fmt.Errorf("refusing to stop %s: --path %q does not match runtime directory %q", key.Slug(), path, instance.WorkingDir)
		}
	}
	return nil
}

func (r *Runner) Stop(name string, opts StopOptions) error {
	key, err := scenarioruntime.ParseInstanceKey(name, opts.Variant)
	if err != nil {
		return err
	}
	opts.Variant = key.Variant
	release, err := r.acquireScenarioLock(key.Slug())
	if err != nil {
		r.logError("Scenario stop blocked by concurrent invocation", err, logx.AttrScenario, key.Slug())
		return err
	}
	defer release()
	// Validate before recording a stop: even an unsuccessful attempt must
	// not supersede the operation belonging to another checkout.
	if opts.CustomPath != "" {
		if err := r.checkStopPath(opts.Context, key, opts.CustomPath); err != nil {
			return err
		}
	}
	operation, err := r.beginStartOperationRecord(key.Scenario, StartOptions{
		Context: opts.Context, Variant: key.Variant, Operation: lifecycleOperationStop,
	})
	if err != nil {
		return err
	}
	detach := r.attachSink(operation)
	defer func() {
		operation.close()
		detach()
	}()
	var stopErr error
	stage := lifecycleFailureStageRuntimeCleanup
	if stopErr = r.stopLocked(key.Scenario, opts); stopErr == nil {
		stage = lifecycleFailureStageDependencyLeaseRelease
		if err := r.releaseDependencyLeasesForConsumer(opts.Context, key.Scenario, key.Variant, "scenario stopped"); err != nil {
			stopErr = fmt.Errorf("release dependency demand: %w", err)
		}
	}
	if stopErr != nil {
		r.publish(ProgressEvent{
			Kind: EventStopFailed, Scenario: key.Scenario, Operation: lifecycleOperationStop, Err: stopErr,
			FailureStage: stage, FailureCategory: stopFailureCategory(stopErr),
		})
		if persistErr := operation.ensureTerminalPersisted(); persistErr != nil {
			return errors.Join(stopErr, fmt.Errorf("persist stop operation outcome: %w", persistErr))
		}
		return stopErr
	}
	r.publish(ProgressEvent{Kind: EventStopCompleted, Scenario: key.Scenario, Operation: lifecycleOperationStop})
	if err := operation.ensureTerminalPersisted(); err != nil {
		return fmt.Errorf("stop completed but its operation outcome could not be persisted: %w", err)
	}
	return nil
}

func stopFailureCategory(err error) lifecycleFailureCategory {
	switch {
	case errors.Is(err, context.Canceled):
		return lifecycleFailureCancelled
	case errors.Is(err, context.DeadlineExceeded):
		return lifecycleFailureTimedOut
	default:
		return lifecycleFailureCleanup
	}
}

// StopContext is the explicit cancellation-aware stop entry point.
func (r *Runner) StopContext(ctx context.Context, name string, opts StopOptions) error {
	opts.Context = ctx
	return r.Stop(name, opts)
}

// stopLocked is the lock-free body of Stop. Callers must already hold the
// per-scenario advisory lock. Used internally by startScenario (which is
// itself called under the Start/Restart lock) and by Restart.
func (r *Runner) stopLocked(name string, opts StopOptions) error {
	slug := scenarioruntime.InstanceKey{Scenario: name, Variant: opts.Variant}.Slug()
	r.publish(ProgressEvent{Kind: EventStopStarted, Scenario: slug, Operation: lifecycleOperationStop})
	r.logInfo("Scenario stop requested", logx.AttrScenario, slug)
	if err := r.cleanupScenarioRuntimeWithRegistryContext(opts.Context, name, opts.Variant, opts.CustomPath, true, true, opts.immediate); err != nil {
		r.logError("Failed to remove scenario locks", err, logx.AttrScenario, slug)
		return err
	}
	r.logInfo("Scenario stop completed", logx.AttrScenario, slug)
	return nil
}

// cleanupScenarioRuntimeWithRegistry tears down one instance of a scenario.
// `name` is the bare scenario slug and `variant` selects the instance; the two
// are combined into a record slug for all on-disk record/log/lock operations
// and into an InstanceFilter for the registry, so stopping one variant never
// reaps a sibling (the reap-sibling bug fixed here). Empty variant ⇒ live.
func (r *Runner) cleanupScenarioRuntimeWithRegistryContext(ctx context.Context, name, variant, customPath string, includeManifestFixedPorts bool, writeRegistry bool, immediate bool) error {
	deps := r.runtimeDeps()
	if ctx == nil {
		ctx = context.Background()
	}
	key := scenarioruntime.InstanceKey{Scenario: name, Variant: variant}.Normalize()
	slug := key.Slug()
	records, err := deps.readScenarioRecords(r.Home, slug)
	if err != nil {
		return err
	}
	runtimeStop := runtimeRegistryStopSession{}
	if writeRegistry {
		runtimeStop, err = r.beginRuntimeRegistryStop(ctx, key.Scenario, key.Variant)
		if err != nil {
			return err
		}
	}
	defer runtimeStop.close()

	processDir, err := process.ScenarioProcessDir(r.Home, slug)
	if err != nil {
		return err
	}
	stepFiles, globErr := filepath.Glob(filepath.Join(processDir, "*.json"))
	if globErr != nil {
		return globErr
	}

	liveRecords := process.LiveRecords(records)
	if len(runtimeStop.processRecords) > 0 {
		liveRecords = append(liveRecords, runtimeStop.processRecords...)
	}
	if err := r.terminateRegistered(ctx, liveRecords, immediate, runtimeStop); err != nil {
		return err
	}

	for _, stepFile := range stepFiles {
		step := strings.TrimSuffix(filepath.Base(stepFile), filepath.Ext(stepFile))
		_ = process.RemoveScenarioRecord(r.Home, slug, step)
	}

	fixedPorts := make(map[int]struct{})
	if includeManifestFixedPorts {
		if item, loadErr := r.loadScenarioVariant(name, customPath, variant); loadErr == nil {
			fixedPorts = liveFixedPorts(item.Manifest, key)
		}
	}
	portsToCheck := make(map[int]struct{}, len(fixedPorts)+len(runtimeStop.claimedPorts))
	for port := range fixedPorts {
		portsToCheck[port] = struct{}{}
	}
	// A scenario's dynamically allocated ports are as much a part of its
	// teardown contract as its fixed ports. Without this, a listener that
	// outlived its tracked process record (for example a child launched
	// outside the current record generation, or a process whose PID changed
	// after a crash) can keep serving on the instance's assigned API port while
	// stop reports success. The next start then reuses the deterministic port
	// and fails at start-api with "port already in use".
	for port := range runtimeStop.claimedPorts {
		portsToCheck[port] = struct{}{}
	}

	// A fixed port or an old listener PID cannot establish ownership.
	if err := r.killManagedScenarioListenersContext(ctx, portsToCheck, key); err != nil {
		return err
	}

	if err := r.verifyPortsReleasedContext(ctx, key, portsToCheck); err != nil {
		return err
	}

	if err := runtimeStop.finish(ctx); err != nil {
		return err
	}
	if err := removePeerRecord(r.Home, key.Slug(), runtimeStop.peerOwnerPIDs()...); err != nil {
		return fmt.Errorf("remove scenario peer record: %w", err)
	}
	return nil
}

// Restart shares the start pipeline: it is a start whose first step is an
// unconditional stop (stopFirst). Fresh artifacts are reused; callers opt
// into an unconditional rebuild with ForceSetup.
func (r *Runner) Restart(name string, opts StartOptions) (Result, error) {
	key, err := scenarioruntime.ParseInstanceKey(name, opts.Variant)
	if err != nil {
		return Result{}, err
	}
	opts.Variant = key.Variant
	slug := key.Slug()
	r.logInfo("Scenario restart requested", logx.AttrScenario, slug)
	if opts.ForceSetup {
		opts.ForceSetupScenario = key.Scenario
	}
	opts.Operation = lifecycleOperationRestart
	opts.stopFirst = true
	result, err := r.startOrAttach(key, opts)
	if err != nil {
		r.logError("Scenario restart failed", err, logx.AttrScenario, slug)
		return Result{}, err
	}
	r.logInfo("Scenario restart completed", logx.AttrScenario, slug, logx.AttrStatus, result.Health)
	return result, nil
}

// RestartContext is the explicit cancellation-aware restart entry point.
func (r *Runner) RestartContext(ctx context.Context, name string, opts StartOptions) (Result, error) {
	opts.Context = ctx
	return r.Restart(name, opts)
}

// enforceScenarioHostRequirements resolves and installs host requirements
// declared directly on the scenario. Resource-level declarations are handled by
// enforceResourceHostRequirements before each resource dep starts, so scope is
// kept tight: only the root manifest plus the scenario's own declarations.
// A scenario with no declared hostTools/hostSafeguards yields a no-op.
func (r *Runner) enforceScenarioHostRequirements(ctx context.Context, item scenario.Scenario) error {
	return r.enforceScenarioHostRequirementsTree(ctx, item, []string{item.Path})
}

func scenarioTreeHasRequiredHostRequirements(root scenario.Scenario, paths []string) bool {
	for _, path := range paths {
		manifest := root.Manifest
		if path != root.Path {
			loaded, err := scenario.ReadService(filepath.Join(path, repocontractmeta.ProjectConfigDir, "service.json"))
			if err != nil {
				// A failed read must not turn a required host check into an
				// accidental skip. The subsequent canonical resolver reports the
				// actionable manifest error.
				return true
			}
			manifest = loaded
		}
		for _, declaration := range append(append([]hostreqspec.Declaration{}, manifest.HostTools...), manifest.HostSafeguards...) {
			if declaration.Required {
				return true
			}
		}
	}
	return false
}

// startTreeScenarioPaths preflights the root and the dependencies whose
// failure would block this start. Ignored dependencies need no checks. An
// optional dependency checks its own requirements in executeStart, so its
// failure can degrade gracefully. A serving dependency needs no build tools
// until replaced, though its own required dependencies may still need to start.
func (r *Runner) startTreeScenarioPaths(ctx context.Context, root scenario.Scenario, bestEffort bool) ([]string, error) {
	paths := []string{}
	seen := map[string]struct{}{}
	var visit func(scenario.Scenario) error
	visit = func(item scenario.Scenario) error {
		if _, ok := seen[item.Path]; ok {
			return nil
		}
		seen[item.Path] = struct{}{}
		if item.Path == root.Path || !r.dependencyServing(ctx, item) {
			paths = append(paths, item.Path)
		}
		for dependencyName, declaration := range item.Manifest.Dependencies.Scenarios {
			decision := resolveDependencyDecision(declaration, bestEffort)
			if decision.policy == scenario.DependencyStartupPolicyIgnore || decision.continueOnFailure {
				continue
			}
			dependency, err := r.loadScenario(dependencyName, "")
			if err != nil {
				return err
			}
			if err := visit(dependency); err != nil {
				return err
			}
		}
		return nil
	}
	if err := visit(root); err != nil {
		return nil, err
	}
	slices.Sort(paths)
	return paths, nil
}

// dependencyServing reports whether a dependency (resolved at live, as the
// dependency bootstrap resolves it) has an authoritative running instance.
func (r *Runner) dependencyServing(ctx context.Context, dependency scenario.Scenario) bool {
	view, err := r.lookupRegistryRuntime(ctxOrBackground(ctx), dependency)
	return err == nil && view.Authoritative
}

func (r *Runner) enforceScenarioHostRequirementsTree(ctx context.Context, item scenario.Scenario, paths []string) error {
	deps := r.runtimeDeps()
	if deps.enforceHostRequirements == nil {
		return nil
	}
	when := "develop"
	// A deployed release is already built. Development-only host tools such
	// as frontend generators must not be required merely to start it.
	if carriesBuilds(item) {
		when = "start"
	}
	if _, err := deps.enforceHostRequirements(ctx, vrooliruntime.Options{
		Root:          r.Root,
		Home:          r.Home,
		Environment:   r.environmentProfile(),
		When:          when,
		Resources:     "none",
		ScenarioPaths: paths,
		AutoInstall:   true,
		Stdout:        r.Out,
		Stderr:        r.Err,
		Label:         "scenario-tree:" + item.Slug,
	}); err != nil {
		r.logError("Host requirements enforcement failed", err, logx.AttrScenario, item.Slug)
		return err
	}
	return nil
}

// enforceResourceHostRequirements installs the host requirements declared on a
// single resource manifest before the resource itself is started. Root-manifest
// tools are always included by the resolver, which is fine — handlers are
// idempotent.
func (r *Runner) enforceResourceHostRequirements(ctx context.Context, resourceName string) error {
	deps := r.runtimeDeps()
	if deps.enforceHostRequirements == nil {
		return nil
	}
	if _, err := deps.enforceHostRequirements(ctx, vrooliruntime.Options{
		Root:        r.Root,
		Home:        r.Home,
		Environment: r.environmentProfile(),
		When:        "develop",
		Resources:   resourceName,
		Scenarios:   "none",
		AutoInstall: true,
		Stdout:      r.Out,
		Stderr:      r.Err,
		Label:       "resource:" + resourceName,
	}); err != nil {
		r.logError("Host requirements enforcement failed", err, logx.AttrDependency, resourceName)
		return err
	}
	return nil
}

func (r *Runner) logger() *slog.Logger {
	if r == nil || r.Logger == nil {
		return logx.WithSubsystem(slog.Default(), "lifecycle")
	}
	return r.Logger
}

func (r *Runner) logDebug(msg string, args ...any) {
	r.logger().Debug(msg, args...)
}

func (r *Runner) logInfo(msg string, args ...any) {
	r.logger().Info(msg, args...)
}

func (r *Runner) logWarn(msg string, args ...any) {
	r.logger().Warn(msg, args...)
}

func (r *Runner) logError(msg string, err error, args ...any) {
	logx.Error(r.logger(), msg, err, args...)
}

// verifyPortsReleased polls each port for up to ~2 s after the kill loop and
// returns a loud error if any are still held. Surfacing this at stop time
// lets Restart fail fast with a diagnostic rather than silently racing into
// a Start that will itself fail with the generic "port already in use".
func (r *Runner) verifyPortsReleased(key scenarioruntime.InstanceKey, portsToCheck map[int]struct{}) error {
	// Compatibility wrapper for tests and library callers without a lifecycle
	// context. The start/stop path uses the context-aware variant below.
	return r.verifyPortsReleasedContext(context.Background(), key, portsToCheck)
}

func (r *Runner) verifyPortsReleasedContext(ctx context.Context, key scenarioruntime.InstanceKey, portsToCheck map[int]struct{}) error {
	if len(portsToCheck) == 0 {
		return nil
	}
	scenarioName := key.Slug()
	deps := r.runtimeDeps()
	stillBound := make(map[int][]int)
	err := AwaitContext(ctx, r.awaitClock(), AwaitPolicy{Timeout: tuning.LifecycleTransitionTimeout(), Interval: tuning.LifecyclePollInterval()}, func() (bool, error) {
		stillBound = make(map[int][]int)
		for port := range portsToCheck {
			got, err := deps.listeningPIDs(port)
			if err != nil {
				// listeningPIDs swallows exec errors to nil; any real error
				// means we cannot verify, so surface it.
				return false, fmt.Errorf("verify port %d released: %w", port, err)
			}
			if len(got) > 0 {
				stillBound[port] = got
			}
		}
		return len(stillBound) == 0, nil
	})
	if err != nil && ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil && !errors.Is(err, ErrAwaitExpired) {
		return err
	}
	if len(stillBound) == 0 {
		return nil
	}
	// Emit one error-level line per stuck port and a single aggregated
	// error back up through Stop. We deliberately continue to the lock
	// cleanup on the caller's side so a partial stop still tears down
	// everything it can.
	for port, pids := range stillBound {
		r.logError("Port still bound after stop", nil,
			logx.AttrScenario, scenarioName,
			"port", port,
			"pids", pids)
	}
	return fmt.Errorf("stop %s: port(s) still bound after kill: %v", scenarioName, stillBound)
}
