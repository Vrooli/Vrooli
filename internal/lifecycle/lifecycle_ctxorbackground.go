package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/vrooli/vrooli/internal/credentialauthority"
	"github.com/vrooli/vrooli/internal/logx"
	"github.com/vrooli/vrooli/internal/ports"
	resourceenv "github.com/vrooli/vrooli/internal/resources/env"
	"github.com/vrooli/vrooli/internal/scenario"
)

func ctxOrBackground(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

// Selection cannot be safely unwound if the candidate may still serve.
var errCandidateMayBeRunning = errors.New("candidate may still be running; verify process ownership and health before retrying")

// executeStart runs the start steps for one instance whose teardown/reuse
// arbitration is already settled: registry lease, host requirements, port
// environment, setup (when needed), develop, health gate, registry
// finalization, and supervisor handoff. It owns the failure rollback for
// side effects it created.
//
//nolint:gocyclo // start execution preserves dependency, setup, process, timeout, and ownership transitions.
func (r *Runner) executeStart(item scenario.Scenario, opts StartOptions, forceSetup bool, session *startSession, failedDeps, failedResources []string) (result Result, err error) {
	ctx := session.context()
	cleanupOnError := false
	runtimeSession := disabledRuntimeRegistrySession()
	defer func() {
		if err == nil {
			if closeErr := runtimeSession.close(); closeErr != nil {
				err = errors.Join(errCandidateMayBeRunning, closeErr)
			}
			return
		}
		if runtimeErr := runtimeSession.fail(ctx, err); runtimeErr != nil {
			err = errors.Join(err, runtimeErr)
		}
		_ = runtimeSession.close()
		if !cleanupOnError {
			return
		}
		// Rollback is intentionally scoped to the scenario currently being started.
		// Dependencies and resources that were started earlier in the recursive chain
		// are shared runtime infrastructure and may already be needed by other live
		// scenarios, so this rollback must not unwind them opportunistically.
		if cleanupErr := r.cleanupScenarioRuntimeWithRegistryContext(ctx, item.Slug, item.Variant, opts.CustomPath, false, false, false); cleanupErr != nil {
			r.logError("Failed to roll back failed scenario start", cleanupErr, logx.AttrScenario, recordSlug(item))
			err = errors.Join(err, errCandidateMayBeRunning, fmt.Errorf("rollback failed: %w", cleanupErr))
		}
	}()

	if err := r.settleAppData(ctx, item, opts); err != nil {
		return Result{}, err
	}
	runtimeSession, err = r.beginRuntimeRegistryStart(ctx, item, opts.DemandManaged, opts.lifecycleOperationID)
	if err != nil {
		return Result{}, err
	}
	runtimeSession.instanceStorageRoot, err = resolveInstanceStorageRoot(opts.InstanceStorageRoot)
	if err != nil {
		return Result{}, err
	}
	r.publish(ProgressEvent{
		Kind: EventRuntimeIdentitySelected, Scenario: item.Slug,
		RuntimeInstanceID: runtimeSession.instance.InstanceID, RuntimeReleaseID: runtimeSession.instance.RuntimeReleaseID,
		RuntimeReleaseOperationID: runtimeSession.instance.RuntimeReleaseOperationID,
		RuntimeBuildIdentity:      runtimeSession.instance.BuildIdentity,
	})

	if _, covered := opts.hostRequirementsPreflighted[item.Path]; !covered {
		if err := r.enforceScenarioHostRequirements(ctx, item); err != nil {
			return Result{}, err
		}
	}

	bound := r.environmentBindings(ctx, item, failedResources)
	env, err := r.prepareScenarioEnvironmentWithCleanup(ctx, bound, runtimeSession, opts.recoveryOf == "")
	cleanupOnError = true
	if err != nil {
		return Result{}, err
	}
	if opts.AcceptCredentialLoss {
		env.EnvVars["VROOLI_ACCEPT_CREDENTIAL_LOSS"] = "1"
	}
	if err := applyVariantDependencies(item, opts.VariantDependencies, env.EnvVars); err != nil {
		return Result{}, err
	}
	if err := runtimeSession.adoptOrReservePorts(ctx, item, env); err != nil {
		return Result{}, err
	}
	runtimeSession.injectEnv(env.EnvVars)

	setupNeeded, _, err := r.setupNeededCachedWithBuildEnv(item, forceSetup, session, env.EnvVars)
	if err != nil {
		return Result{}, err
	}

	if setupNeeded {
		if err := r.admitVariantBuild(ctx, item, forceSetup); err != nil {
			return Result{}, err
		}
		r.publish(ProgressEvent{Kind: EventPhaseStarted, Scenario: item.Slug, Phase: "setup"})
		r.logInfo("Executing setup phase for scenario", logx.AttrScenario, item.Slug, logx.AttrPhase, "setup")
		if err := runtimeSession.setPhase(ctx, "setup"); err != nil {
			return Result{}, err
		}
		if err := runtimeSession.keepLeaseAlive(ctx, r.leaseRenewalWarning(item, "setup"), func() error {
			_, err := r.runWithLifecycleLog(startLifecycleLogContext(instanceLogName(item), opts.Operation, "setup", opts.lifecycleLogRunID), func(logWriter, childWriter io.Writer) error {
				// This start's own registry instance is not another occupant of the scenario.
				_, err := r.executePhaseDetailed(withOwnedInstances(ctx, runtimeSession.instance.InstanceID), item, "setup", env.EnvVars, logWriter, childWriter, forceSetup)
				return err
			})
			return err
		}); err != nil {
			return Result{}, err
		}
		// Record the content-fingerprint manifest for every freshness-checked
		// artifact now that setup has (re)built them. Subsequent checks become
		// manifest-authoritative; the next freshness eval reads a stat-cache
		// stamp instead of walking the source tree.
		if err := runtimeSession.heartbeat(ctx); err != nil {
			return Result{}, err
		}
		r.publish(ProgressEvent{Kind: EventPhaseCompleted, Scenario: item.Slug, Phase: "setup"})
	}

	r.publish(ProgressEvent{Kind: EventPhaseStarted, Scenario: item.Slug, Phase: "develop"})
	r.logInfo("Executing develop phase for scenario", logx.AttrScenario, item.Slug, logx.AttrPhase, "develop")
	if err := runtimeSession.setPhase(ctx, "develop"); err != nil {
		return Result{}, err
	}
	if err := runtimeSession.keepLeaseAlive(ctx, r.leaseRenewalWarning(item, "develop"), func() error {
		_, err := r.runWithLifecycleLog(startLifecycleLogContext(instanceLogName(item), opts.Operation, "develop", opts.lifecycleLogRunID), func(logWriter, childWriter io.Writer) error {
			_, err := r.executePhaseDetailed(ctx, item, "develop", env.EnvVars, logWriter, childWriter, false)
			return err
		})
		return err
	}); err != nil {
		return Result{}, err
	}
	if err := runtimeSession.heartbeat(ctx); err != nil {
		return Result{}, err
	}
	r.publish(ProgressEvent{Kind: EventPhaseCompleted, Scenario: item.Slug, Phase: "develop"})

	r.publish(ProgressEvent{Kind: EventHealthWaiting, Scenario: item.Slug})
	healthStatus, healthSnapshot, err := r.waitForHealthSnapshot(ctx, item, env.EnvVars)
	if err != nil {
		return Result{}, err
	}
	if err := runtimeSession.recordHealth(ctx, item, healthSnapshot); err != nil {
		return Result{}, err
	}

	if err := runtimeSession.bindPorts(ctx); err != nil {
		return Result{}, err
	}
	if err := runtimeSession.markRunning(ctx, item); err != nil {
		return Result{}, err
	}
	if err := r.ensureRuntimeSupervisor(ctx, runtimeSession); err != nil {
		return Result{}, err
	}
	// Ownership must change hands before this process does, or the instance is
	// left leased to a PID that is about to disappear.
	r.attachSupervision(ctx, &runtimeSession, item)
	if err := runtimeSession.publishPeerRecord(ctx, r.Home); err != nil {
		return Result{}, err
	}

	if len(failedDeps) > 0 {
		r.logWarn("Scenario started in degraded mode",
			logx.AttrScenario, item.Slug,
			logx.AttrStatus, healthStatus,
			"failed_dependencies", failedDeps,
		)
	}
	if len(failedResources) > 0 {
		r.logWarn("Scenario started with degraded resources",
			logx.AttrScenario, item.Slug,
			logx.AttrStatus, healthStatus,
			"failed_resources", failedResources,
		)
	}

	r.printCredentialGapSummary(env)

	result = Result{
		Scenario:                        item,
		AllocatedPorts:                  env.AllocatedPorts,
		Health:                          healthStatus,
		RuntimeInstanceID:               runtimeSession.instance.InstanceID,
		RuntimeReleaseID:                runtimeSession.instance.RuntimeReleaseID,
		RuntimeReleaseOperationID:       runtimeSession.instance.RuntimeReleaseOperationID,
		RuntimeBuildIdentity:            runtimeSession.instance.BuildIdentity,
		HealthBuildIdentity:             healthSnapshot.BuildIdentity,
		HealthRuntimeReleaseID:          healthSnapshot.RuntimeReleaseID,
		HealthRuntimeReleaseOperationID: healthSnapshot.RuntimeReleaseOperationID,
		HealthStartOperationID:          healthSnapshot.StartOperationID,
		FailedDependencies:              failedDeps,
		FailedResources:                 failedResources,
		CredentialGaps:                  env.CredentialGaps,
	}
	cleanupOnError = false
	return result, nil
}

func (r *Runner) bootstrapScenarioDependencies(item scenario.Scenario, opts StartOptions, session *startSession) ([]string, []string, error) {
	failedDeps, err := r.ensureDependencies(item, opts, session)
	if err != nil {
		return nil, nil, err
	}
	failedResources, err := r.ensureResourceDependencies(item, opts)
	if err != nil {
		return nil, nil, err
	}
	return failedDeps, failedResources, nil
}

// printCredentialGapSummary tells the operator, at the end of a successful
// start, exactly which variable is missing from which resource and the command
// that fixes it. The start succeeded; this is the follow-up work, so it reads
// as a to-do list rather than as a failure.
func (r *Runner) printCredentialGapSummary(env ports.Environment) {
	if len(env.CredentialGaps) == 0 {
		return
	}
	// Routed through r.Err directly rather than consoleErr: this is actionable
	// operator work, so it must survive quiet mode exactly as error replay does.
	out := r.Err
	if out == nil {
		return
	}
	required, _ := credentialGapCounts(env.CredentialGaps)
	if required == 0 && env.CredentialProvider == credentialauthority.ProviderAvailable {
		fmt.Fprintf(out, "\nOptional credentials not resolved (%d); the scenario is running normally, and these optional capabilities are unavailable:\n",
			len(env.CredentialGaps))
	} else {
		fmt.Fprintf(out, "\nCredentials not resolved (%d); the scenario is running with degraded resources:\n",
			len(env.CredentialGaps))
	}
	for _, gap := range env.CredentialGaps {
		label := gap.Env
		if gap.Label != "" {
			label += " (" + gap.Label + ")"
		}
		requirement := "optional"
		if gap.Required {
			requirement = "required"
		}
		fmt.Fprintf(out, "  %s → %s [%s]\n      %s\n", gap.Resource, label, requirement, gap.Remediation)
	}
	fmt.Fprintf(out, "  Provisioning a credential takes effect on the next resource use; no control-plane restart is needed.\n\n")
}

// logCredentialGaps emits one line per start, not one per descriptor: a
// resource declares several credentials, and identical
// warnings would bury the one fact the operator needs.
func (r *Runner) logCredentialGaps(slug string, env ports.Environment) {
	if len(env.CredentialGaps) == 0 {
		return
	}
	required, optional := credentialGapCounts(env.CredentialGaps)
	first := env.CredentialGaps[0]
	args := []any{
		logx.AttrScenario, slug,
		"credential_gaps", len(env.CredentialGaps),
		"required_gaps", required,
		"optional_gaps", optional,
		"provider_state", string(env.CredentialProvider),
		"first_variable", first.Env,
		"remediation", first.Remediation,
	}
	if required > 0 || env.CredentialProvider != credentialauthority.ProviderAvailable {
		r.logWarn("Scenario started with unresolved credentials", args...)
		return
	}
	r.logInfo("Scenario started with optional credentials unavailable", args...)
}

// logRefusedCallerEnvironment records, by name only, the security-relevant
// variables in the caller's environment that the scenario's processes will not
// inherit (scenario_env.go). A restart from an agent shell carrying an auth
// mode or identity token is therefore visible in the lifecycle log.
func (r *Runner) logRefusedCallerEnvironment(slug string) {
	names := droppedSecurityEnvNames(os.Environ())
	if len(names) == 0 {
		return
	}
	args := []any{logx.AttrScenario, slug, "refused_security_env", strings.Join(names, ",")}
	for _, name := range names {
		// Agent identity and session markers are routinely present in an agent
		// shell; an authentication setting there is a misconfiguration signal.
		if strings.HasPrefix(name, "VROOLI_AUTH_") || strings.HasPrefix(name, "VROOLI_CLOUDFLARE_ACCESS_") {
			r.logWarn("Caller authentication settings ignored; scenario uses its declared configuration", args...)
			return
		}
	}
	r.logInfo("Caller environment not inherited by scenario processes", args...)
}

func credentialGapCounts(gaps []resourceenv.MissingCredential) (required, optional int) {
	for _, gap := range gaps {
		if gap.Required {
			required++
		} else {
			optional++
		}
	}
	return required, optional
}

func (r *Runner) prepareScenarioEnvironmentWithCleanup(ctx context.Context, item scenario.Scenario, runtimeSession runtimeRegistrySession, cleanup bool) (ports.Environment, error) {
	if cleanup {
		if err := r.cleanupFixedPortOrphans(item); err != nil {
			return ports.Environment{}, err
		}
	}

	if ctx == nil {
		ctx = context.Background()
	}
	env, err := r.Ports.BuildEnvironmentWithRuntimeClaims(item, nil, runtimeSession.portClaimOptions(ctx))
	if err != nil {
		return ports.Environment{}, err
	}
	if err := r.applyManifestAuthentication(ctx, item, env.EnvVars); err != nil {
		return ports.Environment{}, err
	}
	if err := r.applyPortableMediaEnvironment(ctx, item, env.EnvVars); err != nil {
		return ports.Environment{}, err
	}
	r.logCredentialGaps(item.Slug, env)
	r.logRefusedCallerEnvironment(item.Slug)

	return env, nil
}

// applyManifestAuthentication is the control-plane binding between a
// scenario's non-secret authentication declaration and the environment seen
// by its managed processes. The mode is the manifest default
// (ResolveAuthMode); placeholders resolve from the lifecycle environment and
// the owning control plane's binding. The caller's environment is never
// consulted, so a shell that exports VROOLI_AUTH_MODE or a Cloudflare audience
// cannot change how a restarted scenario authenticates.
func (r *Runner) applyManifestAuthentication(ctx context.Context, item scenario.Scenario, env map[string]string) error {
	if item.Manifest.Authentication == nil {
		return nil
	}
	profile := item.Manifest.Authentication
	if profile.RequiresAuthenticator {
		dependency, ok := item.Manifest.Dependencies.Scenarios["scenario-authenticator"]
		if !ok || !dependency.Enabled {
			return fmt.Errorf("scenario %s authentication profile requires enabled scenario-authenticator dependency", item.Slug)
		}
	}
	resolution := ResolveAuthMode(profile)
	personalLocalRisk, err := CheckPersonalLocal(profile, resolution.Mode)
	if err != nil {
		return fmt.Errorf("scenario %s: %w", item.Slug, err)
	}
	resolved := make(map[string]string, len(env)+1)
	for key, value := range env {
		resolved[key] = value
	}
	mode := resolution.Mode
	resolved[authModeEnv] = mode
	var resolvedRecoveryURL string
	if r.AuthBindings != nil {
		name := strings.ToLower(strings.TrimSpace(profile.Profile))
		usesCloudflare := name == "cloudflare_access" || (name == "hybrid" && (mode == "" || mode == "shared_provider"))
		if usesCloudflare {
			binding, err := r.AuthBindings.ResolveAuthenticationBinding(ctx, item)
			if err != nil {
				return fmt.Errorf("scenario %s authentication runtime binding: %w", item.Slug, err)
			}
			resolved["VROOLI_CLOUDFLARE_ACCESS_TEAM_DOMAIN"] = binding.TeamDomain
			resolved["VROOLI_CLOUDFLARE_ACCESS_AUDIENCE"] = binding.Audience
			if strings.TrimSpace(binding.RecoveryURL) != "" {
				resolvedRecoveryURL = binding.RecoveryURL
				resolved["VROOLI_AUTH_RECOVERY_URL"] = binding.RecoveryURL
			}
		}
	}
	authEnv, err := item.Manifest.Authentication.RuntimeEnvironment(resolved)
	if err != nil {
		return fmt.Errorf("scenario %s authentication runtime binding: %w", item.Slug, err)
	}
	if resolvedRecoveryURL != "" && strings.TrimSpace(item.Manifest.Authentication.RecoveryURL) == "" {
		authEnv["VROOLI_AUTH_RECOVERY_URL"] = resolvedRecoveryURL
	}
	if mode != "" {
		authEnv[authModeSourceEnv] = resolution.Source
	}
	for key, value := range authEnv {
		env[key] = value
	}
	r.logInfo("Scenario authentication mode resolved", logx.AttrScenario, item.Slug, "auth_mode", mode, "auth_mode_source", resolution.Source)
	if personalLocalRisk != "" {
		r.logWarn("Scenario runs in personal_local authentication mode", logx.AttrScenario, item.Slug, "risk", personalLocalRisk)
	}
	return nil
}
