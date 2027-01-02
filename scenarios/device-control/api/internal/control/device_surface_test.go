package control

import (
	"context"
	"testing"
	"time"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidtvremote"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/googlecast"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"

	"github.com/stretchr/testify/require"
)

func TestDiscoverLANPreservesRemoteIdentityKind(t *testing.T) {
	remote := androidtvremote.New(androidtvremote.WithDevices(androidtvremote.Device{
		Serial: "tv-instance.local", Name: "Living room", Endpoint: "192.0.2.40:6466",
	}))
	svc := New(registry.New(remote))

	services, err := svc.DiscoverLAN(context.Background())
	require.NoError(t, err)
	require.Len(t, services, 1)
	require.Equal(t, "android-tv:tv-instance.local", services[0].ID)
	require.Empty(t, services[0].IdentityKey)
	require.Empty(t, services[0].IdentityKind, "an instance selector without a Bluetooth MAC is not a durable hardware claim")

	require.False(t, services[0].PairingAvailable, "do not offer pairing without certificate storage")
	remote.SetCertificateStore(&pairingStoreFixture{})
	_, err = svc.preparePairingAdapter(t.Context(), services[0].ID)
	require.NoError(t, err)
	record, ok := svc.devices.Get(services[0].ID)
	require.True(t, ok)
	require.Empty(t, record.IdentityKind)
	require.Empty(t, record.Claims, "pairing discovery must not persist a Bluetooth-MAC claim from an instance selector")
}

func TestRemoteDiscoveryCannotOfferControlsBeforePairing(t *testing.T) {
	observed := androidtvremote.Device{Serial: "fixture-serial", IdentityKey: "stable-fixture", Name: "Test TV", Endpoint: "127.0.0.1:1"}
	remote := androidtvremote.New(androidtvremote.WithDevices(observed), androidtvremote.WithPairingStore(&pairingStoreFixture{}))
	cast := googlecast.New(googlecast.WithDevices(googlecast.Device{ID: "receiver", IdentityKey: "stable-cast", Endpoint: "127.0.0.1:1"}))
	svc := New(registry.New(remote, cast))
	found, err := svc.DiscoverLAN(t.Context())
	require.NoError(t, err)
	require.Len(t, found, 2)
	require.Equal(t, "android-tv:stable-fixture", found[0].ID)
	require.Equal(t, "google-cast:stable-cast", found[1].ID)
	require.True(t, found[0].PairingAvailable)
	require.False(t, found[0].Paired)
	require.False(t, found[1].PairingAvailable)
	list, err := remote.Enumerate(t.Context())
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, found[0].ID, list[0].ID)
	require.Equal(t, "pairing_required", list[0].HealthReason)
	require.Equal(t, strategy.StatusUnavailable, list[0].Health)
	receivers, err := cast.Enumerate(t.Context())
	require.NoError(t, err)
	require.Len(t, receivers, 1)
	require.Equal(t, found[1].ID, receivers[0].ID)
}

