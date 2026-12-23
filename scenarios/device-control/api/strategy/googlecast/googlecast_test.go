package googlecast

import (
	"context"
	"net"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/discovery"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type fixtureClient struct {
	status ReceiverStatus
	volume float64
	muted  bool
}

func (f *fixtureClient) Status(context.Context) (ReceiverStatus, error) { return f.status, nil }
func (f *fixtureClient) SetVolume(_ context.Context, value float64) error {
	f.volume = value
	return nil
}

func (f *fixtureClient) SetMuted(_ context.Context, value bool) error {
	f.muted = value
	return nil
}
func (f *fixtureClient) Launch(context.Context, string) error    { return nil }
func (f *fixtureClient) Observe(context.Context, Observer) error { return nil }
func (f *fixtureClient) Close() error                            { return nil }

func TestGoogleCastDeclaresStateBearingPropertiesAndReadsThem(t *testing.T) {
	client := &fixtureClient{status: ReceiverStatus{Application: "YouTube", PlayerState: "PLAYING", Volume: 0.4, VolumePresent: true, Muted: false, MutedPresent: true}}
	s := New(WithClient(client), WithDevices(Device{ID: "cast-1", IdentityKey: "cast-1", Endpoint: "192.168.1.42:8009"}))
	declaration, err := s.Describe(context.Background())
	require.NoError(t, err)
	require.Equal(t, strategy.StatusAvailable, declaration.Capabilities[strategy.CapProperty].Status)
	require.Equal(t, strategy.StatusUnavailable, declaration.Capabilities[strategy.CapInput].Status)
	require.Equal(t, "push", declaration.StateObservation.Mode)
	require.NotEmpty(t, declaration.Properties)

	state, err := s.ReadState(context.Background())
	require.NoError(t, err)
	require.Equal(t, "YouTube", state.Properties["application"].Value)
	require.Equal(t, 0.4, state.Properties["volume"].Value)
	require.Equal(t, false, state.Properties["muted"].Value)
	require.Equal(t, "receiver_volume", state.Properties["volume"].StateDomain)
	require.Equal(t, "receiver_mute", state.Properties["muted"].StateDomain)
	require.NotContains(t, state.Properties, "input")
	require.NotContains(t, state.Properties, "power")
	require.Equal(t, "Cast receiver status does not report an input source", state.Unavailable["input"])
	require.Equal(t, "Cast receiver status does not expose physical display power state", state.Unavailable["power"])
	require.Equal(t, "Cast reports receiver volume, not the physical output volume", state.Unavailable["physical_output_volume"])
	require.NoError(t, s.SetProperty(context.Background(), strategy.PropertySet{Name: "volume", Value: 0.7}))
	require.Equal(t, 0.7, client.volume)
	require.Error(t, s.ControlMedia(context.Background(), strategy.MediaCommand{Action: "pause"}))
}

func TestGoogleCastConformanceCoversFramelessStateAndMediaTransport(t *testing.T) {
	client := &fixtureClient{}
	report := strategy.Verify(context.Background(), New(WithClient(client)))
	require.Empty(t, report.Failed)
	require.Contains(t, report.Passed, "screenless-floor")
	require.Contains(t, report.Passed, "state-reader")
	require.Contains(t, report.Passed, "state-observation")
	require.Contains(t, report.Passed, "media")
	require.Contains(t, report.Passed, "property")
}

func TestStatusDiffPublishesOnlyChangedAttributes(t *testing.T) {
	var events []strategy.StateChangeEvent
	emitStatusDiff(ReceiverStatus{Application: "YouTube", PlayerState: "PLAYING", Volume: 0.4, Muted: false}, ReceiverStatus{Application: "Netflix", PlayerState: "PLAYING", Volume: 0.6, Muted: false}, func(event strategy.StateChangeEvent) {
		events = append(events, event)
	})
	require.Len(t, events, 2)
	require.ElementsMatch(t, []string{"volume", "application"}, []string{events[0].Attribute, events[1].Attribute})
	for _, event := range events {
		require.Equal(t, strategy.StateBearing, event.StateClass)
		require.NotEqual(t, event.OldValue, event.NewValue)
	}
}

