package resources

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/lightingruntime"

	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

type managedServiceDriver struct{}

const (
	managedServiceHealthy   = "healthy"
	managedServiceUnhealthy = "unhealthy"
)

func (managedServiceDriver) Name() string { return accelBridgeManagedService }

// ManagedServiceOwnerLifecycle binds the broker's owner-only management
// surface to the same verified driver used by the control plane. It accepts no
// caller-selected endpoint, PID, command, or artifact: all lifecycle input is
// fixed by the manifest and Controller that created the host.
type ManagedServiceOwnerLifecycle struct {
	Controller *Controller
	Manifest   ResourceManifest
}

func NewManagedServiceOwnerLifecycle(controller *Controller, manifest ResourceManifest) (OwnerLifecycle, error) {
	if controller == nil || strings.TrimSpace(manifest.Name) == "" {
		return nil, fmt.Errorf("managed-service owner lifecycle requires controller and manifest")
	}
	return ManagedServiceOwnerLifecycle{Controller: controller, Manifest: manifest}, nil
}

func (l ManagedServiceOwnerLifecycle) Manage(ctx context.Context, instance ManagedInstance, action string) (any, error) {
	if l.Manifest.Lifecycle.ExclusiveGroup != "" {
		return nil, fmt.Errorf("exclusive group %q requires managed-private lifecycle; shared broker activation refused", l.Manifest.Lifecycle.ExclusiveGroup)
	}
	if l.Controller == nil || instance.Resource != l.Manifest.Name || instance.Provider != resourcedeployment.ProviderManagedShared {
		return nil, fmt.Errorf("owner lifecycle does not match a managed shared %s instance", l.Manifest.Name)
	}
	driver := managedServiceDriver{}
	item := Resource{Name: l.Manifest.Name}
	switch action {
	case brokerTransportStart, brokerTransportRestart:
		var result any
		err := withManagedServiceLifecycleLock(ctx, l.Manifest.Name, func() error {
			if err := l.Controller.withResourceCapacity(ctx, l.Manifest.Name, action, func(ctx context.Context) error {
				return driver.runUserHosted(ctx, l.Controller, item, l.Manifest, action, io.Discard)
			}); err != nil {
				return err
			}
			var err error
			result, err = driver.Status(ctx, l.Controller, item, l.Manifest, false)
			if err == nil {
				settleCutOffPasswordChange(ctx, l.Controller, l.Manifest, io.Discard)
			}
			return err
		})
		return result, err
	case brokerTransportStop:
		var result any
		err := withManagedServiceLifecycleLock(ctx, l.Manifest.Name, func() error {
			if err := driver.runPrivate(ctx, l.Controller, item, l.Manifest, action, io.Discard); err != nil {
				return err
			}
			var err error
			result, err = driver.Status(ctx, l.Controller, item, l.Manifest, true)
			return err
		})
		return result, err
	case "inspect":
		return driver.Status(ctx, l.Controller, item, l.Manifest, false)
	case "logs":
		var output bytes.Buffer
		if err := driver.runPrivate(ctx, l.Controller, item, l.Manifest, action, &output); err != nil {
			return nil, err
		}
		return map[string]string{"logs": output.String()}, nil
	default:
		return nil, fmt.Errorf("unsupported managed-service owner action %q", action)
	}
}

