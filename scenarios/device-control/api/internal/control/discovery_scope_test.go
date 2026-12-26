package control

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/identity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidtvremote"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/googlecast"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func TestDeviceDisplayIdentityNeverGrantsCommands(t *testing.T) {
	service := New(registry.New())
	for _, tc := range []struct{ strategy, name, model, class, want string }{
		{"android-adb", "private-serial", "SmartTV_4K", "tv", "SmartTV 4K"},
		{"android-adb", "", "Android_TV", "tv", "Android TV"},
		{"android-adb", "TV", "Pixel_8", "device", "Pixel 8"},
		{"android-adb", "private-serial", "private-serial", "device", "Android device"},
		{"android-tv-remote", "00:11:22:33:44:55", "", "tv", "Android TV"},
		{"google-cast", "Bedroom", "Nest Mini", "speaker", "Bedroom"},
		{"google-cast", "Office speaker", "Chromecast Audio", "speaker", "Office speaker"},
		{"google-cast", "Google-Home-00112233445566778899aabbccddeeff", "Google Home Mini", "speaker", "Google Home Mini"},
		{"google-cast", "12345678-abcd-4321-ffff-000000000000", "", "tv", "Cast receiver"},
		{"google-cast", "192.0.2.4:8009", "", "tv", "Cast receiver"},
	} {
		record := devices.Record{ID: "opaque", Serial: "private-serial", StrategyID: tc.strategy, Kind: "physical", Name: tc.name, Model: tc.model}
		target := service.nativeSurface(t.Context(), record, "fixture")
		require.Equal(t, tc.class, target.Kind, tc.model)
		require.Equal(t, tc.want, target.Name, tc.model)
		require.False(t, target.CanControl)
		if tc.strategy == "android-adb" {
			require.Nil(t, target.Controller)
		}
		require.Empty(t, target.Actions)
	}
}

func TestDiscoveryScopeAddsOnlyTheSelectedReceiverAndRetainsOtherDevices(t *testing.T) {
	_, db := testService(t)
	_, android := newNativeWorkspaceFixture(t)
	cast := googlecast.New(googlecast.WithClient(&castNoActuationClient{}), googlecast.WithDevices(
		googlecast.Device{ID: "chosen", IdentityKey: "chosen", Name: "Kitchen", Model: "Nest Mini", Endpoint: "192.0.2.2:8009"},
		googlecast.Device{ID: "ignore", IdentityKey: "ignore", Name: "Other", Model: "TV", Endpoint: "192.0.2.3:8009"}))
	remote := androidtvremote.New(androidtvremote.WithDevices(androidtvremote.Device{Serial: "ignored", Name: "Bedroom", Endpoint: "192.0.2.4:6466"}))
	adapters := registry.New(android, cast, remote)
	s, err := NewWithDB(adapters, db)
	require.NoError(t, err)
	remote.SetCertificateStore(&pairingStoreFixture{})
	ctx := t.Context()
	nearby, err := s.DiscoverLAN(ctx)
	require.NoError(t, err)
	require.Len(t, nearby, 3)
	require.Empty(t, s.StoredDevices(), "browse does not enroll")
	discovered, err := s.DiscoverDevices(ctx, "google-tv", "google-cast:chosen")
	require.NoError(t, err)
	require.Len(t, discovered, 1)
	require.Len(t, s.StoredDevices(), 1)
	require.Empty(t, s.observerCancels)
	target, err := s.NativeSurface(t.Context(), "google-cast:chosen", "operator")
	require.NoError(t, err)
	require.Equal(t, "speaker", target.Kind)
	require.Equal(t, "ready", target.Availability)
	_, err = s.DiscoverDevices(ctx, "android", "")
	require.NoError(t, err)
	after, err := s.NativeSurface(t.Context(), "google-cast:chosen", "operator")
	require.NoError(t, err)
	require.Equal(t, target.Device.ObservedAt, after.Device.ObservedAt)
	require.Equal(t, "ready", after.Availability)
	require.Len(t, s.StoredDevices(), 2)
	require.Empty(t, s.observerCancels)
	require.NoError(t, s.QuiesceObservers(ctx))
	restarted, err := NewWithDB(adapters, db)
	require.NoError(t, err)
	remote.SetCertificateStore(&pairingStoreFixture{})
	defer restarted.QuiesceObservers(ctx)
	restored, err := restarted.NativeSurface(t.Context(), "google-cast:chosen", "operator")
	require.NoError(t, err)
	require.Equal(t, "offline", restored.Availability)
	require.False(t, restored.CanControl)
	require.Equal(t, "speaker", restored.Kind)
	require.Equal(t, "Kitchen", restored.Name)
	_, err = restarted.ReconnectDevice(ctx, "google-cast:chosen")
	require.NoError(t, err)
	restored, err = restarted.NativeSurface(t.Context(), "google-cast:chosen", "operator")
	require.NoError(t, err)
	require.Equal(t, "ready", restored.Availability)
	require.Len(t, restarted.StoredDevices(), 2)
	_, err = restarted.NativeSurface(t.Context(), "google-cast:ignore", "operator")
	require.ErrorIs(t, err, ErrDeviceTargetUnknown)
	require.Empty(t, restarted.observerCancels)
	for _, candidate := range []string{"google-cast:missing", "android-tv:ignored", "../google-cast:chosen", "192.0.2.4:6466"} {
		_, err = restarted.ReconnectDevice(ctx, candidate)
		require.ErrorIs(t, err, ErrDeviceTargetUnknown)
	}
}

