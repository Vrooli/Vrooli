package resources

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/vrooli/vrooli/internal/accel"
)

// ExplainAcceleration assembles the accelerator explanation for one resource.
func (c *Controller) ExplainAcceleration(ctx context.Context, manifest ResourceManifest) (AccelerationExplanation, error) {
	explanation := AccelerationExplanation{Resource: manifest.Name}

	snapshot, err := accelFactSource.Snapshot(ctx)
	if err != nil {
		return explanation, fmt.Errorf("read host accelerator facts: %w", err)
	}
	explanation.Facts = snapshot.AcceleratorFacts()
	for _, backend := range accel.ReachableBackends(snapshot) {
		explanation.HostBackends = append(explanation.HostBackends, string(backend))
	}
	if declaration := manifest.EffectiveAcceleration(); declaration != nil {
		explanation.Claim = declaration.Claim
	}

	spec, accelerated := accelSpecFor(manifest)
	if !accelerated {
		return explanation, nil
	}
	explanation.Require = spec.EffectiveRequire()
	for _, backend := range spec.Backends {
		explanation.Declared = append(explanation.Declared, string(backend))
	}

	readiness, readinessErr := accel.ReadinessFromSnapshot(snapshot, spec)
	explanation.Considered = readiness.Considered
	explanation.Selected = string(readiness.Selected)
	var noBackend *accel.NoBackendReadyError
	if errors.As(readinessErr, &noBackend) {
		explanation.Remediation = noBackend.Remediation
	}

	placement, err := observePlacement(ctx, c, manifest)
	if err != nil {
		return explanation, err
	}
	explanation.Placement = placement
	if placement != nil && placement.State == accel.StateDrift && readiness.Drift && explanation.Remediation == "" {
		explanation.Remediation = accel.RemediationFor(spec.Backends)
	}
	return explanation, nil
}

// gateAcceleratorReadiness runs before a resource process is launched. It is
// the mechanism that makes the fifteen-hour silent CPU session impossible: a
// resource that declared it needs an accelerator does not start on a host that
// cannot give it one, and a resource that merely prefers one starts with the
// fallback recorded rather than hidden.
//
// It never escalates privilege. When repair needs it, the typed error carries
// the command for the operator to run.
func gateAcceleratorReadiness(ctx context.Context, manifest ResourceManifest, warning io.Writer) error {
	spec, accelerated := accelSpecFor(manifest)
	if !accelerated {
		return nil
	}
	snapshot, err := accelFactSource.Snapshot(ctx)
	if err != nil {
		// A host probe that cannot run is not evidence that the accelerator is
		// absent. Let the start proceed; placement verification after start
		// reports what actually happened.
		if warning != nil {
			_, _ = fmt.Fprintf(warning, "warning: could not read accelerator readiness for %q before start: %v\n", manifest.Name, err)
		}
		return nil
	}

	readiness, err := accel.ReadinessFromSnapshot(snapshot, spec)
	if err != nil {
		var noBackend *accel.NoBackendReadyError
		if errors.As(err, &noBackend) {
			return &Error{
				Code:      "accel_unready",
				Resource:  manifest.Name,
				Operation: "start",
				Category:  "Accelerator",
				Err:       noBackend,
			}
		}
		return err
	}
	readiness, overrideReason := applyGPUOverride(readiness, spec)
	if !readiness.Drift || warning == nil {
		return nil
	}
	reason := overrideReason
	if reason == "" {
		for _, verdict := range readiness.Considered {
			if verdict.Backend == readiness.Declared && !verdict.Ready {
				reason = verdict.Reason
				break
			}
		}
	}
	_, _ = fmt.Fprintf(warning, "warning: resource %q declared %s but this host can only give it %s: %s\n", manifest.Name, readiness.Declared, readiness.Selected, reason)
	return nil
}