func (d managedServiceDriver) Status(ctx context.Context, controller *Controller, item Resource, manifest ResourceManifest, fast bool) (Status, error) {
	status := Status{Resource: item, StatusCode: StatusCodeOK, Message: "stopped"}
	if err := ensureSupportedPlatform(manifest); err != nil {
		status.StatusCode = StatusCodeUnsupportedPlatform
		status.Message = err.Error()
		status.ProbeError = err.Error()
		return status, nil
	}
	if manifest.Name == openRGBResourceName {
		if err := controller.ValidateOpenRGBNativeResourceStorage(ctx); err != nil {
			status.StatusCode = StatusCodeCommandError
			status.Message = "native OpenRGB storage configuration is unverified"
			status.ProbeError = err.Error()
			return status, nil
		}
	}
	if manifest.ManagedService != nil && manifest.ManagedService.TaskScopedContainer {
		status.Installed = true
		status.Message = "task-scoped runtime; no singleton resource process (use `vrooli resource n8n runtime status --sandbox-id <uuid> --json`)"
		return status, nil
	}
	mode, err := managedServiceProvider(manifest, nil)
	if err != nil {
		status.StatusCode = StatusCodeUnavailable
		status.Message = "managed-service provider policy is invalid"
		status.ProbeError = err.Error()
		return status, nil
	}
	if mode != resourcedeployment.ProviderManagedPrivate && mode != resourcedeployment.ProviderManagedShared {
		status.Installed = true
		status.Message = fmt.Sprintf("%s provider is not locally managed", mode)
		return status, nil
	}

	// Running identity is an independent fact from the current release declaration.
	// Inspect it first so staging an update cannot make a working service appear down.
	supervisor, _, err := managedServiceSupervisorFor(manifest.Name)
	if err != nil {
		return status, err
	}
	state, running, err := supervisor.Status()
	if err != nil {
		status.StatusCode = StatusCodeCommandError
		status.Message = "managed-service state is invalid"
		status.ProbeError = err.Error()
		return status, nil
	}
	status.DeclaredArtifactVersion = manifest.ManagedService.Artifact.Version
	if raw, err := json.Marshal(state); err == nil {
		status.Raw = raw
	}
	if controller.healthObservationOnly {
		return d.observeManagedServiceHealth(ctx, controller, status, manifest, state, running, fast)
	}
	if running {
		status.Installed, status.Running = true, true
		status.RunningArtifactVersion = state.ArtifactVersion
		status.ArtifactUpdateAvailable = state.ArtifactVersion != status.DeclaredArtifactVersion
		if err := verifyManagedServiceRunningArtifact(ctx, state); err != nil {
			status.ArtifactVerification = "failed"
			healthy := false
			status.Healthy = &healthy
			// A process whose artifact cannot be verified stays unavailable
			// to dependent services.
			status.StatusCode, status.ProbeError = StatusCodeUnavailable, err.Error()
			status.Message = managedServiceUnverifiableImageMessage(manifest.Name, manifest.ManagedService.Artifact.Layout)
			return status, nil
		}
		status.ArtifactVerification = "verified"
		if info, err := controller.inspectManagedServiceArtifactWithRunning(ctx, manifest, &state); err != nil {
			status.ArtifactStagingError = err.Error()
		} else {
			status.StagedArtifactVersion = info.Version
			status.ArtifactUpdateAvailable = status.ArtifactUpdateAvailable || state.ArtifactSHA256 != info.SHA256
		}
		return d.withRunningHealth(ctx, controller, status, manifest, state, fast)
	}
	artifactPath, err := managedServiceArtifactPath(controller, manifest)
	if err != nil {
		return status, err
	}
	artifact, err := managedServiceArtifactForLaunch(ctx, controller, manifest, artifactPath)
	if err != nil {
		var drift *FactDriftError
		if errors.As(err, &drift) {
			// The bytes are intact and the host moved. Saying "unavailable"
			// here is what left reranker with no cure: it named neither the
			// cause nor the command that fixes it.
			status.Installed = true
			status.StatusCode = StatusCodeNeedsReacquire
			status.Message = "host facts changed since install; re-acquire with `" + drift.Remediation() + "`"
			status.ProbeError = drift.Error()
			return status, nil
		}
		status.StatusCode = StatusCodeUnavailable
		status.Message = "verified managed-service artifact is unavailable for this host"
		status.ProbeError = err.Error()
		return status, nil
	}
	if err := verifyStagedServiceArtifact(ctx, manifest.Name, artifactPath, artifact); err != nil {
		status.ArtifactVerification = "failed"
		// A digest mismatch is not the same event as a missing or unreadable
		// artifact, and reporting both as "unavailable" is what let a staged,
		// running, GPU-resident resource read as not installed with no cure
		// named. Classify it: the bytes are staged, so the operator needs to
		// know whether the claim moved or the bytes did, and the command that
		// repairs either.
		var cause *ArtifactMismatchError
		if errors.As(err, &cause) {
			status.Installed = true
			status.StatusCode = StatusCodeNeedsReacquire
			status.Message = "staged artifact no longer matches its manifest (" + string(cause.Cause) + "); re-acquire with `" + cause.Remediation() + "`"
			status.ProbeError = cause.Error()
			return status, nil
		}
		status.StatusCode = StatusCodeUnavailable
		status.Message = "verified managed-service artifact is unavailable"
		status.ProbeError = err.Error()
		return status, nil
	}
	status.Installed = true
	status.ArtifactVerification = "verified"
	if declaration := manifest.EffectiveAcceleration(); declaration != nil && len(declaration.Backends) > 0 {
		// A stopped resource cannot have placement evidence, but its declared
		// mode remains known. The explicit sentinel distinguishes that state
		// from a resource that has no acceleration declaration.
		status.DeclaredMode = declaration.Backends[0]
		status.ObservedMode = "not_evaluated"
	}
	status.StagedArtifactVersion = manifest.ManagedService.Artifact.Version
	healthy := false
	status.Healthy = &healthy
	status.Health = "stopped"
	return status, nil
}

