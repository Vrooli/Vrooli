package resources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/vrooli/vrooli/internal/lightingruntime"
	"github.com/vrooli/vrooli/internal/network"
	resourcehealth "github.com/vrooli/vrooli/internal/resources/runtime/health"
)

func (a *OpenRGBHeadless) observeReady(ctx context.Context, launch openRGBHeadlessLaunch, readiness openRGBReadiness, state ManagedServiceState) (lightingruntime.Backend, error) {
	artifact := launch.policy.Artifact
	if state.PID <= 0 || state.Incarnation == "" || state.InstanceID == "" || state.OwnershipTokenHash == "" || state.ArtifactVersion != artifact.Version || state.ArtifactSHA256 != artifact.SHA256 {
		return lightingruntime.Backend{}, errors.New("running OpenRGB process does not match the selected staged identity")
	}
	if state.ArtifactPath != artifact.Path && state.InitialLaunch == nil && state.UpdateLaunch == nil {
		if err := verifyManagedServiceRunningArtifact(ctx, state); err != nil {
			return lightingruntime.Backend{}, fmt.Errorf("verify retained OpenRGB serving artifact: %w", err)
		}
	}
	listenerPID := state.PID
	if runtime.GOOS == "windows" && (state.InitialLaunch != nil || state.UpdateLaunch != nil) {
		var e error
		listenerPID, e = a.controller.openRGBServingListenerPID(ctx, state)
		if e != nil {
			return lightingruntime.Backend{}, e
		}
	}
	if err := readiness.listener(launch.endpoint, listenerPID); err != nil {
		return lightingruntime.Backend{}, err
	}
	policy := launch.policy
	policy.Artifact.Path, policy.PID, policy.Incarnation = state.ArtifactPath, state.PID, state.Incarnation
	if err := a.verify(ctx, policy); err != nil {
		return lightingruntime.Backend{}, fmt.Errorf("verify live OpenRGB device policy %q: %w", policy.PolicyID, err)
	}
	if err := readiness.protocol(ctx, launch.ready); err != nil {
		return lightingruntime.Backend{}, err
	}
	if err := readiness.listener(launch.endpoint, listenerPID); err != nil {
		return lightingruntime.Backend{}, err
	}
	after, running, err := readiness.status()
	if err != nil {
		return lightingruntime.Backend{}, err
	}
	if !running || after.PID != state.PID || after.Incarnation != state.Incarnation || after.InstanceID != state.InstanceID || after.OwnershipTokenHash != state.OwnershipTokenHash ||
		after.ArtifactPath != state.ArtifactPath || after.ArtifactVersion != state.ArtifactVersion || after.ArtifactSHA256 != state.ArtifactSHA256 {
		return lightingruntime.Backend{}, errors.New("owned OpenRGB process changed during readiness observation")
	}
	if err := a.verify(ctx, policy); err != nil {
		return lightingruntime.Backend{}, err
	}
	return lightingruntime.Backend{Endpoint: launch.endpoint, Incarnation: state.Incarnation}, nil
}

func probeOpenRGBHeadlessSDK(ctx context.Context, ready ResourceHealthCheck) error {
	result, err := resourcehealth.RunCheck(ctx, ready, resourcehealth.Config{})
	if err != nil {
		return err
	}
	if !result.Healthy {
		return fmt.Errorf("%w: %s", errOpenRGBNotReady, result.Message)
	}
	return nil
}

func (a *OpenRGBHeadless) DisableOpenRGB(ctx context.Context) error {
	return a.stopOpenRGB(ctx, true)
}

// StopOpenRGB retires the serving backend while preserving explicit resource
// enablement. Lighting intent is serialized and its scenario binding quiesced
// by the caller before this owner-level process retirement.
func (a *OpenRGBHeadless) StopOpenRGB(ctx context.Context) error {
	return a.stopOpenRGB(ctx, false)
}

