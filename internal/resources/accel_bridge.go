package resources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/accel"
	"github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/gpuaccess"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/resources/activitynetwork"
	resourcecontrol "github.com/vrooli/vrooli/internal/resources/control"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	valuehelpers "github.com/vrooli/vrooli/internal/values"
)

const (
	accelBridgeManagedService = "managed-service"
)

const (
	accelBridgeExternalCli = "external-cli"
	accelBridgeNativeCli   = "native-cli"
	accelBridgeNoWorkload  = "no workload is resident, so placement cannot be read yet"
)

// This file is the only place internal/resources and internal/accel meet.
// internal/accel owns the decision, the retry loop and the operator message;
// this bridge supplies the three things only the resource layer can know: what
// the manifest declared, where the resource is running, and how to reach a
// container.

// accelSpecFor projects a manifest's accelerator declaration into the shape
// internal/accel decides on. ok is false when the resource declares no
// accelerator at all.
func accelSpecFor(manifest ResourceManifest) (accel.Spec, bool) {
	declaration := manifest.EffectiveAcceleration()
	if declaration == nil {
		return accel.Spec{}, false
	}
	backends, err := accel.ParseBackends(declaration.Backends)
	if err != nil || len(backends) == 0 {
		return accel.Spec{}, false
	}
	spec := accel.Spec{Resource: manifest.Name, Backends: backends, Require: declaration.EffectiveRequire()}
	if !spec.Accelerated() {
		return spec, false
	}
	return spec, true
}

// accelContainerProbe adapts internal/gpuaccess, which owns the docker exec,
// into the seam internal/accel accepts. This is what keeps os/exec out of
// internal/accel.
func accelContainerProbe(ctx context.Context, container string, backend accel.Backend) (accel.AccessState, string) {
	state, reason := gpuaccess.VerifyWithExec(ctx, container, string(backend), verifyContainerGPUExec)
	switch state {
	case gpuaccess.OK:
		return accel.AccessOK, reason
	case gpuaccess.Revoked:
		return accel.AccessRevoked, reason
	}
	return accel.AccessUnknown, reason
}

// accelFactSource is the injectable seam over live host accelerator sensing.
// Every accelerator read in this package goes through it, so a unit run never
// depends on whether the machine running the tests happens to have a device.
var accelFactSource accel.FactSource = accel.HostFactSource{}

// accelVerifier is the production verifier: real host facts, a real container
// probe, and the retry cadence the drivers used to implement twice.
func accelVerifier() accel.Verifier {
	return accel.Verifier{
		Facts:     accel.StaticFactSource{},
		Container: accelContainerProbe,
		Sleep:     gpuVerificationSleep,
	}
}

// accelVerifierWithFacts is accelVerifier reading live host facts. Collecting
// the snapshot is the expensive part, so callers that already hold one pass it
// instead.
func accelVerifierWithFacts() accel.Verifier {
	verifier := accelVerifier()
	verifier.Facts = accelFactSource
	return verifier
}

// resourceArtifactPrefix is the directory a resource's own executables live
// under. internal/accel uses it to attribute a compute process to a resource
// when the device-holding pid is a child of the supervised one.
func resourceArtifactPrefix(manifest ResourceManifest) string {
	home, err := config.HomeDir()
	if err != nil {
		return ""
	}
	root, err := managedServiceArtifactStoreRoot(home)
	if err != nil {
		return ""
	}
	return filepath.Join(root, manifest.Name)
}