func (d managedServiceDriver) withRunningHealth(ctx context.Context, controller *Controller, status Status, manifest ResourceManifest, state ManagedServiceState, fast bool) (Status, error) {
	if declaration := manifest.EffectiveAcceleration(); declaration != nil && len(declaration.Backends) > 0 {
		status.DeclaredMode, status.ObservedMode = declaration.Backends[0], "not_evaluated"
	}
	status.Running = true
	healthy := true
	status.Healthy = &healthy
	status.Health = "running"
	status.Message = "running"
	if fast || len(manifest.HealthChecks) == 0 {
		// Placement is a cheap, independent observation. Keep the expensive
		// readiness/liveness checks out of the fast path, but never leave
		// accelerator fields blank merely because those checks were skipped.
		health := controller.foldPlacementIntoHealth(ctx, manifest, HealthResult{
			Healthy: true,
			Serving: true,
		})
		status = applyHealthToStatus(status, health)
		return d.withCompanionStatus(status, manifest)
	}
	health, err := controller.runResourceHealthChecks(ctx, manifest)
	if err != nil {
		status.StatusCode = StatusCodeCommandError
		status.Message = "health checks failed"
		status.ProbeError = err.Error()
		return status, nil
	}
	status = applyHealthToStatus(status, health)
	if health.Serving {
		if err := verifyManagedWhisperServing(ctx, manifest, state); err != nil {
			unavailable := false
			status.Healthy, status.Serving = &unavailable, &unavailable
			status.Health, status.StatusCode = managedServiceUnhealthy, StatusCodeUnavailable
			status.Message, status.ProbeError = "managed Whisper inference is unavailable", err.Error()
		}
	}
	if status.Message == "" {
		if health.Healthy {
			status.Message = managedServiceHealthy
		} else {
			status.Message = managedServiceUnhealthy
		}
	}
	return d.withCompanionStatus(status, manifest)
}

func (d managedServiceDriver) withCompanionStatus(status Status, manifest ResourceManifest) (Status, error) {
	companions, err := companionStatuses(manifest.Name, manifest.Companions)
	if err != nil {
		status.StatusCode = StatusCodeCommandError
		status.Message = "companion status failed"
		status.ProbeError = err.Error()
		return status, nil
	}
	if len(companions) == 0 {
		return status, nil
	}
	status.Raw = statusRawWithCompanions(status.Raw, companions)
	if down := downCompanions(companions); len(down) > 0 {
		// Optional companions remain visible in the message but do not change
		// the primary resource health verdict.
		status.Message = companionDownMessage(manifest.Name, down)
	}
	if down := requiredDownCompanions(companions); len(down) > 0 {
		healthy := false
		status.Healthy = &healthy
		status.Health = managedServiceUnhealthy
		status.Message = companionDownMessage(manifest.Name, down)
	}
	return status, nil
}

