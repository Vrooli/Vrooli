package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/vrooli/vrooli/internal/logx"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

func (r *Runner) WaitForHealth(item scenario.Scenario, env map[string]string) (string, error) {
	return r.waitForHealth(context.Background(), item, env)
}

func (r *Runner) waitForHealth(ctx context.Context, item scenario.Scenario, env map[string]string) (string, error) {
	status, _, err := r.waitForHealthSnapshot(ctx, item, env)
	return status, err
}

func (r *Runner) waitForHealthSnapshot(ctx context.Context, item scenario.Scenario, env map[string]string) (string, scenarioruntime.HealthSnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	health := item.Manifest.HealthConfig()
	if err := r.awaitScenarioReadiness(ctx, item, env); err != nil {
		return scenarioruntime.HealthStatusUnhealthy, scenarioruntime.HealthSnapshot{}, err
	}
	if health == nil || len(health.Checks) == 0 {
		r.logInfo("Scenario has no health checks; treating as running", logx.AttrScenario, item.Slug, logx.AttrStatus, scenarioruntime.StatusRunning)
		return scenarioruntime.StatusRunning, r.observeScenarioHealth(ctx, item, nil, nil), nil
	}
	ports := healthPortsFromEnv(item.Manifest, env)
	r.logDebug("Waiting for scenario health", logx.AttrScenario, item.Slug, logx.AttrChecks, len(health.Checks), logx.AttrPorts, ports)

	var lastStatus string
	var snapshot scenarioruntime.HealthSnapshot
	err := AwaitContext(ctx, r.awaitClock(), healthAwaitPolicy(health.Timeout, health.Interval), func() (bool, error) {
		snapshot = r.observeScenarioHealth(ctx, item, ports, env)
		lastStatus = snapshot.Status
		return lastStatus == scenarioruntime.HealthStatusHealthy && healthSnapshotReady(snapshot), nil
	})
	if err == nil {
		r.logInfo("Scenario reported healthy", logx.AttrScenario, item.Slug, logx.AttrStatus, lastStatus)
		return lastStatus, snapshot, nil
	}
	if ctx.Err() != nil {
		return lastStatus, snapshot, ctx.Err()
	}
	// Deadline expiry. Degraded-after-timeout is a success path: non-critical
	// checks failing must not fail the start.
	if lastStatus == scenarioruntime.HealthStatusDegraded && healthSnapshotReady(snapshot) {
		r.logWarn("Scenario health checks degraded after timeout", logx.AttrScenario, item.Slug, logx.AttrStatus, lastStatus)
		return lastStatus, snapshot, nil
	}
	r.logWarn("Scenario health checks failed before timeout", logx.AttrScenario, item.Slug, logx.AttrStatus, lastStatus)
	return lastStatus, snapshot, fmt.Errorf("scenario %q failed health/readiness checks: %s", item.Slug, snapshot.Error)
}

func (r *Runner) observeScenarioHealth(ctx context.Context, item scenario.Scenario, ports map[string]int, env map[string]string) scenarioruntime.HealthSnapshot {
	return r.observeScenarioHealthWithProof(ctx, item, ports, env, false)
}

// observeScenarioAvailability is for reuse decisions. A serving dependency
// that predates the standard health envelope still answers with availability;
// treating its absent identity as failed proof would stop and rebuild a healthy
// shared process. A served identity that differs from the recorded one remains
// a failure. Startup acceptance and explicit waits keep strict proof.
func (r *Runner) observeScenarioAvailability(ctx context.Context, item scenario.Scenario, ports map[string]int, env map[string]string) scenarioruntime.HealthSnapshot {
	return r.observeScenarioHealthWithProof(ctx, item, ports, env, true)
}

