package resources

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/tuning"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

// runUserHosted owns shared lifecycle mechanics while a resource registration
// owns its bootstrap protocol and management material.
func (d managedServiceDriver) runUserHosted(ctx context.Context, controller *Controller, item Resource, manifest ResourceManifest, action string, stdout io.Writer, args ...string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if manifest.Name == openRGBResourceName && (action == brokerTransportStart || action == brokerTransportRestart) {
		return ErrOpenRGBPreExecWitnessUnavailable
	}
	bootstrap, ok := managedSharedBootstrapperFor(manifest.Name)
	if !ok {
		return fmt.Errorf("user-hosted bootstrap adapter is not registered for %s", manifest.Name)
	}
	host, err := OpenUserResourceHost(managedSharedStoreForHost(), "local-user")
	if err != nil {
		return err
	}
	// The instance ID is stable across restart and belongs to the supervisor.
	supervisor, _, err := managedServiceSupervisorFor(manifest.Name)
	if err != nil {
		return err
	}
	state, _, err := supervisor.Status()
	if err != nil {
		return err
	}
	instanceID := state.InstanceID
	if instanceID == "" {
		instanceID = manifest.Name + "-user-host"
	}
	if err := host.SecureStorageReady(instanceID); err != nil {
		return fmt.Errorf("user-hosted %s requires operating-system secure storage: %w", manifest.Name, err)
	}
	// Vault and other resource-native shared bootstrappers must run after the
	// verified process is reachable but before generic health claims success.
	// Calling runPrivate here would reject an intentionally uninitialized Vault
	// before its secure bootstrapper can initialize it.
	switch action {
	case brokerTransportStart:
		if err := gateAcceleratorReadiness(ctx, manifest, os.Stderr); err != nil {
			return err
		}
		if err := d.startPrivate(ctx, controller, manifest, supervisor); err != nil {
			return err
		}
	case brokerTransportRestart:
		// Acquire and verify replacement bytes before interrupting the
		// serving instance. A network or checksum failure must preserve it.
		if err := ensureManagedRestartArtifacts(ctx, controller, manifest); err != nil {
			return fmt.Errorf("prepare managed-service restart: %w", err)
		}
		releaseConnector, err := prepareCloudflareConnectorRestart(ctx, manifest)
		if err != nil {
			return err
		}
		defer releaseConnector()
		stopCtx, cancel := managedServiceStopContext(ctx, manifest)
		err = stopManagedService(stopCtx, manifest, supervisor)
		cancel()
		if err != nil {
			return err
		}
		if err := d.startPrivateWithConnectorLock(ctx, controller, manifest, supervisor, true); err != nil {
			return err
		}
		releaseConnector()
	case brokerTransportStop, driversDockerUninstall, driversCliLogs:
		return d.runPrivate(ctx, controller, item, manifest, action, stdout, args...)
	default:
		return fmt.Errorf("unsupported shared managed-service action %q", action)
	}
	state, running, err := supervisor.Status()
	if err != nil || !running {
		return fmt.Errorf("verify user-hosted %s ownership: %w", manifest.Name, err)
	}
	endpoint, err := managedServiceLoopbackEndpoint(manifest)
	if err != nil {
		return err
	}
	attestation, err := supervisor.Attest(endpoint, "broker-owner:"+host.OwnerScope)
	if err != nil {
		return err
	}
	if err := bootstrap(ctx, host, ManagedInstance{ID: state.InstanceID, Resource: manifest.Name, Provider: resourcedeployment.ProviderManagedShared, OwnerScope: host.OwnerScope, CapabilityVersion: manifest.ManagedService.Artifact.Version, Endpoint: endpoint, Attestation: attestation}, "control-plane"); err != nil {
		return err
	}
	if err := waitForManagedServiceHealth(ctx, controller, manifest); err != nil {
		return err
	}
	return verifyManagedServiceRunning(supervisor)
}

func managedServiceLoopbackEndpoint(manifest ResourceManifest) (string, error) {
	for _, preferred := range []string{"http", "api"} {
		for _, port := range manifest.Ports {
			if port.Name == preferred && port.Host > 0 {
				return fmt.Sprintf("http://127.0.0.1:%d", port.Host), nil
			}
		}
	}
	for _, port := range manifest.Ports {
		if port.Host > 0 {
			return fmt.Sprintf("http://127.0.0.1:%d", port.Host), nil
		}
	}
	return "", fmt.Errorf("managed-service %s has no loopback HTTP port", manifest.Name)
}