// placementTargetFor resolves what to inspect for a running resource. It
// returns ok=false when the resource is not running, because an absent process
// has no placement to read.
func placementTargetFor(ctx context.Context, controller *Controller, manifest ResourceManifest) (accel.PlacementTarget, bool, error) {
	switch manifest.Driver {
	case accelBridgeManagedService, accelBridgeNativeCli:
		process := accel.HostProcess{
			Name:             manifest.Name,
			ExecutablePrefix: resourceArtifactPrefix(manifest),
			NoWorkloadReason: noWorkloadReasonFor(manifest),
		}
		supervisor, _, err := managedServiceSupervisorFor(manifest.Name)
		if err == nil {
			if state, running, statusErr := supervisor.Status(); statusErr == nil && running {
				process.PID = state.PID
				process.Serving = true
				if isActivityNetworkResource(manifest.Name) {
					executable, err := platform.ProcessExecutablePath(state.PID)
					if err != nil {
						return nil, false, fmt.Errorf("inspect %s placement process: %w", manifest.Name, err)
					}
					if filepath.Base(strings.TrimSuffix(executable, " (deleted)")) == "rootlesskit" {
						artifact, err := managedServiceArtifactForLaunch(ctx, controller, manifest, state.ArtifactPath)
						if err != nil {
							return nil, false, err
						}
						launch, err := artifact.LaunchPath(state.ArtifactPath)
						if err != nil {
							return nil, false, err
						}
						stateDir := filepath.Join(os.TempDir(), "vra-"+manifest.Name)
						if _, err := activityNetworkOwnerChildPID(manifest.Name, stateDir, state.PID); err != nil {
							return nil, false, err
						}
						process.PID, err = activitynetwork.ResolveChildPID(stateDir, launch, 4)
						if err != nil {
							return nil, false, fmt.Errorf("resolve %s worker for placement: %w", manifest.Name, err)
						}
					}
				}
			}
		}
		if process.Serving && manifest.Acceleration != nil && manifest.Acceleration.IdleProbe != "" {
			absent, err := probeWorkloadIdle(ctx, manifest.Acceleration.IdleProbe)
			if err != nil {
				return nil, false, err
			}
			process.WorkloadAbsent = absent
		}
		return process, true, nil
	}
	return nil, false, nil
}

// probeWorkloadIdle accepts only explicit bounded JSON evidence. Missing fields,
// redirects, and unavailable probes produce unknown placement, never invented CPU.
//
// Two explicit shapes are accepted:
//   - {"workload_active": bool} — a purpose-built idle probe.
//   - {"models": [...]} — Ollaya/Ollama's resident-model list, where an empty
//     list is the explicit "no workload loaded" answer. A lazy-loading daemon
//     with no resident model has no device placement to observe, so reporting
//     it as CPU drift would be a false negative that restarts a healthy service.
func probeWorkloadIdle(parent context.Context, endpoint string) (bool, error) {
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return false, err
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return fmt.Errorf("idle probe redirects refused") }}
	response, err := client.Do(request)
	if err != nil {
		return false, fmt.Errorf("workload idle probe unavailable: %w", err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 65537))
	if err != nil {
		return false, err
	}
	var status struct {
		Active *bool              `json:"workload_active"`
		Models *[]json.RawMessage `json:"models"`
	}
	if response.StatusCode != http.StatusOK || len(raw) > 65536 || json.Unmarshal(raw, &status) != nil {
		return false, fmt.Errorf("workload idle probe requires a bounded 200 JSON body")
	}
	if status.Active != nil {
		return !*status.Active, nil
	}
	if status.Models != nil {
		return len(*status.Models) == 0, nil
	}
	return false, fmt.Errorf("workload idle probe requires workload_active boolean or a models array in bounded 200 JSON")
}

func noWorkloadReasonFor(manifest ResourceManifest) string {
	return accelBridgeNoWorkload
}