func (r *Runner) observeScenarioHealthWithProof(ctx context.Context, item scenario.Scenario, ports map[string]int, env map[string]string, allowUnprovenIdentity bool) scenarioruntime.HealthSnapshot {
	if env == nil {
		env = map[string]string{}
	}
	bindings, err := item.Manifest.ArtifactHealthChecks()
	if err != nil {
		return scenarioruntime.HealthSnapshot{Status: scenarioruntime.HealthStatusUnhealthy, Error: err.Error()}
	}
	return (scenarioruntime.HealthProbe{Clock: healthObservationClock(r.runtimeDeps().now), AllowLegacyHTTP: true}).Probe(ctx, scenarioruntime.HealthProbeInput{
		ArtifactChecks: bindings, Scenario: item.Slug, HealthConfig: item.Manifest.HealthConfig(), Ports: ports,
		ExpectedBuildIdentity:             env[buildIdentityEnv],
		ExpectedRuntimeReleaseID:          env[runtimeReleaseIDEnv],
		ExpectedRuntimeReleaseOperationID: env[runtimeReleaseOperationIDEnv],
		ExpectedStartOperationID:          env[startOperationIDEnv],
		AllowUnprovenIdentity:             allowUnprovenIdentity,
	})
}

type healthObservationClock func() time.Time

func (c healthObservationClock) Now() time.Time { return c() }

func healthSnapshotReady(snapshot scenarioruntime.HealthSnapshot) bool {
	return snapshot.Readiness == nil || *snapshot.Readiness
}

// awaitScenarioReadiness evaluates every launched component before the
// scenario-level health contract. StartupGracePeriod is a failure ceiling: a
// component that becomes ready immediately proceeds immediately, while a
// failing probe is allowed to retry until the ceiling.
func (r *Runner) awaitScenarioReadiness(ctx context.Context, item scenario.Scenario, env map[string]string) error {
	if len(item.Manifest.Components) == 0 {
		return nil
	}
	policy := scenarioReadinessPolicy
	if health := item.Manifest.HealthConfig(); health != nil && health.StartupGracePeriod > 0 {
		policy.Timeout = time.Duration(health.StartupGracePeriod) * time.Millisecond
	}
	names := readinessComponents(item, false)
	var lastErr error
	err := AwaitContext(ctx, r.awaitClock(), policy, func() (bool, error) {
		var conditionErr error
		lastErr, conditionErr = r.probeComponents(item, names, env)
		return lastErr == nil && conditionErr == nil, conditionErr
	})
	if err == nil || ctx.Err() != nil {
		return ctx.Err()
	}
	if lastErr != nil {
		return fmt.Errorf("scenario %q was not ready before %s: %w", item.Slug, policy.Timeout, lastErr)
	}
	return err
}

