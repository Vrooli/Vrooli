package control

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

// surfaceFixture declares the three reference modalities and implements their
// executors, so the surface can name executable steps and observation gaps.
type surfaceFixture struct {
	*fakes.Strategy
	health         string
	captureProfile *strategy.CaptureProfileMeasurement
}

func (f *surfaceFixture) CaptureProfileStatus() (strategy.CaptureProfileMeasurement, bool) {
	if f.captureProfile == nil {
		return strategy.CaptureProfileMeasurement{}, false
	}
	return *f.captureProfile, true
}

func (f *surfaceFixture) Enumerate(context.Context) ([]strategy.Device, error) {
	health := f.health
	if health == "" {
		health = strategy.StatusAvailable
	}
	healthReason := ""
	if health != strategy.StatusAvailable {
		healthReason = "restored transport has not been probed yet"
	}
	return []strategy.Device{{
		ID: "surface-device", Name: "Surface Device", StrategyID: f.ID(), Transport: "usb",
		Health: health, HealthReason: healthReason, ObservedAt: time.Now().UTC(), IdentityKey: "surface-device-identity",
		Transports: []strategy.DeviceTransport{{
			StrategyID: f.ID(), Name: "usb", Health: health, HealthReason: healthReason,
			Operations: []string{"volume-up", "volume-down"},
			Capabilities: map[string]strategy.Capability{
				strategy.CapScreenshot:   {Name: strategy.CapScreenshot, Status: strategy.StatusAvailable},
				strategy.CapInput:        {Name: strategy.CapInput, Status: strategy.StatusAvailable, InputSteps: append(strategy.TouchInputSteps(), "screen")},
				strategy.CapSemanticTree: {Name: strategy.CapSemanticTree, Status: strategy.StatusAvailable, StateClass: strategy.StateBearing},
			},
		}},
	}}, nil
}

func (f *surfaceFixture) ObserveSemantics(context.Context) (strategy.SemanticSnapshot, error) {
	return strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Sign in"}}, ObservedAt: time.Now().UTC()}, nil
}

func (f *surfaceFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ForegroundPackage: "com.example.app"}, nil
}

func (f *surfaceFixture) Profile() strategy.Profile {
	return strategy.Profile{
		Platform:        strategy.PlatformAndroid,
		DeviceClasses:   []string{strategy.ClassPhone},
		DiscoveryScopes: []string{strategy.ScopeAndroid},
		TransportKind:   strategy.TransportKindADB,
		TransportRoles:  []string{strategy.TransportRoleDisplay, strategy.TransportRoleInput},
		Guidance: []strategy.GuidanceRef{
			{Title: "Connect a device", Path: "docs/guides/connecting-a-device.md", Kind: strategy.GuidanceGuide},
			{Title: "CLI reference", Path: "docs/reference/cli-commands.md", Kind: strategy.GuidanceReference},
		},
	}
}

func newSurfaceService(t *testing.T) *Service {
	t.Helper()
	fixture := &surfaceFixture{Strategy: fakes.New("surface-fixture", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput, strategy.CapSemanticTree)}
	fixture.Declaration.Operations = []string{"volume-up", "volume-down"}
	service := New(strategyregistry.New(fixture))
	require.NotEmpty(t, service.Devices(context.Background()))
	return service
}