// verifyStartedPlacement is the single post-start placement check for every
// driver: container, compose service, and host process alike. Finding the thing
// to inspect differs per driver; the decision, the retry, the typed error and
// the operator message do not.
//
// A revoked device is a typed error with a repair command. Anything else
// unverifiable is a warning: the resource is serving, and refusing to start it
// because the control plane could not read a device would be worse than saying
// so.
func verifyStartedPlacement(ctx context.Context, controller *Controller, manifest ResourceManifest, warning io.Writer) error {
	placement, err := observePlacement(ctx, controller, manifest)
	if err != nil {
		var revoked *accel.AccessRevokedError
		if errors.As(err, &revoked) {
			return &Error{
				Code:      "gpu_access_revoked",
				Resource:  manifest.Name,
				Operation: "start",
				Category:  "GPU",
				Err:       revoked,
			}
		}
		return err
	}
	if placement == nil || placement.State == accel.StateOK {
		return nil
	}
	if warning == nil {
		return nil
	}
	if placement.State == accel.StateDrift {
		// The resource is serving, on a backend below the one it declared. That
		// is a state to report, not a reason to refuse the start.
		_, _ = fmt.Fprintf(warning, "warning: resource %q declared %s but is running on %s: %s\n", manifest.Name, placement.Declared, placement.Observed, placement.Reason)
		return nil
	}
	_, _ = fmt.Fprintf(warning, "warning: GPU access for resource %q is unknown: %s; resource started, but it is not verified\n", manifest.Name, placement.Reason)
	return nil
}

// observePlacement reads the backend a running resource is on. A nil placement
// with a nil error means the resource declares no accelerator, so there is
// nothing to verify.
func observePlacement(ctx context.Context, controller *Controller, manifest ResourceManifest) (*accel.Placement, error) {
	spec, ok := accelSpecFor(manifest)
	if !ok {
		return nil, nil
	}
	operatorCPU := false
	if hasManagedCPUPlacement(manifest) {
		// A durable operator choice sets the intended mode. An automatic
		// fallback or emergency environment override still reports drift.
		operatorCPU = gpuOverride() == "auto" && controller.managedServiceAccelPreference(ctx) == operatorstate.AccelPreferenceForceCPU
		supervisor, _, err := managedServiceSupervisorFor(manifest.Name)
		if err == nil {
			state, running, err := supervisor.Status()
			if err == nil && running && managedCPUInvocationObserved(manifest, state) {
				placement := &accel.Placement{
					Declared: spec.Backends[0], Observed: accel.BackendCPU, State: accel.StateDrift,
					ObservedAt: time.Now().UTC(), Reason: "exact supervised process matches the declared CPU launch configuration",
				}
				if operatorCPU {
					placement.Declared, placement.State = accel.BackendCPU, accel.StateOK
					placement.Reason = "exact supervised process matches the operator-selected CPU launch configuration"
				}
				return placement, nil
			}
		}
	}

	verifier := accelVerifierWithFacts()
	snapshot, err := accel.SnapshotForPlacement(ctx, verifier.Facts)
	if err != nil {
		return nil, fmt.Errorf("verify accelerator placement for %s: %w", manifest.Name, err)
	}
	verifier.Facts = accel.StaticFactSource{Inventory: snapshot}

	readiness, err := accel.ReadinessFromSnapshot(snapshot, spec)
	if err != nil {
		return nil, err
	}
	readiness, overrideReason := applyGPUOverride(readiness, spec)
	target, resolved, err := placementTargetFor(ctx, controller, manifest)
	if err != nil {
		return nil, err
	}
	if !resolved {
		return nil, nil
	}

	placement, err := verifier.VerifyPlacement(ctx, manifest.Name, target, readiness.Selected)
	if err != nil {
		return nil, err
	}
	// The resource may be on the backend it was *given* while still below the
	// backend it *declared*. Report the declared backend so the operator sees
	// the whole story rather than a locally consistent one.
	placement.Declared = readiness.Declared
	if readiness.Drift {
		// The selection decision already proves this run is below the declared
		// backend, whether or not physical placement could be observed. A CPU
		// run has no device to probe, so letting that unknown state win would
		// hide a deliberate override or an unreachable accelerator as "unknown".
		if placement.State != accel.StateDrift {
			placement.State = accel.StateDrift
			if placement.Observed == "" {
				placement.Observed = readiness.Selected
			}
		}
		reason := overrideReason
		if reason == "" {
			reason = fmt.Sprintf("declared %s is not reachable on this host", readiness.Declared)
		}
		placement.Reason = strings.Trim(strings.TrimSpace(placement.Reason+"; "+reason), "; ")
	}
	if operatorCPU && placement.Observed != "" && placement.Observed != accel.BackendCPU {
		placement.Declared, placement.State = accel.BackendCPU, accel.StateDrift
		placement.Reason = "operator selected CPU but the supervised process is on " + string(placement.Observed)
	}
	return &placement, nil
}