func TestDiscoveryScopeRefusesLateReentry(t *testing.T) {
	service, _ := newNativeWorkspaceFixture(t)
	require.NoError(t, service.QuiesceObservers(t.Context()))
	_, err := service.DiscoverDevices(t.Context(), "android", "")
	require.Error(t, err)
	require.Empty(t, service.StoredDevices())
	require.False(t, service.targetDiscovery.active())
}

type denyRemoteDiscovery struct{ calls atomic.Int32 }

func (d *denyRemoteDiscovery) DiscoverMDNS(context.Context) ([]androidtvremote.Device, error) {
	d.calls.Add(1)
	return nil, context.Canceled
}
func TestDiscoveryScopeFiltersServicesBeforeCallingAdapters(t *testing.T) {
	remote := &denyRemoteDiscovery{}
	cast := googlecast.New(googlecast.WithDevices(googlecast.Device{ID: "one", Name: "Kitchen", Service: "_googlecast._tcp"}))
	service := New(registry.New(cast, androidtvremote.New(androidtvremote.WithDiscovery(remote))))
	items, err := service.DiscoverLAN(t.Context(), "_googlecast._tcp.local.")
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "Kitchen", items[0].Name)
	require.Empty(t, service.StoredDevices())
	_, err = service.DiscoverLAN(t.Context(), "_unknown._tcp")
	require.ErrorIs(t, err, ErrDiscoveryScope)
	_, err = service.DiscoverDevices(t.Context(), "google-tv", "google-cast:gone")
	require.ErrorIs(t, err, ErrDeviceTargetUnavailable)
	require.Empty(t, service.StoredDevices())
	require.NoError(t, service.QuiesceObservers(t.Context()))
	_, err = service.DiscoverLAN(t.Context())
	require.ErrorIs(t, err, context.Canceled)
	require.Zero(t, remote.calls.Load())
}

func TestDiscoveryScopeRejectsAmbiguousTVBeforeSavingOrPairing(t *testing.T) {
	client := &interactivePairingClientFixture{}
	remote := androidtvremote.New(androidtvremote.WithDevices(
		androidtvremote.Device{Serial: "same", IdentityKey: "same", Name: "One", Endpoint: "192.0.2.1:6466"},
		androidtvremote.Device{Serial: "same", IdentityKey: "same", Name: "Two", Endpoint: "192.0.2.2:6466"},
	), androidtvremote.WithPairingClient(client), androidtvremote.WithPairingStore(&pairingStoreFixture{}))
	s := New(registry.New(remote))
	_, err := s.DiscoverDevices(t.Context(), "google-tv", "android-tv:same")
	require.ErrorIs(t, err, ErrDeviceTargetUnavailable)
	_, err = s.BeginPairDevice(t.Context(), "owner", "android-tv:same")
	require.ErrorContains(t, err, "ambiguous")
	require.Nil(t, client.session)
	require.Empty(t, s.StoredDevices())
}

func TestDiscoveryScopeSelfTestDoesNotBrowseTheNetwork(t *testing.T) {
	remote := &denyRemoteDiscovery{}
	s := New(registry.New(androidtvremote.New(androidtvremote.WithDiscovery(remote))))
	result, err := s.RunAndroidCapabilitySelfTest(t.Context(), "missing-android", "fixture", "")
	require.NoError(t, err)
	require.Equal(t, "unavailable", result.Disposition)
	require.Zero(t, remote.calls.Load())
	require.Empty(t, s.StoredDevices())
}