// The surface projects both catalogs against one device: executable steps bound
// to the adapter, observation modalities, and the exact gaps.
func TestDeviceSurfaceProjectsOperationAndObservationCatalogs(t *testing.T) {
	service := newSurfaceService(t)
	surface, err := service.DeviceSurface(context.Background(), "surface-device", false)
	require.NoError(t, err)
	require.Equal(t, "surface-device", surface.Device.ID)
	require.Len(t, surface.Transports, 1)

	transport := surface.Transports[0]
	require.Equal(t, "usb", transport.Transport)
	require.Equal(t, strategy.StatusAvailable, transport.Status)

	steps := map[string]bool{}
	for _, step := range transport.ExecutableSteps {
		steps[step] = true
	}
	require.True(t, steps["observe"], "the observer interface is bound")
	require.True(t, steps["tap"], "the input actuator is bound")
	require.True(t, steps["semantic-assert"], "the semantic observer is bound")
	require.Empty(t, transport.StepGaps["tap"], "a bound step is not a gap")

	observations := map[string]strategy.ObservationStatus{}
	for _, status := range transport.Observations {
		observations[status.Modality] = status
	}
	require.True(t, observations["screenshot"].Available)
	require.True(t, observations["semantics"].Available)
	require.True(t, observations["state"].Available)
	require.False(t, observations["console"].Available)

	// A declared operation is surfaced for program selection.
	require.Contains(t, transport.Operations, "volume-up")

	// Guidance travels with the transport, so a caller reads only the docs for
	// the transport it is about to use; the surface aggregates the same union.
	require.Len(t, transport.Guidance, 2)
	require.Equal(t, "docs/guides/connecting-a-device.md", transport.Guidance[0].Path)
	require.Equal(t, strategy.GuidanceGuide, transport.Guidance[0].Kind)
	require.Len(t, surface.References, 2)
	require.Equal(t, "docs/guides/connecting-a-device.md", surface.References[0].Path)

	observationRows, err := service.ObservationSurface(context.Background(), "surface-device")
	require.NoError(t, err)
	require.Len(t, observationRows, 1)
	require.Len(t, observationRows[0].Guidance, 2)
	require.Nil(t, transport.CaptureProfile, "a transport with no capture measurement omits the diagnostic")
}

func TestDeviceSurfaceReportsTheLastCaptureProfileMeasurement(t *testing.T) {
	measuredAt := time.Now().UTC()
	fixture := &surfaceFixture{
		Strategy: fakes.New("surface-fixture", strategy.StatusAvailable, strategy.CapScreenshot),
		captureProfile: &strategy.CaptureProfileMeasurement{
			Profile: "framed-480", ObservedFPS: 12.5, ObservedBytesPerSecond: 2 << 20,
			RecentFailures: 1, MeasuredAt: &measuredAt,
		},
	}
	service := New(strategyregistry.New(fixture))
	require.NotEmpty(t, service.Devices(context.Background()))

	surface, err := service.DeviceSurface(context.Background(), "surface-device", false)
	require.NoError(t, err)
	require.Len(t, surface.Transports, 1)
	profile := surface.Transports[0].CaptureProfile
	require.NotNil(t, profile)
	require.Equal(t, "framed-480", profile.Profile)
	require.InDelta(t, 12.5, profile.ObservedFPS, 1e-9)
	require.Equal(t, int64(2<<20), profile.ObservedBytesPerSecond)
	require.Equal(t, 1, profile.RecentFailures)
	require.NotNil(t, profile.MeasuredAt)
}

// A requested live state read is added under withState and its failure is
// recorded rather than failing the whole surface.
func TestDeviceSurfaceWithStateReadsTheDevice(t *testing.T) {
	service := newSurfaceService(t)
	surface, err := service.DeviceSurface(context.Background(), "surface-device", true)
	require.NoError(t, err)
	require.NotNil(t, surface.State)
	require.Equal(t, "com.example.app", surface.State.ForegroundPackage)
}

func TestDeviceSurfaceRejectsUnknownDevice(t *testing.T) {
	service := New(strategyregistry.New())
	_, err := service.DeviceSurface(context.Background(), "missing", false)
	require.Error(t, err)
}

// A transport that is present but unprobed (the common case right after a
// restart) yields an actionable refresh step rather than an unexplained gap.
func TestDeviceSurfaceNamesRefreshForUnprobedTransport(t *testing.T) {
	fixture := &surfaceFixture{Strategy: fakes.New("surface-fixture", strategy.StatusAvailable, strategy.CapScreenshot), health: strategy.StatusUnavailable}
	service := New(strategyregistry.New(fixture))
	require.NotEmpty(t, service.Devices(context.Background()))

	surface, err := service.DeviceSurface(context.Background(), "surface-device", false)
	require.NoError(t, err)
	require.Equal(t, strategy.StatusUnavailable, surface.Transports[0].Status)
	require.Empty(t, surface.Transports[0].ExecutableSteps)
	require.Contains(t, surface.NextActions, "Refresh the device's transport inventory (`device-control device discover`, then retry)")
}