// applyGPUOverride folds the VROOLI_GPU escape hatch into the selected backend.
//
// The override changes which backend a resource is *given*, never whether the
// result is *reported*. Running below the declared backend stays visible even
// when an operator asked for it, because a status surface that hides a
// deliberate downgrade is indistinguishable from one that hides an accidental
// one. The reason names the override so the operator can see it is their own
// doing.
func applyGPUOverride(readiness accel.ReadinessResult, spec accel.Spec) (accel.ReadinessResult, string) {
	switch gpuOverride() {
	case "off":
		if readiness.Selected == accel.BackendCPU {
			return readiness, ""
		}
		readiness.Selected = accel.BackendCPU
		readiness.Drift = readiness.Declared != accel.BackendCPU
		return readiness, gpuOverrideEnvVar + "=off selected the cpu backend"
	case "on":
		if len(spec.Backends) == 0 || readiness.Selected == spec.Backends[0] {
			return readiness, ""
		}
		readiness.Selected = spec.Backends[0]
		readiness.Drift = false
		return readiness, gpuOverrideEnvVar + "=on forced the declared backend regardless of the host probe"
	}
	return readiness, ""
}

// managedServiceBackendEnvironment applies the selected backend's declared
// process configuration after generic environment/config files. Selecting CPU
// must actually constrain an auto-detecting daemon, not just change its ledger.
//
// The selected backend is authoritative for every key it declares, so a stale
// value inherited from the caller or a previous run on another backend cannot
// survive a restart. This is why a resource whose device is chosen by a
// resource-specific variable must declare that variable on each backend: Ollaya
// declares OLLAYA_DEVICE=cuda on cuda and OLLAYA_DEVICE=cpu on cpu, so switching
// back to the accelerator replaces the degraded value instead of inheriting it.
func managedServiceBackendEnvironment(ctx context.Context, manifest ResourceManifest, env []string) ([]string, error) {
	config, ok, err := managedServiceBackendConfig(ctx, manifest)
	if err != nil || !ok {
		return env, err
	}
	for key, value := range config.Env {
		env = valuehelpers.SetEnv(env, key, value)
	}
	return env, nil
}

func managedServiceBackendArguments(ctx context.Context, manifest ResourceManifest) ([]string, error) {
	config, ok, err := managedServiceBackendConfig(ctx, manifest)
	if err != nil || !ok {
		return nil, err
	}
	return append([]string(nil), config.Arguments...), nil
}

func managedServiceBackendConfig(ctx context.Context, manifest ResourceManifest) (manifestpkg.BackendConfig, bool, error) {
	declaration := manifest.EffectiveAcceleration()
	if declaration == nil || len(declaration.Backends) == 0 {
		return manifestpkg.BackendConfig{}, false, nil
	}
	hasConfiguration := false
	for _, backend := range declaration.Backends {
		if config, ok := declaration.Config(backend); ok && (len(config.Env) > 0 || len(config.Arguments) > 0) {
			hasConfiguration = true
			break
		}
	}
	if !hasConfiguration {
		return manifestpkg.BackendConfig{}, false, nil
	}
	selected, ok, err := managedServiceSelectedBackend(ctx, manifest)
	if err != nil || !ok {
		return manifestpkg.BackendConfig{}, false, err
	}
	config, ok := declaration.Config(string(selected))
	if !ok {
		return manifestpkg.BackendConfig{}, false, fmt.Errorf("resource %q has no configuration for selected backend %s", manifest.Name, selected)
	}
	return config, true, nil
}

