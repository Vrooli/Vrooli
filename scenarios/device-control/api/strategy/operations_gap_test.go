package strategy_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// Every capability an operation or a contract names must be in the canonical
// list, so a new capability is registered in one place.
func TestOperationCapabilitiesAreCanonical(t *testing.T) {
	canonical := map[string]bool{}
	for _, name := range strategy.Capabilities() {
		canonical[name] = true
	}
	for _, op := range strategy.NativeOperations() {
		if op.Capability != "" && !canonical[op.Capability] {
			t.Errorf("operation %q uses capability %q not in Capabilities()", op.Kind, op.Capability)
		}
	}
	for _, contract := range strategy.CapabilityContracts() {
		if !canonical[contract.Capability] {
			t.Errorf("contract names capability %q not in Capabilities()", contract.Capability)
		}
	}
}

// describeOnly is an adapter that declares a capability but implements none of
// the executor interfaces, so a bound gap must name the missing interface.
type describeOnly struct{ decl strategy.Declaration }

func (d describeOnly) ID() string { return d.decl.StrategyID }
func (d describeOnly) Describe(context.Context) (strategy.Declaration, error) {
	return d.decl, nil
}

// StepGapsFor binds the declaration to an adapter, so an interface gap is named
// as precisely as a missing capability.
func TestStepGapsForNamesInterfaceGap(t *testing.T) {
	declaration := strategy.Declaration{
		StrategyID:   "stub",
		Status:       strategy.StatusAvailable,
		Capabilities: map[string]strategy.Capability{strategy.CapInput: {Name: strategy.CapInput, Status: strategy.StatusAvailable}},
	}
	gaps := strategy.StepGapsFor(describeOnly{declaration}, declaration)
	require.Equal(t, "InputActuator", gaps["tap"], "an adapter that declares input but cannot actuate names the interface")
	require.NotEqual(t, "InputActuator", strategy.StepGaps(declaration)["tap"], "the declaration alone cannot see an interface constraint")
}

// StepGaps is the negative image of StepKinds: it names the exact reason a
// step kind is unavailable from the declaration alone, so "why is install
// unavailable?" is a data query rather than something a caller re-derives.
func TestStepGapsExplainsUnavailableSteps(t *testing.T) {
	declaration := strategy.Declaration{
		StrategyID: "fixture",
		Status:     strategy.StatusAvailable,
		Capabilities: map[string]strategy.Capability{
			strategy.CapScreenshot: {Name: strategy.CapScreenshot, Status: strategy.StatusAvailable},
		},
	}
	gaps := strategy.StepGaps(declaration)
	require.Contains(t, gaps, "install")
	require.NotEmpty(t, gaps["install"])
	require.NotContains(t, gaps, "screenshot", "an available step must not appear as a gap")

	// StepKinds and StepGaps partition the same operation set.
	kinds := strategy.StepKinds(declaration)
	require.NotContains(t, kinds, "install")
	require.Contains(t, kinds, "screenshot")
	require.Contains(t, gaps, "text")
	require.NotContains(t, kinds, "text")
}

// The catalog exposes every declared step with its requirement and planner
// label, matching the table one-for-one.
func TestOperationCatalogMatchesDeclaredSteps(t *testing.T) {
	catalog := strategy.OperationCatalog()
	require.Len(t, catalog, len(strategy.NativeOperations()))
	byKind := make(map[string]strategy.OperationView, len(catalog))
	for _, view := range catalog {
		byKind[view.Kind] = view
	}
	require.Equal(t, "input", byKind["tap"].Capability)
	require.NotEmpty(t, byKind["tap"].Requirement)
	require.Equal(t, "Flow", byKind["tap"].Agent)
	require.Equal(t, "Flow", byKind["text"].Agent)
	require.Equal(t, "Direct", byKind["key"].Agent)
	require.Equal(t, "Bounded `settle_ms`", byKind["wait"].Requirement)
	require.Equal(t, "app-lifecycle", byKind["install"].Capability)
	require.True(t, byKind["install-artifact"].Confirm)
	require.True(t, byKind["launch"].Visible || byKind["launch"].Readback != "")
}

// A declaration that is not available yields a gap for every step, each naming
// the transport rather than an empty reason.
func TestStepGapsFailsClosedOnUnavailableDeclaration(t *testing.T) {
	gaps := strategy.StepGaps(strategy.Declaration{StrategyID: "offline", Status: strategy.StatusUnavailable})
	require.NotEmpty(t, gaps)
	for kind, reason := range gaps {
		require.NotEmpty(t, reason, kind)
	}
}