func TestTVTransportSelectionRequiresTheAdvertisedOperation(t *testing.T) {
	cast := &framelessAgentStrategy{Strategy: fakes.New("google-cast", strategy.StatusAvailable, strategy.CapMedia)}
	remote := &framelessAgentStrategy{Strategy: fakes.New("android-tv-remote", strategy.StatusAvailable, strategy.CapMedia)}
	svc := New(registry.New(cast, remote))
	command := func(name, id string, kind string, ops ...string) strategy.DeviceTransport {
		return strategy.DeviceTransport{Name: name, StrategyID: id, Health: strategy.StatusAvailable, ObservedAt: strategy.TimePtr(time.Now()), Operations: ops, Capabilities: map[string]strategy.Capability{
			strategy.CapMedia: {Name: strategy.CapMedia, Status: strategy.StatusAvailable, StateClass: kind},
		}}
	}
	record := devicedomain.Record{ID: "test-tv", Kind: "physical", StrategyID: cast.ID(), Transport: "cast", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, ObservedAt: time.Now(),
		Transports: []strategy.DeviceTransport{command("cast", cast.ID(), strategy.StateBearing, "volume-set", "mute"), command("remote", remote.ID(), strategy.EventBearing, "play", "pause", "mute")}}
	record.Capabilities = []strategy.Capability{record.Transports[0].Capabilities[strategy.CapMedia]}
	record.Operations = record.Transports[0].Operations
	svc.devices.UpsertIdentity(record)
	for op, want := range map[string]string{"play": "remote", "pause": "remote", "volume-set": "cast", "mute": "cast", "stop": ""} {
		require.Equal(t, want, svc.transportForDirectActuation(record.ID, DirectActuation{Media: op}), op)
	}
	lease, err := svc.Acquire(record.ID, "operator", time.Minute)
	require.NoError(t, err)
	_, err = svc.ActuateDevice(t.Context(), record.ID, "operator", lease.LeaseToken, DirectActuation{Media: "play", Transport: "cast"})
	require.Error(t, err)
	require.Empty(t, cast.commands)
	require.Empty(t, remote.commands)
	_, err = svc.ActuateDevice(t.Context(), record.ID, "operator", lease.LeaseToken, DirectActuation{Media: "play"})
	require.NoError(t, err)
	require.Len(t, remote.commands, 1)
	require.Empty(t, cast.commands)
}

func TestTVAndCastPreflightUsesDeclaredCommands(t *testing.T) {
	ctx := t.Context()
	for _, test := range []struct {
		d                strategy.Strategy
		required, denied []string
	}{
		{androidtvremote.New(), []string{"key", "text", "media-pause", "media-volume", "controller"}, []string{"tap", "swipe", "long-press", "screen", "navigate"}},
		{googlecast.New(), []string{"property-get", "property-set"}, []string{"media-play", "media-pause", "media-stop", "tap", "swipe", "navigate"}},
	} {
		t.Run(test.d.ID(), func(t *testing.T) {
			decl, err := test.d.Describe(ctx)
			require.NoError(t, err)
			steps := strategy.ExecutableStepKinds(test.d, decl)
			for _, kind := range test.required {
				require.Contains(t, steps, kind)
			}
			for _, kind := range test.denied {
				require.NotContains(t, steps, kind)
				report := validateAgainstDeclaration(ctx, Flow{Steps: []Step{{Kind: kind, ID: "forbidden", Target: "https://example.test/"}}}, test.d)
				require.False(t, report.Runnable, "unsupported %s must fail before dispatch", kind)
			}
		})
	}
}

func TestSimulatorReplayRequiresAnExactRecordableWebDestination(t *testing.T) {
	step := Step{ID: "web", Kind: "navigate", Target: "https://example.test/today"}
	require.NoError(t, ValidateNavigationStep(step))
	require.Error(t, validateFlowContract(Flow{Steps: []Step{step}, RetryBudget: 1}))
	retry := step
	retry.RetryBudget = 1
	require.Error(t, ValidateNavigationStep(retry))
	extra := step
	extra.Arguments = map[string]any{"data": "input"}
	require.Error(t, ValidateNavigationStep(extra))
	for _, address := range []string{"", "file:///tmp/test", "http://alice@example.test/", "https://example.test/test?k=hidden", "https://example.test/#token", "https://example.test/path/abcdefghijklmnopqrstuvwxyz0123456789", "https://example.test/%zz", " https://example.test/"} {
		step.Target = address
		require.Error(t, ValidateNavigationStep(step))
	}
}

func TestOfflineSimulatorKeepsItsIdentityWithoutInvitingAndroidActions(t *testing.T) {
	svc := New(registry.New())
	target := svc.nativeSurface(t.Context(), devicedomain.Record{ID: "sim", Name: "Selected phone", Kind: "emulator", StrategyID: "ios-simctl", Health: strategy.StatusUnavailable}, "owner")
	require.Equal(t, "ios-simulator", target.DeviceClass)
	require.Equal(t, "ios-simulator", target.Device.OnboardingKind)
	require.False(t, target.CanControl)
	require.False(t, target.CanObserve)
	require.False(t, target.Android)
	require.Empty(t, target.Actions)
}