func TestGoogleCastEnumerationPreservesHardwareIdentity(t *testing.T) {
	s := New(WithDiscovery(fixtureDiscovery{devices: []Device{{ID: "cast-1", IdentityKey: "bt-1", Name: "Living Room", Endpoint: "192.168.1.42:8009"}}}))
	devices, err := s.Enumerate(context.Background())
	require.NoError(t, err)
	require.Len(t, devices, 1)
	require.Equal(t, "bt-1", devices[0].IdentityKey)
	require.Equal(t, "google-cast:bt-1", devices[0].ID)
}

type fixtureDiscovery struct{ devices []Device }

func (f fixtureDiscovery) DiscoverCast(context.Context) ([]Device, error) { return f.devices, nil }

func TestCastReceiverCommandsUseTypedProperties(t *testing.T) {
	client := &fixtureClient{}
	s := New(WithClient(client))
	require.NoError(t, s.ControlMedia(t.Context(), strategy.MediaCommand{Action: "volume-set", Value: 0.34}))
	require.Equal(t, 0.34, client.volume)
	require.NoError(t, s.ControlMedia(t.Context(), strategy.MediaCommand{Action: "mute"}))
	require.True(t, client.muted)
	require.NoError(t, s.ControlMedia(t.Context(), strategy.MediaCommand{Action: "mute", Value: false}))
	require.False(t, client.muted)
	require.Error(t, s.ControlMedia(t.Context(), strategy.MediaCommand{Action: "volume-set", Value: 1.5}))
	require.Equal(t, 0.34, client.volume)
	require.Error(t, s.ControlMedia(t.Context(), strategy.MediaCommand{Action: "play"}))
}

func TestCastDiscoveryTreatsDualStackAsOneReceiver(t *testing.T) {
	records := []discovery.ServiceInstance{
		{Instance: "speaker", Interface: "lan0", Port: 8009, Addrs: []net.IP{net.ParseIP("fe80::9"), net.ParseIP("2001:db8::1"), net.ParseIP("192.0.2.4")}, TXT: map[string]string{"id": "speaker", "fn": "Kitchen"}},
		{Instance: "missing-id", Port: 8009, Addrs: []net.IP{net.ParseIP("192.0.2.5")}},
	}
	found, err := services(records)
	require.NoError(t, err)
	require.Len(t, found, 1)
	require.Equal(t, "google-cast:speaker", found[0].InventoryID())
	require.Equal(t, "192.0.2.4:8009", found[0].Endpoint)
	require.Equal(t, []string{"[2001:db8::1]:8009", "[fe80::9%lan0]:8009"}, found[0].alternatives)
	duplicate := found[0]
	duplicate.Endpoint = "192.0.2.1:8009"
	client := &fixtureClient{}
	_, err = New(WithDevices(found[0], duplicate), WithClient(client)).ForDevice("speaker").(strategy.Enumerator).Enumerate(t.Context())
	require.ErrorContains(t, err, "multiple Cast services")
}

func TestObservedDevicesDeclareCastClass(t *testing.T) {
	speaker := Device{IdentityKey: "speaker", Name: "Bedroom", Model: "Nest Mini", Endpoint: "192.0.2.2:8009"}
	if got := speaker.observed(strategy.StatusAvailable).DeviceClass; got != strategy.ClassSpeaker {
		t.Fatalf("speaker class = %q, want %q", got, strategy.ClassSpeaker)
	}
	tv := Device{IdentityKey: "tv", Name: "Living room", Model: "Chromecast", Endpoint: "192.0.2.3:8009"}
	if got := tv.observed(strategy.StatusAvailable).DeviceClass; got != strategy.ClassTV {
		t.Fatalf("tv class = %q, want %q", got, strategy.ClassTV)
	}
}