func readinessComponents(item scenario.Scenario, processOnly bool) []string {
	names := make([]string, 0, len(item.Manifest.Components))
	for name := range item.Manifest.Components {
		component := item.Manifest.Components[name]
		// Supervised components are probed through their supervisor; asset
		// components are build-only and never become a process.
		if component.Run.SupervisedBy != "" || isAssetComponent(component) {
			continue
		}
		if !processOnly || derivedReadiness(component).Type == "process_alive" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// Retry transient probe failures. Invalid conditions are terminal.
func (r *Runner) probeComponents(item scenario.Scenario, names []string, env map[string]string) (transient, terminal error) {
	probe := componentProbe{runner: r, slug: recordSlug(item), manifest: item.Manifest, env: env}
	for _, name := range names {
		component := item.Manifest.Components[name]
		if ok, _, err := stepConditionsMet(item, component.Run.Condition, env); err != nil {
			return nil, err
		} else if !ok {
			continue
		}
		if err := probe.check(name, component); err != nil && transient == nil {
			transient = fmt.Errorf("component %q: %w", name, err)
		}
	}
	return transient, nil
}

func (r *Runner) isRegistryRuntimeServingHealthy(item scenario.Scenario, view registryRuntimeView) bool {
	return r.registryRuntimeServingHealthy(context.Background(), item, view, false)
}

func (r *Runner) registryRuntimeServingHealthy(ctx context.Context, item scenario.Scenario, view registryRuntimeView, requireExactProof bool) bool {
	_, ready := r.probeRegistryRuntime(ctx, item, view, requireExactProof)
	return ready
}

func (r *Runner) probeRegistryRuntime(ctx context.Context, item scenario.Scenario, view registryRuntimeView, requireExactProof bool) (scenarioruntime.HealthSnapshot, bool) {
	var snapshot scenarioruntime.HealthSnapshot
	if !view.Authoritative {
		return snapshot, false
	}
	deps := r.runtimeDeps()
	// Orphan-squat guard — align lifecycle health with test-genie's
	// targetruntime.resolveURLs, which requires the recorded owner PID to be alive
	// before trusting a port probe. Reconciliation keeps an instance authoritative
	// for the whole heartbeat TTL even if its owner died mid-window, so a foreign
	// process squatting a bound port could answer the manifest probe and read as
	// healthHealthy while the real owner is gone. When the recorded owner PID is known
	// and not running, the data plane belongs to an orphan, not this instance —
	// report unhealthy no matter who answers the port. Unknown owner PID (nil) or
	// an unavailable liveness probe is NOT condemned (positive bad evidence only).
	if pid := view.Instance.OwnerPID; pid != nil && view.Instance.OwnerKind != scenarioruntime.OwnerKindSupervisor &&
		deps.isPIDRunning != nil && !deps.isPIDRunning(*pid) {
		r.logWarn("Registry runtime owner pid is not alive; a bound port answered by another process would be an orphan squat",
			logx.AttrScenario, item.Slug, "owner_pid", *pid)
		return snapshot, false
	}
	health := item.Manifest.HealthConfig()
	if health == nil || len(health.Checks) == 0 {
		snapshot = r.observeScenarioAvailability(ctx, item, view.Ports, nil)
		if requireExactProof || snapshot.Status != scenarioruntime.HealthStatusNotConfigured {
			return snapshot, false
		}
		// A lease alone cannot establish that a portless worker survived.
		env := map[string]string{
			runtimeRegistryInstanceEnv:   view.Instance.InstanceID,
			runtimeRegistryGenerationEnv: strconv.FormatInt(view.Instance.Generation, 10),
		}
		for key, port := range view.Ports {
			env[key] = strconv.Itoa(port)
		}
		transient, terminal := r.probeComponents(item, readinessComponents(item, true), env)
		if err := errors.Join(transient, terminal); err != nil {
			snapshot.Status = scenarioruntime.HealthStatusUnknown
			snapshot.Error = err.Error()
			return snapshot, false
		}
		return snapshot, true
	}
	probe := r.observeScenarioAvailability
	if requireExactProof {
		probe = r.observeScenarioHealth
	}
	// Retry transient probe failures before condemning a running dependency:
	// a single dropped/slow probe must not trigger a stop+rebuild+restart of a
	// process that is actually fine. Bounded to a few quick attempts
	// (registryHealthRetryPolicy: 3 over ~3s) since the registry already
	// proved the instance is *running* — we are only confirming data-plane
	// readiness. We fail toward reuse only after the probe is persistently bad.
	healthy := false
	_ = AwaitContext(ctx, r.awaitClock(), registryHealthRetryPolicy, func() (bool, error) {
		// Reuse asks whether this owner is available. A legacy endpoint cannot
		// prove served-image identity, but missing identity is not failed health
		// and must not churn a serving shared dependency. Startup acceptance
		// separately requires the expected image through waitForHealthSnapshot.
		snapshot = probe(ctx, item, view.Ports, map[string]string{
			buildIdentityEnv:             view.Instance.BuildIdentity,
			runtimeReleaseIDEnv:          view.Instance.RuntimeReleaseID,
			runtimeReleaseOperationIDEnv: view.Instance.RuntimeReleaseOperationID,
			startOperationIDEnv:          view.Instance.StartOperationID,
		})
		healthy = healthSnapshotReady(snapshot) && (snapshot.Status == scenarioruntime.HealthStatusHealthy ||
			!requireExactProof && snapshot.Status == scenarioruntime.HealthStatusDegraded)
		return healthy, nil
	})
	return snapshot, healthy
}