// managedServiceSelectedBackend resolves the backend a managed service will run
// on. It is the single selection rule shared by the process environment and the
// declared arguments, so both cannot disagree about the device.
func managedServiceSelectedBackend(ctx context.Context, manifest ResourceManifest) (accel.Backend, bool, error) {
	if selection, ok := ctx.Value(managedServiceBackendKey{}).(managedServiceBackend); ok && selection.resource == manifest.Name {
		return selection.backend, true, nil
	}
	declaration := manifest.EffectiveAcceleration()
	if declaration == nil || len(declaration.Backends) == 0 {
		return "", false, nil
	}
	backends, err := accel.ParseBackends(declaration.Backends)
	if err != nil {
		return "", false, err
	}
	selected := backends[0]
	switch gpuOverride() {
	case "off":
		selected = accel.BackendCPU
	case "on":
	default:
		// Single-backend declarations need no host probe to choose their env.
		if len(backends) > 1 {
			readiness, err := accel.Readiness(ctx, accelFactSource, accel.Spec{Resource: manifest.Name, Backends: backends, Require: declaration.EffectiveRequire()})
			if err != nil {
				return "", false, fmt.Errorf("select managed-service backend configuration: %w", err)
			}
			selected = readiness.Selected
		}
	}
	return selected, true, nil
}

// applyHealthToStatus is the single place a health verdict becomes a status
// object, so every driver reports mode drift the same way. Without it each
// driver would decide independently what a healthy resource means, so this bridge
// serving from the wrong device.
func applyHealthToStatus(status Status, health HealthResult) Status {
	healthy := health.Healthy
	serving := health.Serving
	status.Healthy = &healthy
	status.Serving = &serving
	status.DeclaredMode = health.DeclaredMode
	status.ObservedMode = health.ObservedMode
	status.ModeReason = health.ModeReason
	status.ModeDrift = health.ModeDrift
	if strings.TrimSpace(health.Message) != "" {
		status.Message = health.Message
	}
	switch {
	case health.PlacementUndetermined && healthy:
		status.StatusCode = resourcecontrol.StatusCodePlacementUndetermined
		status.Health = scenarioruntime.HealthStatusHealthy
		if status.Message == "" {
			status.Message = "healthy; placement undetermined: " + health.ModeReason
		}
	case health.ModeDrift:
		// Serving on a backend below the declared one. running stays true,
		// serving stays true, healthy is false: a consumer that restarts on
		// healthy:false alone would loop against a working resource.
		status.StatusCode = resourcecontrol.StatusCodeModeDrift
		status.Health = "degraded"
	case healthy:
		status.Health = scenarioruntime.HealthStatusHealthy
	default:
		status.Health = scenarioruntime.HealthStatusUnhealthy
	}
	return status
}

// AccelerationExplanation is the operator-facing answer to "why is this
// resource on this backend": what it declared, what the host can reach, what
// the resolver picked, and where the process actually landed — with a
// remediation command on every failing row.
type AccelerationExplanation struct {
	Resource string `json:"resource"`
	// Declared is the resource's ordered backend preference. Empty means the
	// resource declares no accelerator.
	Declared []string `json:"declared_backends,omitempty"`
	// Require is required, preferred or none.
	Require string `json:"require,omitempty"`
	// HostBackends is what the host reports it can reach.
	HostBackends []string `json:"host_backends"`
	// Facts are the accelerator facts that drove selection.
	Facts map[string]string `json:"facts"`
	// Considered is the host's verdict on each declared backend.
	Considered []accel.BackendVerdict `json:"considered,omitempty"`
	// Selected is the backend the resource will be given.
	Selected string `json:"selected,omitempty"`
	// Placement is where the running process actually landed. Nil when the
	// resource is not running or declares no accelerator.
	Placement *accel.Placement `json:"placement,omitempty"`
	// Remediation is the command that repairs the host when the declared
	// backend is unreachable. Empty when nothing needs repair.
	Remediation string `json:"remediation,omitempty"`
	// Claim is the capacity reservation the resource declares, if any.
	Claim *capacity.ResourceClaimSpec `json:"claim,omitempty"`
}