func (d managedServiceDriver) statusAttachOnly(ctx context.Context, item Resource, manifest ResourceManifest, args []string, stdout io.Writer) error {
	endpoint, err := managedServiceEndpointArg(args)
	if err != nil {
		return managedServiceDriverError(item.Name, "status", "Provider", err)
	}
	base, err := url.Parse(endpoint)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return managedServiceDriverError(item.Name, "status", "Provider", fmt.Errorf("attach-only endpoint must be an HTTP(S) URL without credentials, query, or fragment"))
	}
	path := manifest.ManagedService.AttachHealthPath
	requestURL := base.ResolveReference(&url.URL{Path: path}).String()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: tuning.ControlPlaneClientTimeout()}
	response, err := client.Do(request)
	if err != nil {
		return managedServiceDriverError(item.Name, "status", "Provider", fmt.Errorf("attach-only endpoint health request failed: %w", err))
	}
	defer response.Body.Close()
	expected := []int(nil)
	for _, check := range manifest.HealthChecks {
		if check.Type == "http" {
			expected = check.ExpectedStatus
			break
		}
	}
	if len(expected) == 0 && response.StatusCode >= 200 && response.StatusCode < 300 {
		_, err := fmt.Fprintf(stdout, "%s: attach-only endpoint healthy\n", item.Name)
		return err
	}
	for _, status := range expected {
		if response.StatusCode == status {
			_, err := fmt.Fprintf(stdout, "%s: attach-only endpoint healthy\n", item.Name)
			return err
		}
	}
	return managedServiceDriverError(item.Name, "status", "Provider", fmt.Errorf("attach-only endpoint returned unexpected HTTP status %d", response.StatusCode))
}

func managedServiceEndpointArg(args []string) (string, error) {
	for index, arg := range args {
		if arg == "--endpoint" {
			if index+1 < len(args) && strings.TrimSpace(args[index+1]) != "" {
				return strings.TrimSpace(args[index+1]), nil
			}
			break
		}
		if value, ok := strings.CutPrefix(arg, "--endpoint="); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value), nil
		}
	}
	return "", fmt.Errorf("attach-only provider requires --endpoint <url>")
}

