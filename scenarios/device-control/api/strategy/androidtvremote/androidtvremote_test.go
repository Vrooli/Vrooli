package androidtvremote

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"

	"device-control/strategy"

	"github.com/stretchr/testify/require"
)

type fakeClient struct {
	keys  []string
	texts []string
	media []strategy.MediaCommand
	state strategy.DeviceState
}

type directionalFakeClient struct {
	fakeClient
	directions []string
	errOn      string
	disconnect chan error
}

func (f *directionalFakeClient) KeyDirection(_ context.Context, key, direction string) error {
	f.directions = append(f.directions, key+":"+direction)
	if f.errOn == key+":"+direction {
		return errors.New("fixture transport error")
	}
	return nil
}

func (f *directionalFakeClient) WaitDisconnect(ctx context.Context) error {
	if f.disconnect == nil {
		<-ctx.Done()
		return ctx.Err()
	}
	select {
	case err := <-f.disconnect:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (f *fakeClient) Key(_ context.Context, key string) error {
	f.keys = append(f.keys, key)
	return nil
}

func (f *fakeClient) Text(_ context.Context, text string) error {
	f.texts = append(f.texts, text)
	return nil
}

func (f *fakeClient) Media(_ context.Context, command strategy.MediaCommand) error {
	f.media = append(f.media, command)
	return nil
}

func TestInspectTVHardwareReportsDiscoveryIdentityAndRemoteLimits(t *testing.T) {
	remote := New(WithDevices(Device{
		Serial: "hisense-serial", Name: "Hisense Living Room", Model: "55U8N",
		Endpoint: "192.0.2.20:6466",
	}))
	bound := remote.ForObservedDevice("hisense-serial", "192.0.2.20:6466").(*Strategy)
	inspection, err := bound.InspectTVHardware(context.Background())
	require.NoError(t, err)
	require.Equal(t, "Hisense Living Room", inspection.FriendlyName.Value)
	require.Equal(t, strategy.HardwareFactObserved, inspection.FriendlyName.Status)
	require.Equal(t, strategy.HardwareFactUnknown, inspection.Brand.Status, "a friendly name does not establish manufacturer")
	require.Equal(t, "55U8N", inspection.Model.Value)
	require.Equal(t, strategy.HardwareFactObserved, inspection.Model.Status)
	require.Equal(t, "android-tv-remote discovery model", inspection.Model.EvidenceSource)
	require.Empty(t, inspection.Inputs)
	require.Equal(t, strategy.HardwareFactUnsupported, inspection.InputEnumeration.Status)
	require.Equal(t, strategy.HardwareFactUnsupported, inspection.CEC.Status)
	require.Equal(t, strategy.HardwareFactUnsupported, inspection.CapturePaths[1].Status)
	require.Contains(t, inspection.CapturePaths[1].Reason, "external HDMI")
}

func TestInspectTVHardwareUnknownWhenDiscoveryOmitsModel(t *testing.T) {
	remote := New(WithDevices(Device{Serial: "hisense-serial", Name: "Hisense", Endpoint: "192.0.2.20:6466"}))
	bound := remote.ForObservedDevice("hisense-serial", "192.0.2.20:6466").(*Strategy)
	inspection, err := bound.InspectTVHardware(context.Background())
	require.NoError(t, err)
	require.Equal(t, strategy.HardwareFactUnknown, inspection.Model.Status)
	require.Empty(t, inspection.Model.Value)
}

func (f *fakeClient) ReadRemoteVolumeState(context.Context) (strategy.DeviceState, error) {
	return f.state, nil
}

func TestControllerStateUsesExplicitRemoteKeyPressAndRelease(t *testing.T) {
	client := &directionalFakeClient{}
	remote := New(WithClient(client))
	require.NoError(t, remote.SetControllerState(context.Background(), strategy.ControllerState{Buttons: []string{"DPAD_UP", "BACK"}}))
	require.NoError(t, remote.SetControllerState(context.Background(), strategy.ControllerState{Buttons: []string{"BACK"}}))
	require.NoError(t, remote.SetControllerState(context.Background(), strategy.ControllerState{}))
	require.NoError(t, remote.SetControllerState(context.Background(), strategy.ControllerState{}), "neutral release is idempotent")
	require.Equal(t, []string{
		"BACK:START_LONG", "DPAD_UP:START_LONG",
		"DPAD_UP:END_LONG", "BACK:END_LONG",
	}, client.directions)
}

func TestControllerStateFailsClosedForAxesAndUnknownButtons(t *testing.T) {
	client := &directionalFakeClient{}
	remote := New(WithClient(client))
	err := remote.SetControllerState(context.Background(), strategy.ControllerState{Axes: []strategy.ControllerAxis{{Name: "left-x", Value: .5}}})
	require.ErrorContains(t, err, "analog axes")
	err = remote.SetControllerState(context.Background(), strategy.ControllerState{Buttons: []string{"BUTTON_A"}})
	require.ErrorContains(t, err, "unavailable")
	require.Empty(t, client.directions, "unsupported inputs must not reach the protocol")
}

func TestControllerStateAttemptsNeutralReleaseAfterStartAcknowledgementFailure(t *testing.T) {
	client := &directionalFakeClient{errOn: "DPAD_RIGHT:START_LONG"}
	remote := New(WithClient(client))
	err := remote.SetControllerState(context.Background(), strategy.ControllerState{Buttons: []string{"DPAD_RIGHT"}})
	require.ErrorContains(t, err, "fixture transport error")
	require.Equal(t, []string{"DPAD_RIGHT:START_LONG", "DPAD_RIGHT:END_LONG"}, client.directions)
	client.errOn = ""
	require.NoError(t, remote.SetControllerState(context.Background(), strategy.ControllerState{}), "a later cleanup may retry after an uncertain write")
	require.Equal(t, []string{"DPAD_RIGHT:START_LONG", "DPAD_RIGHT:END_LONG"}, client.directions)
}

func TestControllerStateReleasesAfterTransportDisconnectAndOnClose(t *testing.T) {
	client := &directionalFakeClient{disconnect: make(chan error, 1)}
	remote := New(WithClient(client))
	require.NoError(t, remote.SetControllerState(context.Background(), strategy.ControllerState{Buttons: []string{"DPAD_LEFT"}}))
	disconnected := make(chan error, 1)
	go func() { disconnected <- remote.WaitControllerDisconnect(context.Background()) }()
	client.disconnect <- errors.New("fixture connection closed")
	require.ErrorContains(t, <-disconnected, "fixture connection closed")
	require.NoError(t, remote.SetControllerState(context.Background(), strategy.ControllerState{}))
	require.Equal(t, []string{"DPAD_LEFT:START_LONG", "DPAD_LEFT:END_LONG"}, client.directions)

	require.NoError(t, remote.SetControllerState(context.Background(), strategy.ControllerState{Buttons: []string{"DPAD_RIGHT"}}))
	require.NoError(t, remote.Close(), "closing an adapter releases any acknowledged held key")
	require.Equal(t, []string{"DPAD_LEFT:START_LONG", "DPAD_LEFT:END_LONG", "DPAD_RIGHT:START_LONG", "DPAD_RIGHT:END_LONG"}, client.directions)
}

type fakePairingClient struct {
	serial string
	pin    string
}

type fakePairingSession struct {
	pin    string
	closed bool
}

func (f *fakePairingSession) Complete(_ context.Context, pin string) ([]byte, error) {
	f.pin = pin
	return []byte("fixture-certificate"), nil
}

func (f *fakePairingSession) Close() error {
	f.closed = true
	return nil
}

type fakeInteractivePairingClient struct{ session *fakePairingSession }

func (f *fakeInteractivePairingClient) Pair(context.Context, Device, string) ([]byte, error) {
	return nil, nil
}

func (f *fakeInteractivePairingClient) Begin(context.Context, Device) (PairingSession, error) {
	f.session = &fakePairingSession{}
	return f.session, nil
}

func (f *fakePairingClient) Pair(_ context.Context, device Device, pin string) ([]byte, error) {
	f.serial, f.pin = device.Serial, pin
	return []byte("fixture-certificate"), nil
}

type fakeCertificateStore struct {
	serial      string
	certificate []byte
}

type fixtureDiscovery []Device

func (f fixtureDiscovery) DiscoverMDNS(context.Context) ([]Device, error) {
	return append([]Device(nil), f...), nil
}

func (f *fakeCertificateStore) SavePairingCertificate(_ context.Context, serial string, certificate []byte) error {
	f.serial, f.certificate = serial, append([]byte(nil), certificate...)
	return nil
}

func (f *fakeCertificateStore) LoadPairingCertificate(_ context.Context, serial string) ([]byte, error) {
	if serial != f.serial {
		return nil, errors.New("pairing unavailable for fixture serial")
	}
	return f.certificate, nil
}

func TestFixtureGoogleTVUsesStableSerialAndTypedCommands(t *testing.T) {
	client := &fakeClient{}
	s := New(WithDevices(Device{Serial: "google-tv-serial", Name: "Living Room TV", Endpoint: "tv.local:6466"}), WithClient(client))
	devices, err := s.Enumerate(context.Background())
	require.NoError(t, err)
	require.Equal(t, "android-tv:google-tv-serial", devices[0].ID)
	// A serial-like value without an explicit accepted claim is only a
	// transport selector; it must not become durable identity evidence.
	require.Empty(t, devices[0].IdentityKey)
	require.NoError(t, s.ForDevice("google-tv-serial").(interface {
		Actuate(context.Context, strategy.Actuation) error
	}).Actuate(context.Background(), strategy.Actuation{Key: &strategy.KeyEvent{Key: "DPAD_CENTER"}}))
	require.NoError(t, s.ForDevice("google-tv-serial").(interface {
		Actuate(context.Context, strategy.Actuation) error
	}).Actuate(context.Background(), strategy.Actuation{Text: "hello TV"}))
	require.NoError(t, s.ControlMedia(context.Background(), strategy.MediaCommand{Action: "play", CausationID: "cause-1"}))
	require.Equal(t, []string{"DPAD_CENTER"}, client.keys)
	require.Equal(t, []string{"hello TV"}, client.texts)
	require.Equal(t, "cause-1", client.media[0].CausationID)
	declaration, err := s.Describe(context.Background())
	require.NoError(t, err)
	require.Equal(t, strategy.StatusUnavailable, declaration.Capabilities[strategy.CapScreenshot].Status)
	require.Equal(t, strategy.StatusAvailable, declaration.Capabilities[strategy.CapControllerState].Status)
	require.Contains(t, declaration.Capabilities[strategy.CapControllerState].Reason, "analog axes are unsupported")
	profile := declaration.Capabilities[strategy.CapControllerState].ControllerProfile
	require.NotNil(t, profile)
	require.True(t, profile.SimultaneousButtons)
	require.Empty(t, profile.Axes, "Android TV Remote is digital only")
	require.Equal(t, 8, profile.MaxSimultaneousButtons)
	require.Equal(t, "DPAD_UP", profile.Buttons[0].Name)
	require.Contains(t, profile.Buttons[0].Aliases, "UP")
	require.Contains(t, strategy.StepKinds(declaration), "media-play")
}

func TestAndroidTVRemoteReadsPhysicalVolumeStateWhenClientProvidesIt(t *testing.T) {
	client := &fakeClient{state: strategy.DeviceState{Properties: map[string]strategy.PropertyValue{
		"volume": {Value: 0.65, Status: strategy.StatusAvailable, StateDomain: "physical_output"},
		"muted":  {Value: false, Status: strategy.StatusAvailable, StateDomain: "physical_output_mute"},
	}}}
	state, err := New(WithClient(client)).ReadState(context.Background())
	require.NoError(t, err)
	require.Equal(t, 0.65, state.Properties["volume"].Value)
	require.Equal(t, "physical_output", state.Properties["volume"].StateDomain)
	require.Equal(t, false, state.Properties["muted"].Value)
}

func TestPairPerformsProtocolExchangeAndPersistsCertificate(t *testing.T) {
	pairing := &fakePairingClient{}
	store := &fakeCertificateStore{}
	s := New(WithDevices(Device{Serial: "tv-serial", Endpoint: "tv.local:6466"}), WithPairingClient(pairing), WithPairingStore(store))
	result, err := s.ForDevice("tv-serial").(strategy.Pairer).Pair(context.Background(), strategy.PairRequest{Secret: []byte("123456")})
	require.NoError(t, err)
	require.Equal(t, "paired", result.Outcome)
	require.Equal(t, "tv-serial", pairing.serial)
	require.Equal(t, "123456", pairing.pin)
	require.Equal(t, "tv-serial", store.serial)
	require.Equal(t, []byte("fixture-certificate"), store.certificate)
}

func TestInteractivePairingBeginsBeforePINAndCompletesSession(t *testing.T) {
	pairing := &fakeInteractivePairingClient{}
	store := &fakeCertificateStore{}
	s := New(WithDevices(Device{Serial: "tv-serial", Endpoint: "tv.local:6466"}), WithPairingClient(pairing), WithPairingStore(store))
	scoped := s.ForDevice("tv-serial").(*Strategy)
	session, err := scoped.BeginPairing(context.Background())
	require.NoError(t, err)
	require.NotNil(t, pairing.session)
	require.Empty(t, pairing.session.pin, "the PIN must not be consumed during handshake startup")

	result, err := scoped.CompletePairing(context.Background(), session, []byte("123456"))
	require.NoError(t, err)
	require.Equal(t, "paired", result.Outcome)
	require.Equal(t, "123456", pairing.session.pin)
	require.True(t, pairing.session.closed)
	require.Equal(t, "tv-serial", store.serial)
}

func TestAndroidTVRemoteConformanceRequiresSecretSafePairer(t *testing.T) {
	report := strategy.Verify(context.Background(), New(WithClient(&fakeClient{})))
	require.Empty(t, report.Failed)
	require.Contains(t, report.Passed, "pairing")
	require.Equal(t, strategy.StatusUnavailable, reportStatus(New(), strategy.CapScreenshot))
}

func TestUnboundAndroidTVRemoteConformanceUsesNonNetworkTarget(t *testing.T) {
	report := strategy.Verify(context.Background(), New())
	require.Empty(t, report.Failed)
	require.Contains(t, report.Passed, "actuate-interface")
}

func TestAndroidTVRemoteDiscoveryFormatsIPv6Endpoints(t *testing.T) {
	endpoint := formatEndpoint(net.ParseIP("fe80::1"), 6466)
	if endpoint != "[fe80::1]:6466" {
		t.Fatalf("net.JoinHostPort() = %q, want bracketed IPv6 endpoint", endpoint)
	}
	require.Equal(t, "[fe80::1%enp0s31f6]:6466", formatEndpointForInterface(net.ParseIP("fe80::1"), 6466, "enp0s31f6"))
}

func TestEndpointScopedRestoredPairingFallsBackToDurableSerial(t *testing.T) {
	s := New(WithDiscovery(fixtureDiscovery{
		{Serial: "tv-serial", Endpoint: "fresh-tv.local:6466"},
	})).ForDevice("tv-serial").(*Strategy)
	s = s.ForEndpoint("stale-tv.local:6466").(*Strategy)

	target, err := s.targetDevice(context.Background())
	require.NoError(t, err)
	require.Equal(t, "tv-serial", target.Serial)
	require.Equal(t, "fresh-tv.local:6466", target.Endpoint)
}

func TestRemotePairingTargetPreservesLegacyAndUnknownDiscovery(t *testing.T) {
	const serial = "fixture-remote"
	const oldEndpoint = "old-tv.local:6466"
	const freshEndpoint = "fresh-tv.local:6466"
	for _, test := range []struct {
		name          string
		peerKeySHA256 string
		observed      bool
		wantEndpoint  string
	}{
		{name: "pinned observation skips discovery", peerKeySHA256: strings.Repeat("a", 64), observed: true, wantEndpoint: oldEndpoint},
		{name: "legacy observed route re-resolves the exact serial", observed: true, wantEndpoint: freshEndpoint},
		{name: "pinned pairing without observation discovers", peerKeySHA256: strings.Repeat("a", 64), wantEndpoint: freshEndpoint},
	} {
		t.Run(test.name, func(t *testing.T) {
			encoded, err := encodeCertificateBundle(certificateBundle{
				Certificate: "fixture certificate", PrivateKey: "fixture key", PeerKeySHA256: test.peerKeySHA256,
			})
			require.NoError(t, err)
			store := &fakeCertificateStore{serial: serial, certificate: encoded}
			base := New(WithDiscovery(fixtureDiscovery{
				{Serial: "other-remote", Endpoint: oldEndpoint},
				{Serial: serial, Endpoint: freshEndpoint},
			}))
			var scoped strategy.Strategy
			if test.observed {
				scoped = base.ForObservedDevice(serial, oldEndpoint)
			} else {
				scoped = base.ForDevice(serial)
			}
			endpoint, pairing, err := scoped.(*Strategy).pairedTarget(context.Background(), store)
			require.NoError(t, err)
			require.Equal(t, test.wantEndpoint, endpoint)
			require.Equal(t, test.peerKeySHA256, pairing.PeerKeySHA256)
		})
	}
}

func reportStatus(s *Strategy, capability string) string {
	declaration, _ := s.Describe(context.Background())
	return declaration.Capabilities[capability].Status
}