//nolint:gocyclo // managed-service execution handles provider, process, health, and diagnostic action branches.
func (d managedServiceDriver) Run(ctx context.Context, controller *Controller, item Resource, manifest ResourceManifest, action string, args []string, stdout, stderr io.Writer) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if manifest.Name == openRGBResourceName && (action == brokerTransportStart || action == brokerTransportRestart) {
		return runOpenRGBNativeResourceAction(ctx, controller, action, args)
	}
	if requiresOpenRGBNativeStop(manifest.Name, action) {
		if err := requireOpenRGBNativeOperatorAuthority(); err != nil {
			return err
		}
		if err := controller.ValidateOpenRGBNativeResourceStorage(ctx); err != nil {
			return err
		}
		resource := NewOpenRGBHeadless(controller, controller.OpenRGBDevicePolicyVerifier())
		quiesce := controller.openRGBPublicOwners().quiesce
		owner, err := lightingruntime.NewController(controller.Home, lightingruntime.Owners{Resource: resource, Scenario: openRGBNativeStopScenario{quiesce: quiesce}})
		if err != nil {
			return err
		}
		return runOpenRGBNativeStop(ctx, args, owner, resource.StopOpenRGB, quiesce)
	}

	if manifest.ManagedService != nil && manifest.ManagedService.TaskScopedContainer {
		if err := ensureSupportedPlatform(manifest); err != nil {
			return managedServiceDriverError(item.Name, action, "Platform", err)
		}
		if action == "status" {
			status, err := d.Status(ctx, controller, item, manifest, !slices.Contains(args, "--no-fast"))
			if err != nil {
				return err
			}
			if slices.Contains(args, "--format") && nextArgValue(args, "--format") == "json" {
				return json.NewEncoder(stdout).Encode(map[string]any{"installed": status.Installed, "running": status.Running, "healthy": status.Healthy, "health": status.Health, "message": status.Message, "provider": "managed-private"})
			}
			_, err = fmt.Fprintf(stdout, "%s: %s\n", item.Name, status.Message)
			return err
		}
		return managedServiceDriverError(item.Name, action, "Lifecycle", fmt.Errorf("task-scoped container lifecycle is available only through `vrooli resource n8n runtime ...`; generic singleton lifecycle is disabled"))
	}
	if err := ensureSupportedPlatform(manifest); err != nil {
		return managedServiceDriverError(item.Name, action, "Platform", err)
	}
	switch action {
	case "status":
		mode, err := managedServiceProvider(manifest, args)
		if err != nil {
			return managedServiceDriverError(item.Name, action, "Provider", err)
		}
		if mode == resourcedeployment.ProviderAttachOnly {
			return d.statusAttachOnly(ctx, item, manifest, args, stdout)
		}
		status, err := d.Status(ctx, controller, item, manifest, !slices.Contains(args, "--no-fast"))
		if err != nil {
			return err
		}
		if slices.Contains(args, "--format") && nextArgValue(args, "--format") == "json" {
			return json.NewEncoder(stdout).Encode(map[string]any{
				"installed": status.Installed, "running": status.Running, "healthy": status.Healthy,
				"health": status.Health, "message": status.Message, "provider": mode,
			})
		}
		_, err = fmt.Fprintf(stdout, "%s: %s\n", item.Name, status.Message)
		return err
	case "install":
		return ensureManagedServiceArtifact(ctx, controller, manifest)
	case brokerTransportStart, brokerTransportRestart, brokerTransportStop, driversDockerUninstall, driversCliLogs:
		mode, err := managedServiceProvider(manifest, args)
		if err != nil {
			return managedServiceDriverError(item.Name, action, "Provider", err)
		}
		if managedServiceLifecycleAction(action) {
			release, err := acquireManagedLifecycleLocks(ctx, manifest)
			if err != nil {
				return managedServiceDriverError(item.Name, action, "Lifecycle", err)
			}
			defer release()
			if err := ensureManagedUpdateLifecycleAvailable(manifest.Name, action); err != nil {
				return managedServiceDriverError(item.Name, action, "Lifecycle", err)
			}
		}
		if manifest.Lifecycle.ExclusiveGroup != "" {
			if mode != resourcedeployment.ProviderManagedPrivate {
				return fmt.Errorf("exclusive resource groups require the managed-private provider")
			}
			if action == brokerTransportStart || action == brokerTransportRestart {
				if err := checkExclusiveResourceGroup(controller, manifest); err != nil {
					return managedServiceDriverError(item.Name, action, "ExclusiveGroup", err)
				}
				if err := pruneIdleExclusiveModelCaches(ctx, controller, manifest); err != nil {
					_, _ = fmt.Fprintf(stderr, "warning: inactive model-cache retention skipped: %s\n", err)
				}
			}
		}
		if manifest.Name == "whisper" && mode == resourcedeployment.ProviderManagedPrivate && (action == brokerTransportStart || action == brokerTransportRestart) {
			supervisor, _, supervisorErr := managedServiceSupervisorFor(manifest.Name)
			if supervisorErr != nil {
				return supervisorErr
			}
			if err := recoverWhisperOpenResidency(ctx, controller, manifest, supervisor); err != nil {
				return fmt.Errorf("reconcile interrupted Whisper residency before new admission: %w", err)
			}
			selected, launchCtx, err := controller.prepareWhisperWorker(ctx, manifest, supervisor, action)
			if err != nil {
				return err
			}
			manifest, ctx = selected, launchCtx
		}
		// Admission is serialized with stop/restart. A lease created while
		// queued outside this lock can be released by the preceding stop.
		run := func(ctx context.Context) error {
			if mode == resourcedeployment.ProviderManagedShared {
				if action == brokerTransportStart || action == brokerTransportRestart {
					if err := migrateLegacyDockerStorage(ctx, controller, manifest); err != nil {
						return err
					}
				}
				return d.runUserHosted(ctx, controller, item, manifest, action, stdout, args...)
			}
			if mode == resourcedeployment.ProviderManagedDiscovered && (action == brokerTransportStart || action == brokerTransportRestart) {
				return d.runDiscovered(ctx, controller, item, manifest, action, args)
			}
			if mode != resourcedeployment.ProviderManagedPrivate {
				return managedServiceDriverError(item.Name, action, "Provider", fmt.Errorf("%s provider does not grant local lifecycle authority; use the broker or provider-specific client", mode))
			}
			if action == brokerTransportStart || action == brokerTransportRestart {
				if err := migrateLegacyDockerStorage(ctx, controller, manifest); err != nil {
					return err
				}
			}
			return d.runPrivate(ctx, controller, item, manifest, action, stdout, args...)
		}
		var runErr error
		if mode == resourcedeployment.ProviderManagedPrivate {
			runErr = controller.withManagedServiceCapacity(ctx, manifest, action, run)
		} else {
			runErr = controller.withResourceCapacity(ctx, manifest.Name, action, run)
		}
		// Every start and restart, whichever provider ran it.
		if runErr == nil && (action == brokerTransportStart || action == brokerTransportRestart) {
			settleCutOffPasswordChange(ctx, controller, manifest, stderr)
		}
		if runErr == nil && mode == resourcedeployment.ProviderManagedPrivate && (action == brokerTransportStart || action == brokerTransportRestart || action == brokerTransportStop) {
			event := modelCacheEventStarted
			if action == brokerTransportStop {
				event = modelCacheEventStopped
			}
			if err := noteModelCaches(ctx, manifest, event); err != nil {
				_, _ = fmt.Fprintf(stderr, "warning: model-cache usage not recorded; cleanup remains protected: %s\n", err)
			}
		}
		if runErr == nil && mode == resourcedeployment.ProviderManagedPrivate && action == driversDockerUninstall {
			runErr = uninstallManagedServiceArtifact(ctx, controller, manifest)
		}
		return runErr
	default:
		return managedServiceDriverError(item.Name, action, "Driver", fmt.Errorf("action %q is not supported by driver %q", action, d.Name()))
	}
}

var managedSharedStoreForHost = defaultManagedSharedSecureStore