func (d managedServiceDriver) runPrivate(ctx context.Context, controller *Controller, item Resource, manifest ResourceManifest, action string, stdout io.Writer, args ...string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if manifest.Name == openRGBResourceName && (action == brokerTransportStart || action == brokerTransportRestart) {
		return ErrOpenRGBPreExecWitnessUnavailable
	}
	supervisor, _, err := managedServiceSupervisorFor(manifest.Name)
	if err != nil {
		return err
	}
	switch action {
	case brokerTransportStart:
		if err := d.startPrivate(ctx, controller, manifest, supervisor); err != nil {
			return err
		}
		if err := d.bootstrapPrivate(ctx, manifest, supervisor); err != nil {
			return err
		}
		// Companions are part of the resource's readiness contract. Start them
		// before the health wait so a companion that supplies capacity liveness
		// can create/heartbeat the resource claim while the managed service is
		// coming up. Waiting first deadlocks resources whose status is unhealthy
		// while their required companion is down.
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := prepareWhisperInferenceOwner(manifest, supervisor); err != nil {
			return err
		}
		startManagedServiceCompanions(manifest, manifest.Orchestration.RecoveryAttempts, os.Stderr, managedServiceParentPID(supervisor), false)
		if err := waitForManagedServiceHealth(ctx, controller, manifest); err != nil {
			return err
		}
		if err := verifyManagedServiceRunning(supervisor); err != nil {
			return err
		}
		if err := verifyStartedPlacement(ctx, controller, manifest, os.Stderr); err != nil {
			return err
		}
		if err := publishWhisperInferenceOwner(ctx, controller, manifest, supervisor); err != nil {
			return err
		}
		if err := bindManagedResident(ctx, manifest, supervisor); err != nil {
			return err
		}
		if hasStableActivityEdge(manifest.Name) {
			if err := controlResourceActivityEdge(ctx, manifest.Name, "reconcile"); err != nil {
				return fmt.Errorf("reconcile %s activity edge after verified start: %w", manifest.Name, err)
			}
			if err := controlResourceActivityEdge(ctx, manifest.Name, "resume"); err != nil {
				return fmt.Errorf("resume %s activity edge after verified start: %w", manifest.Name, err)
			}
		}
		if err := recordQualificationObservation(controller.Root, manifest.Name); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "warning: record portability qualification for %q: %s\n", manifest.Name, err)
		}
		return nil
	case brokerTransportRestart:
		if err := gateAcceleratorReadiness(ctx, manifest, os.Stderr); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := ensureManagedRestartArtifacts(ctx, controller, manifest); err != nil {
			return fmt.Errorf("prepare managed-service restart: %w", err)
		}
		releaseConnector, err := prepareCloudflareConnectorRestart(ctx, manifest)
		if err != nil {
			return err
		}
		defer releaseConnector()
		stableActivityEdge := hasStableActivityEdge(manifest.Name)
		var whisperTransition *whisperResidencyTransition
		if stableActivityEdge {
			if err := drainActivityEdgeForRestart(ctx, manifest, managedServiceParentPID(supervisor)); err != nil {
				return fmt.Errorf("drain %s activity edge before placement restart: %w", manifest.Name, err)
			}
			if manifest.Name == "whisper" {
				whisperTransition, err = prepareWhisperCPUPlacement(ctx, controller, manifest, supervisor)
				if err != nil {
					return errors.Join(fmt.Errorf("begin durable Whisper CPU placement transition: %w", err), controlWhisperActivityEdge(ctx, "resume"))
				}
			}
		} else {
			stopCompanions(manifest.Name, manifest.Companions, os.Stderr)
		}
		stopCtx, cancel := managedServiceStopContext(ctx, manifest)
		err = stopManagedService(stopCtx, manifest, supervisor)
		cancel()
		if err != nil {
			return err
		}
		if err := d.startPrivateWithConnectorLock(ctx, controller, manifest, supervisor, true); err != nil {
			return err
		}
		releaseConnector()
		if err := d.bootstrapPrivate(ctx, manifest, supervisor); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := prepareWhisperInferenceOwner(manifest, supervisor); err != nil {
			return err
		}
		startManagedServiceCompanions(manifest, manifest.Orchestration.RecoveryAttempts, os.Stderr, managedServiceParentPID(supervisor), true)
		if err := waitForManagedServiceHealth(ctx, controller, manifest); err != nil {
			return err
		}
		if err := verifyManagedServiceRunning(supervisor); err != nil {
			return err
		}
		if err := verifyStartedPlacement(ctx, controller, manifest, os.Stderr); err != nil {
			return err
		}
		if err := publishWhisperInferenceOwner(ctx, controller, manifest, supervisor); err != nil {
			return err
		}
		if err := recordQualificationObservation(controller.Root, manifest.Name); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "warning: record portability qualification for %q: %s\n", manifest.Name, err)
		}
		if whisperTransition != nil {
			if err := whisperTransition.completeCPU(ctx, controller, manifest, supervisor); err != nil {
				return fmt.Errorf("complete durable Whisper CPU placement transition: %w", err)
			}
		}
		if err := bindManagedResident(ctx, manifest, supervisor); err != nil {
			return err
		}
		if stableActivityEdge {
			if err := controlResourceActivityEdge(ctx, manifest.Name, "reconcile"); err != nil {
				return fmt.Errorf("reconcile %s activity edge after verified restart: %w", manifest.Name, err)
			}
			if err := controlResourceActivityEdge(ctx, manifest.Name, "resume"); err != nil {
				return fmt.Errorf("resume %s activity edge after verified restart: %w", manifest.Name, err)
			}
		}
		return nil
	case brokerTransportStop, "uninstall":
		if err := ctx.Err(); err != nil {
			return err
		}
		if manifest.Name == "whisper" && strings.TrimSpace(os.Getenv("VROOLI_CAPACITY_UNLOAD")) == "1" {
			if len(args) != 0 {
				return fmt.Errorf("capacity-driven Whisper unload accepts no launch or process overrides")
			}
			return stopWhisperForCapacityUnload(ctx, controller, manifest, supervisor)
		}
		if manifest.Name == "reranker" && action == brokerTransportStop && hasManagedResident(manifest) && os.Getenv("VROOLI_CAPACITY_UNLOAD") == "1" {
			if len(args) != 0 {
				return fmt.Errorf("capacity-driven reranker unload accepts no process overrides")
			}
			return unloadManagedResident(ctx, manifest, supervisor)
		}
		if hasStableActivityEdge(manifest.Name) {
			if err := drainActivityEdgeForRestart(ctx, manifest, managedServiceParentPID(supervisor)); err != nil {
				return fmt.Errorf("drain %s activity edge before stop: %w", manifest.Name, err)
			}
		}
		stopCompanions(manifest.Name, manifest.Companions, os.Stderr)
		stopCtx, cancel := managedServiceStopContext(ctx, manifest)
		defer cancel()
		return capacity.ReleaseResourceAdmissionAfterStop(stopCtx, capacity.AdmitOptions{Root: controller.Root, ResourceName: manifest.Name, Log: os.Stderr}, func() error { return stopManagedService(stopCtx, manifest, supervisor) })
	case "logs":
		return supervisor.LogsTail(stdout, managedServiceLogTailLines(args))
	default:
		return fmt.Errorf("unsupported private managed-service action %q", action)
	}
}

