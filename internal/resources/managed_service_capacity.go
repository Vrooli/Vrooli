package resources

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/accel"
	"github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/process"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
)

type whisperLaunchModelKey struct{}
type managedServiceBackendKey struct{}

type managedServiceBackend struct {
	resource string
	backend  accel.Backend
}

func hasManagedResident(manifest ResourceManifest) bool {
	return runtime.GOOS == "linux" && manifest.ActivityNetwork != nil && activityedge.RequiresResidentAdmission(manifest.Name)
}

func (c *Controller) withManagedServiceCapacity(ctx context.Context, manifest ResourceManifest, action string, run func(context.Context) error) error {
	// A worker that can return its burst budget between requests must have a
	// full startup grant. An advisory reservation cannot authorize a launch.
	if hasManagedResident(manifest) {
		ctx = context.WithValue(ctx, noReclaimContextKey{}, true)
	}
	if (action != brokerTransportStart && action != brokerTransportRestart) || !hasManagedCPUPlacement(manifest) {
		return c.withResourceCapacity(ctx, manifest.Name, action, run)
	}
	selected := accel.BackendCPU
	if c.managedServiceAccelPreference(ctx) != operatorstate.AccelPreferenceForceCPU {
		var err error
		selected, _, err = managedServiceSelectedBackend(ctx, manifest)
		if err != nil {
			return err
		}
	}
	launchContext := func(backend accel.Backend) context.Context {
		return context.WithValue(ctx, managedServiceBackendKey{}, managedServiceBackend{resource: manifest.Name, backend: backend})
	}
	if claimID, _ := ctx.Value(reuseCapacityClaimContextKey{}).(string); claimID != "" {
		if selected == accel.BackendCPU {
			return fmt.Errorf("cannot reuse a VRAM claim for CPU placement of %s", manifest.Name)
		}
		return c.withResourceCapacity(launchContext(selected), manifest.Name, action, run)
	}
	supervisor, _, err := managedServiceSupervisorFor(manifest.Name)
	if err != nil {
		return err
	}
	state, running, err := supervisor.Status()
	if err != nil {
		return err
	}
	residentCPU := running && managedCPUInvocationObserved(manifest, state)
	runCPU := func() error {
		return run(launchContext(accel.BackendCPU))
	}
	// Idempotent starts keep the existing process. Only its exact CPU argv can
	// establish that it does not need a new GPU reservation.
	if (action == brokerTransportStart && residentCPU) || (selected == accel.BackendCPU && (action == brokerTransportRestart || !running)) {
		return runCPU()
	}
	started := false
	err = c.withResourceCapacity(launchContext(selected), manifest.Name, action, func(ctx context.Context) error {
		started = true
		return run(ctx)
	})
	var refused *capacity.NoReclaimRefusal
	if !started && errors.As(err, &refused) && gpuOverride() != "on" && (!running || residentCPU) {
		_, _ = fmt.Fprintf(os.Stderr, "capacity (%s): starting declared CPU placement after VRAM admission refusal\n", manifest.Name)
		return runCPU()
	}
	return err
}

// A zero-VRAM rung must have executable CPU placement in the declaration.
// Arguments and environment let the lifecycle verify the selected mode later.
func hasManagedCPUPlacement(manifest ResourceManifest) bool {
	decl := manifest.EffectiveAcceleration()
	if manifest.Driver != accelBridgeManagedService || decl == nil || decl.EffectiveRequire() != manifestpkg.RequirePreferred || decl.Claim == nil || decl.Claim.ResourceKind != capacity.ResourceKindVRAM || decl.Claim.Profile == nil {
		return false
	}
	cpu, ok := decl.Config(string(accel.BackendCPU))
	return ok && (len(cpu.Arguments) > 0 || len(cpu.Env) > 0) && slices.ContainsFunc(decl.Claim.Profile.Steps, func(step capacity.DegradeStep) bool {
		return step.Label == string(accel.BackendCPU) && step.AmountBytes == 0
	})
}

func managedCPUInvocationObserved(manifest ResourceManifest, state ManagedServiceState) bool {
	if state.PID <= 0 || state.Incarnation == "" || !hasManagedCPUPlacement(manifest) {
		return false
	}
	before, err := process.Incarnation(state.PID)
	if err != nil || before != state.Incarnation {
		return false
	}
	cpu, _ := manifest.EffectiveAcceleration().Config(string(accel.BackendCPU))
	if len(cpu.Arguments) > 0 {
		args, err := platform.ProcessArguments(state.PID)
		if err != nil || !containsExactArgumentSequence(args, cpu.Arguments) {
			return false
		}
	}
	if len(cpu.Env) > 0 {
		env, err := platform.ReadProcessEnvironment(state.PID)
		if err != nil {
			return false
		}
		for key, expected := range cpu.Env {
			if value, present := env[key]; !present || value != expected {
				return false
			}
		}
	}
	after, err := process.Incarnation(state.PID)
	return err == nil && after == before
}

func containsExactArgumentSequence(args, expected []string) bool {
	for i := 0; len(expected) > 0 && i+len(expected) <= len(args); i++ {
		if slices.Equal(args[i:i+len(expected)], expected) {
			return true
		}
	}
	return false
}