func (a *OpenRGBHeadless) stopOpenRGB(ctx context.Context, disable bool) error {
	if a == nil || a.controller == nil {
		return errors.New("OpenRGB headless resource controller is unavailable")
	}

	if err := requireOpenRGBNativeOperatorAuthority(); err != nil {
		return err
	}

	if err := a.controller.ValidateOpenRGBNativeResourceStorage(ctx); err != nil {
		return err
	}
	return withOpenRGBDisableLock(ctx, func() error {
		if disable {
			if err := a.persistDisabled(ctx); err != nil {
				return err
			}
		}
		return completeOpenRGBDisableCleanup(
			func() error { return a.controller.retireOpenRGBUpdatesForDisable(ctx) },
			func() error {
				store, err := newOpenRGBInitialStore()
				if err != nil {
					return err
				}
				id, err := store.current()
				if os.IsNotExist(err) {
					return nil
				}
				if err != nil {
					return err
				}
				attempt, err := store.read(id)
				if err != nil {
					return err
				}
				return retireOpenRGBInitial(ctx, store, attempt)
			},
			func() error {
				supervisor, _, err := managedServiceSupervisorFor(openRGBResourceName)
				if err != nil {
					return err
				}
				manifest, manifestErr := a.controller.managedServiceArtifactManifest(openRGBResourceName)
				if manifestErr != nil {
					return errors.Join(manifestErr, supervisor.Stop(ctx))
				}
				stopCtx, cancel := managedServiceStopContext(ctx, manifest)
				defer cancel()
				stopErr := stopManagedService(stopCtx, manifest, supervisor)
				_, running, statusErr := supervisor.Status()
				return errors.Join(stopErr, confirmOpenRGBStopped(running, statusErr, manifest, network.CaptureTCPListenerPorts()))
			})
	})
}

// Explicit opt-out owns retirement of active updates. It takes the canonical
// lock without the ordinary-start availability interlock it must reconcile.
func withOpenRGBDisableLock(ctx context.Context, fn func() error) error {
	release, err := acquireManagedServiceLifecycleLock(ctx, openRGBResourceName)
	if err != nil {
		return err
	}
	defer release()
	if err := ctx.Err(); err != nil {
		return err
	}
	return fn()
}

// One failed retained owner must not leave another writer untouched. Absence
// is acknowledged only when every exact cleanup and final observation succeeds.
func completeOpenRGBDisableCleanup(cleanups ...func() error) error {
	var failures []error
	for _, cleanup := range cleanups {
		if err := cleanup(); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func confirmOpenRGBStopped(running bool, statusErr error, manifest ResourceManifest, listeners network.TCPListenerSnapshot) error {
	if running || statusErr != nil {
		return errors.Join(errors.New("OpenRGB managed process absence could not be confirmed"), statusErr)
	}
	if len(manifest.Ports) != 1 || manifest.Ports[0].Name != "sdk" || manifest.Ports[0].Host < 1 || manifest.Ports[0].Host > 65535 {
		return errors.New("OpenRGB SDK port is unavailable for stopped observation")
	}
	port := manifest.Ports[0].Host
	state := listeners.Listening(port)
	if !state.Known || state.Listening {
		return fmt.Errorf("OpenRGB listener absence could not be confirmed on port %d", port)
	}
	return nil
}

func (a *OpenRGBHeadless) persistDisabled(ctx context.Context) error {
	state := a.controller.operatorStateService()
	patch, err := json.Marshal(map[string]any{"resources": map[string]any{openRGBResourceName: map[string]bool{"enabled": false}}})
	if err != nil {
		return err
	}
	if _, err := state.Apply(ctx, patch); err != nil {
		return err
	}
	path, err := state.Path(ctx)
	if err != nil {
		return err
	}
	// Native operator state uses the private durable writer, including Windows
	// write-through publication. Unix still needs the directory entry confirmed
	// before the lighting owner closes its fence; a read-only Windows directory
	// handle cannot be flushed and must not replace its writer's durability.
	if err := confirmOpenRGBPublicationDurability(filepath.Dir(path)); err != nil {
		return fmt.Errorf("confirm durable OpenRGB resource disable: %w", err)
	}
	result, err := state.Load(ctx)
	if err != nil {
		return err
	}
	choice := result.Resources[openRGBResourceName].Enabled
	if choice == nil || *choice {
		return errors.New("OpenRGB resource disable was not confirmed by operator state")
	}
	return nil
}
