package resources

import (
	"context"
	"fmt"

	"github.com/vrooli/vrooli/internal/accel"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	valuehelpers "github.com/vrooli/vrooli/internal/values"
)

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
