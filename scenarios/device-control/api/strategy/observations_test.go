package strategy_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// Every capability a modality names must be canonical, so a new modality cannot
// reference an unregistered capability.
func TestObservationCapabilitiesAreCanonical(t *testing.T) {
	canonical := map[string]bool{}
	for _, name := range strategy.Capabilities() {
		canonical[name] = true
	}
	for _, view := range strategy.ObservationCatalog() {
		if view.Capability != "" && !canonical[view.Capability] {
			t.Errorf("modality %q names capability %q not in Capabilities()", view.Modality, view.Capability)
		}
		for _, alt := range view.Alternatives {
			if !canonical[alt] {
				t.Errorf("modality %q alternative %q not in Capabilities()", view.Modality, alt)
			}
		}
	}
}

// The catalog is the single vocabulary: every modality has a requirement and an
// acquisition shape, and console/network are truthful declared gaps rather than
// a hardcoded special case in the capture owner.
func TestObservationCatalogIsCompleteAndHonest(t *testing.T) {
	catalog := strategy.ObservationCatalog()
	require.Equal(t, len(strategy.ObservationModalities()), len(catalog))

	byModality := make(map[string]strategy.ObservationView, len(catalog))
	for _, view := range catalog {
		require.NotEmpty(t, view.Modality, "a modality must be named")
		require.NotEmpty(t, view.Requirement, view.Modality)
		require.Contains(t, []string{strategy.ObservationSnapshot, strategy.ObservationStream}, view.Mode, view.Modality)
		require.Contains(t, []string{strategy.StateBearing, strategy.EventBearing}, view.StateClass, view.Modality)
		byModality[view.Modality] = view
	}

	require.True(t, byModality["screenshot"].Direct)
	require.True(t, byModality["screenshot"].Capture)
	require.False(t, byModality["console"].Direct)
	require.False(t, byModality["network"].Direct)
	require.True(t, byModality["console"].Live)
	require.Equal(t, strategy.ObservationStream, byModality["console"].Mode)
	require.True(t, byModality["state"].Live, "state is followed through device watch")
	require.NotEmpty(t, byModality["state"].Follow)
	require.NotEmpty(t, byModality["semantics"].Follow)
	require.Equal(t, "semantic-assert", byModality["semantics"].FlowStep)
}

// The lookup is case-insensitive and fails closed for an unknown modality.
func TestObservationLookup(t *testing.T) {
	view, ok := strategy.Observation(" Semantics ")
	require.True(t, ok)
	require.Equal(t, "semantics", view.Modality)

	_, ok = strategy.Observation("cdp")
	require.False(t, ok)

	require.True(t, strategy.IsCaptureKind("logs"))
	require.False(t, strategy.IsCaptureKind("semantics"))
	require.ElementsMatch(t,
		[]string{"screenshot", "recording", "logs", "console", "network"},
		strategy.CaptureKinds(),
	)
}

// The projection answers "what can I observe here" from the declaration alone,
// mirroring StepGaps, and threads the capability's own reason when unavailable.
func TestObservationStatusesForDerivesFromDeclaration(t *testing.T) {
	declaration := strategy.Declaration{
		StrategyID: "fixture",
		Status:     strategy.StatusAvailable,
		Capabilities: map[string]strategy.Capability{
			strategy.CapScreenshot:   {Name: strategy.CapScreenshot, Status: strategy.StatusAvailable},
			strategy.CapSemanticTree: {Name: strategy.CapSemanticTree, Status: strategy.StatusUnavailable, Reason: "uiautomator disabled", NextAction: "enable the accessibility service"},
		},
	}
	statuses := strategy.ObservationStatusFor(declaration)

	require.True(t, statuses["screenshot"].Available)
	require.False(t, statuses["semantics"].Available)
	require.Equal(t, "uiautomator disabled", statuses["semantics"].Reason)
	require.Equal(t, "enable the accessibility service", statuses["semantics"].NextAction)

	// A capability-free read is available whenever the transport is.
	require.True(t, statuses["state"].Available)
	require.Equal(t, strategy.ObservationSnapshot, statuses["state"].Mode)

	// A declared gap names the honest route, not a transport method.
	require.False(t, statuses["console"].Available)
	require.NotEmpty(t, statuses["console"].Reason)

	require.Len(t, strategy.ObservationStatusesFor(declaration), len(strategy.ObservationCatalog()))
}

// A declaration that is not available fails closed for every modality that has a
// direct acquisition.
func TestObservationStatusesFailClosedWhenTransportUnavailable(t *testing.T) {
	statuses := strategy.ObservationStatusesFor(strategy.Declaration{StrategyID: "offline", Status: strategy.StatusUnavailable})
	for _, status := range statuses {
		if status.Direct {
			require.False(t, status.Available, status.Modality)
			require.NotEmpty(t, status.Reason, status.Modality)
		}
	}
}

// captureStub declares screenshot but implements Observer only when asked.
type captureStub struct {
	decl     strategy.Declaration
	observer bool
}

func (c captureStub) ID() string { return c.decl.StrategyID }
func (c captureStub) Describe(context.Context) (strategy.Declaration, error) {
	return c.decl, nil
}
func (c captureStub) Observe(context.Context) (strategy.Frame, error) { return strategy.Frame{}, nil }

// CaptureSupport reads the modality table and the typed adapter method, so the
// capture owner needs no switch over capture kinds.
func TestCaptureSupportChecksCapabilityAndInterface(t *testing.T) {
	declaration := strategy.Declaration{
		StrategyID: "stub",
		Status:     strategy.StatusAvailable,
		Capabilities: map[string]strategy.Capability{
			strategy.CapScreenshot: {Name: strategy.CapScreenshot, Status: strategy.StatusAvailable},
		},
	}
	ok, reason := strategy.CaptureSupport(captureStub{decl: declaration, observer: true}, declaration, "screenshot", false)
	require.True(t, ok, reason)

	// Declares the capability but implements none of the executor interfaces.
	ok, reason = strategy.CaptureSupport(describeOnly{decl: declaration}, declaration, "screenshot", false)
	require.False(t, ok)
	require.NotEmpty(t, reason)

	// A declared gap and an unknown kind both fail closed.
	ok, reason = strategy.CaptureSupport(captureStub{decl: declaration, observer: true}, declaration, "console", false)
	require.False(t, ok)
	require.NotEmpty(t, reason)
	ok, reason = strategy.CaptureSupport(captureStub{decl: declaration, observer: true}, declaration, "cdp", false)
	require.False(t, ok)
	require.NotEmpty(t, reason)
}

// The two catalogs must agree: every modality that names a native flow step
// must name a declared operation kind, and every live modality must name the
// acquisition that follows it. This keeps the observation table and the
// operation table from drifting as either grows.
func TestObservationCatalogReferencesDeclaredOperations(t *testing.T) {
	seen := map[string]bool{}
	for _, view := range strategy.ObservationCatalog() {
		require.False(t, seen[view.Modality], "modality %q is declared twice", view.Modality)
		seen[view.Modality] = true
		if view.FlowStep != "" {
			op := strategy.Operation(view.FlowStep)
			require.Equal(t, view.FlowStep, op.Kind, "modality %q names flow_step %q, which is not a declared operation", view.Modality, view.FlowStep)
			require.NotEqual(t, strategy.NativeRoute(0), op.Route, "modality %q flow_step %q has no route", view.Modality, view.FlowStep)
		}
		if view.Live {
			require.NotEmpty(t, view.Follow, "modality %q is live but names no follow acquisition", view.Modality)
		}
	}
}