func managedServiceLogTailLines(args []string) int {
	for index, arg := range args {
		if arg == "--tail" && index+1 < len(args) {
			if lines, err := strconv.Atoi(args[index+1]); err == nil {
				return lines
			}
		}
		if value, ok := strings.CutPrefix(arg, "--tail="); ok {
			if lines, err := strconv.Atoi(value); err == nil {
				return lines
			}
		}
	}
	return 200
}

func (d managedServiceDriver) bootstrapPrivate(ctx context.Context, manifest ResourceManifest, supervisor *ManagedServiceSupervisor) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	bootstrap, ok := managedPrivateBootstrapperFor(manifest.Name)
	if !ok {
		return nil
	}
	state, running, err := supervisor.Status()
	if err != nil {
		return fmt.Errorf("verify private %s ownership before bootstrap: %w", manifest.Name, err)
	}
	if !running {
		return fmt.Errorf("verify private %s ownership before bootstrap: service is not running", manifest.Name)
	}
	endpoint, err := managedServiceLoopbackEndpoint(manifest)
	if err != nil {
		return err
	}
	return bootstrap(ctx, state, endpoint)
}

func managedServiceParentPID(supervisor *ManagedServiceSupervisor) int {
	if supervisor == nil {
		return 0
	}
	state, running, err := supervisor.Status()
	if err != nil || !running {
		return 0
	}
	return state.PID
}

func (d managedServiceDriver) startPrivate(ctx context.Context, controller *Controller, manifest ResourceManifest, supervisor *ManagedServiceSupervisor) error {
	return d.startPrivateWithConnectorLock(ctx, controller, manifest, supervisor, false)
}

func (d managedServiceDriver) startPrivateWithConnectorLock(ctx context.Context, controller *Controller, manifest ResourceManifest, supervisor *ManagedServiceSupervisor, connectorLockHeld bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if manifest.Name == openRGBResourceName {
		return ErrOpenRGBPreExecWitnessUnavailable
	}
	// Reconcile ownership before any port preflight. A live owner is idempotent
	// unless its recorded launch predates a newly declared private activity
	// network; that narrower legacy case is migrated through the owner lifecycle
	// below instead of being reused with an incompatible management boundary.
	if state, running, err := supervisor.Status(); err != nil {
		return fmt.Errorf("reconcile managed-service ownership before start: %w", err)
	} else if running {
		if manifest.ActivityNetwork == nil || runtime.GOOS != "linux" {
			return nil
		}
		launchKind, inspectErr := managedServiceActivityNetworkLaunch(ctx, controller, manifest, state)
		if inspectErr != nil {
			return fmt.Errorf("inspect %s activity-network owner before start: %w", manifest.Name, inspectErr)
		}
		if launchKind == activityNetworkLaunchRootlessKit {
			return nil
		}
		if launchKind != activityNetworkLaunchLegacyDirect {
			return fmt.Errorf("%s live owner has an unsupported activity-network launch contract", manifest.Name)
		}
		if err := verifyManagedServiceDataGroupAvailability(ctx, manifest); err != nil {
			return err
		}
		if err := ensureManagedServiceArtifact(ctx, controller, manifest); err != nil {
			return fmt.Errorf("prepare RootlessKit replacement before legacy migration: %w", err)
		}
		if err := migrateLegacyActivityNetworkOwner(ctx, controller, manifest, supervisor, state); err != nil {
			return err
		}
	}
	if err := verifyManagedServiceDataGroupAvailability(ctx, manifest); err != nil {
		return err
	}
	if err := ensureManagedServiceArtifact(ctx, controller, manifest); err != nil {
		return err
	}
	if err := ensureManagedServicePortsAvailable(manifest); err != nil {
		return err
	}
	path, err := managedServiceArtifactPath(controller, manifest)
	if err != nil {
		return err
	}
	if err := d.startPrivateAtWithConnectorLock(ctx, controller, manifest, supervisor, path, connectorLockHeld); err != nil {
		return err
	}
	retainManagedServiceArtifactsAfterActivation(ctx, controller, manifest, supervisor)
	return nil
}