func TestCastPresenceSkipsUnrelatedADBAndRestoresTheSavedSpeaker(t *testing.T) {
	_, db := testService(t)
	unrelated := &countingInventoryProbe{Strategy: fakes.New("android-adb", strategy.StatusAvailable)}
	receiver := googlecast.New(googlecast.WithClient(&castNoActuationClient{}), googlecast.WithDevices(googlecast.Device{ID: "chosen", IdentityKey: "chosen", Name: "Kitchen", Model: "Nest Mini", Endpoint: "192.0.2.2:8009"}))
	reg := registry.New(receiver, unrelated)
	original, err := NewWithDB(reg, db)
	require.NoError(t, err)
	_, err = original.DiscoverDevices(t.Context(), "google-tv", "google-cast:chosen")
	require.NoError(t, err)
	require.NoError(t, original.QuiesceObservers(t.Context()))
	restarted, err := NewWithDB(reg, db)
	require.NoError(t, err)
	defer restarted.QuiesceObservers(t.Context())
	restarted.restorePresence(t.Context(), DefaultPresence, map[string]presenceRetry{}, time.Now())
	restored, err := restarted.NativeSurface(t.Context(), "google-cast:chosen", "local")
	require.NoError(t, err)
	require.True(t, restored.CanControl)
	require.Zero(t, unrelated.describes.Load())
	require.Len(t, restarted.StoredDevices(), 1)
}

type advertisedSpeakers []googlecast.Device

func (a advertisedSpeakers) DiscoverCast(context.Context) ([]googlecast.Device, error) { return a, nil }

func TestCastReconnectFailureKeepsOnlyTheIndependentTVRoute(t *testing.T) {
	// The TV's independent remote remains usable when the previously
	// observed Cast address now belongs to another receiver.
	speakers := advertisedSpeakers{{IdentityKey: "other", Endpoint: "192.0.2.6:8009"}}
	cast := googlecast.New(googlecast.WithClient(&castNoActuationClient{}), googlecast.WithDiscovery(speakers))
	remote := fakes.New("android-tv-remote", strategy.StatusAvailable, strategy.CapInput)
	service := New(registry.New(cast, remote))
	now := time.Now()
	const id = "android-tv:02:03:04:05:06:07"
	service.devices.Upsert(devices.Record{ID: id, StrategyID: remote.ID(), Name: "TV", Kind: "physical", Transport: "mdns", Serial: "02:03:04:05:06:07", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, ObservedAt: now,
		Claims: []identity.IdentityClaim{{Kind: identity.CastID, Value: "saved", Evidence: "observed", StrategyID: cast.ID()}},
		Transports: []strategy.DeviceTransport{
			{Name: "mdns", StrategyID: remote.ID(), Health: strategy.StatusAvailable, Endpoint: "192.0.2.7:6466", ObservedAt: strategy.TimePtr(now)},
			{Name: "cast", StrategyID: cast.ID(), Health: strategy.StatusAvailable, Endpoint: "192.0.2.6:8009", ObservedAt: strategy.TimePtr(now)},
		}})
	_, err := service.DiscoverDevices(t.Context(), "google-tv", "google-cast:saved")
	require.Error(t, err)
	_, ok := service.strategyForFlow(id, "cast")
	require.False(t, ok, "the receiver failed to verify and cannot remain selectable")
	_, ok = service.strategyForFlow(id, "mdns")
	require.True(t, ok)
	row, ok := service.devices.Get(id)
	require.True(t, ok)
	require.Equal(t, strategy.StatusAvailable, row.Status)
	require.Len(t, service.StoredDevices(), 1)

	speakers[0] = googlecast.Device{IdentityKey: "saved", Endpoint: "192.0.2.8:8009"}
	found, err := service.DiscoverDevices(t.Context(), "google-tv", "google-cast:saved")
	require.NoError(t, err)
	require.Len(t, found, 1)
	require.Equal(t, id, found[0].ID)
	require.Len(t, found[0].Transports, 2)
	_, ok = service.strategyForFlow(id, "cast")
	require.True(t, ok)
	_, ok = service.strategyForFlow(id, "mdns")
	require.True(t, ok)
}

func TestCastDiscoveryCannotRefreshAnotherHostsSavedProfile(t *testing.T) {
	cast := googlecast.New(googlecast.WithClient(&castNoActuationClient{}), googlecast.WithDevices(googlecast.Device{IdentityKey: "speaker", Endpoint: "192.0.2.50:8009"}))
	service := New(registry.New(cast))
	const id = "google-cast:speaker"
	service.devices.Upsert(devices.Record{ID: id, HostNodeID: "other", Serial: "speaker", Kind: "physical", StrategyID: cast.ID(), Transports: []strategy.DeviceTransport{{StrategyID: cast.ID(), Name: "cast", Endpoint: "192.0.2.24:8009"}}})
	_, err := service.DiscoverDevices(t.Context(), "google-tv", id)
	require.ErrorIs(t, err, ErrDeviceTargetUnavailable)
	row, found := service.devices.Get(id)
	require.True(t, found)
	require.Equal(t, "other", row.HostNodeID)
	require.Equal(t, "192.0.2.24:8009", row.Transports[0].Endpoint)
}
