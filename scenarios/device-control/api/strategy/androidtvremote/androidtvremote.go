// Package androidtvremote provides the Google TV / Android TV Remote
// transport. The protocol client is injected so discovery, pairing, and
// command handling can be tested from recorded fixtures without a television.
package androidtvremote

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vrooli/platform-go/substrate"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/discovery"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type Device struct {
	Serial       string
	Name         string
	Model        string
	Endpoint     string
	IdentityKey  string
	IdentityKind string
	Service      string
	Address      string
	Port         int
	TXT          map[string]string
}

type Client interface {
	Key(context.Context, string) error
	Media(context.Context, strategy.MediaCommand) error
}

// DirectionalKeyClient supports the Android TV Remote protocol's explicit
// long-press start/end messages. Ordinary Client.Key remains a short press.
type DirectionalKeyClient interface {
	KeyDirection(context.Context, string, string) error
}

type controllerDisconnectClient interface {
	WaitDisconnect(context.Context) error
}

type conformanceClient struct{}

func (conformanceClient) Key(context.Context, string) error                  { return nil }
func (conformanceClient) Media(context.Context, strategy.MediaCommand) error { return nil }

// PairingClient opens the Android TV Remote exchange through its prompt.
// The protocol session returns certificate material only to this adapter.
type PairingClient interface {
	Begin(context.Context, Device) (PairingSession, error)
}

type PairingSession interface {
	Complete(context.Context, string) ([]byte, error)
	Close() error
}

type TextClient interface {
	Text(context.Context, string) error
}

type CertificateStore interface {
	CertificateLoader
	HasPairingCertificate(context.Context, string) bool
	SavePairingCertificate(context.Context, string, []byte) error
}

type CertificateLoader interface {
	LoadPairingCertificate(context.Context, string) ([]byte, error)
}

type Discovery interface {
	DiscoverMDNS(context.Context) ([]Device, error)
}

type Strategy struct {
	devices         []Device
	serial          string
	endpoint        string
	observedTarget  bool
	client          Client
	pairing         PairingClient
	pairings        CertificateStore
	discover        Discovery
	controllerState *controllerStateTracker
}

var _ strategy.TVHardwareInspector = (*Strategy)(nil)

type controllerStateTracker struct {
	mu      sync.Mutex
	pressed map[string]string
}

type Option func(*Strategy)

func WithDevices(devices ...Device) Option {
	return func(s *Strategy) { s.devices = append([]Device(nil), devices...) }
}
func WithClient(client Client) Option { return func(s *Strategy) { s.client = client } }
func WithPairingClient(client PairingClient) Option {
	return func(s *Strategy) { s.pairing = client }
}

func WithPairingStore(store CertificateStore) Option {
	return func(s *Strategy) { s.pairings = store }
}

func WithDiscovery(discovery Discovery) Option {
	return func(s *Strategy) { s.discover = discovery }
}

func New(options ...Option) *Strategy {
	s := &Strategy{controllerState: &controllerStateTracker{pressed: map[string]string{}}}
	for _, option := range options {
		option(s)
	}
	return s
}

func (s *Strategy) ID() string { return "android-tv-remote" }

// Profile declares the Android TV topology: the android platform, the google-tv
// discovery scope, and the tv class.
func (s *Strategy) Profile() strategy.Profile {
	return strategy.Profile{
		Platform:        strategy.PlatformAndroid,
		DeviceClasses:   []string{strategy.ClassTV},
		DiscoveryScopes: []string{strategy.ScopeGoogleTV},
		TransportKind:   strategy.TransportKindTVRemote,
		TransportRoles:  []string{strategy.TransportRoleInput, strategy.TransportRoleMedia, strategy.TransportRoleState, strategy.TransportRoleController, strategy.TransportRolePairing},
		Guidance: []strategy.GuidanceRef{
			{Title: "Connect and authorize an Android device", Path: "docs/guides/connecting-a-device.md", Kind: strategy.GuidanceGuide},
			{Title: "Device Control capabilities", Path: "docs/reference/capabilities.md", Kind: strategy.GuidanceReference},
		},
	}
}

// InspectTVHardware reports only identity fields supplied by the current
// Android TV Remote discovery result. The Remote protocol does not expose TV
// input inventory, CEC state, vendor services, or screen pixels; these remain
// explicitly unsupported through this transport rather than inferred from
// the device name or model.
func (s *Strategy) InspectTVHardware(ctx context.Context) (strategy.TVHardwareInspection, error) {
	target, err := s.targetDevice(ctx)
	if err != nil {
		return strategy.TVHardwareInspection{}, err
	}
	now := time.Now().UTC()
	inspection := strategy.TVHardwareInspection{
		ObservedAt:   now,
		FriendlyName: remoteIdentityFact(target.Name, "android-tv-remote discovery name"),
		Brand: strategy.HardwareFact{Status: strategy.HardwareFactUnknown,
			EvidenceSource: "android-tv-remote discovery", Reason: "Remote discovery name is a friendly label and does not establish manufacturer"},
		Model:  remoteIdentityFact(target.Model, "android-tv-remote discovery model"),
		Device: remoteIdentityFact(target.Serial, "android-tv-remote discovery serial"),
		AndroidRelease: strategy.HardwareFact{Status: strategy.HardwareFactUnknown,
			EvidenceSource: "android-tv-remote discovery", Reason: "protocol does not report Android release"},
		Firmware: strategy.HardwareFact{Status: strategy.HardwareFactUnknown,
			EvidenceSource: "android-tv-remote discovery", Reason: "protocol does not report firmware"},
		InputEnumeration: remoteUnsupportedFact("Android TV Remote does not enumerate TV inputs"),
		CurrentInput:     remoteUnsupportedFact("Android TV Remote does not report the active TV input"),
		ActiveSource:     remoteUnsupportedFact("Android TV Remote does not report HDMI active-source state"),
		CEC:              remoteUnsupportedFact("Android TV Remote does not expose CEC controls or state"),
		VendorServices:   remoteUnsupportedFact("Android TV Remote does not enumerate system or vendor services"),
		CapturePaths: []strategy.HardwareFact{
			remoteUnsupportedFact("Android TV Remote does not expose Android display capture"),
			remoteUnsupportedFact("Android TV Remote does not expose external HDMI source pixels"),
		},
	}
	return inspection, nil
}

func remoteIdentityFact(value, source string) strategy.HardwareFact {
	value = strings.TrimSpace(value)
	if value == "" {
		return strategy.HardwareFact{Status: strategy.HardwareFactUnknown, EvidenceSource: source, Reason: "discovery did not provide this identity field"}
	}
	return strategy.HardwareFact{Status: strategy.HardwareFactObserved, Value: value, EvidenceSource: source}
}

func remoteUnsupportedFact(reason string) strategy.HardwareFact {
	return strategy.HardwareFact{Status: strategy.HardwareFactUnsupported, EvidenceSource: "android-tv-remote protocol", Reason: reason}
}

// ConformanceTarget prevents the generic contract suite from sending a key
// to an unbound production strategy. Live actuation always uses a device-
// scoped strategy and never calls this fixture seam.
func (s *Strategy) ConformanceTarget() strategy.Strategy {
	clone := *s
	clone.client = conformanceClient{}
	clone.controllerState = &controllerStateTracker{pressed: map[string]string{}}
	return &clone
}

// SetCertificateStore connects the strategy to the credential authority owned
// by device-control. The strategy stores a certificate bundle as opaque bytes;
// it never persists private material in its own database or declarations.
func (s *Strategy) SetCertificateStore(store CertificateStore) { s.pairings = store }

// SetPairingCredentialStore implements the protocol-neutral credential-owner
// injection point used by the control-plane composition root.
func (s *Strategy) SetPairingCredentialStore(store strategy.PairingCertificateStore) {
	s.pairings = store
}

func (s *Strategy) IsPaired(ctx context.Context, serial string) bool {
	if s.client != nil {
		return true
	}
	return s.pairings != nil && s.pairings.HasPairingCertificate(ctx, strings.TrimSpace(serial))
}

func (s *Strategy) Describe(context.Context) (strategy.Declaration, error) {
	zero, one := 0.0, 1.0
	return strategy.Declaration{
		StrategyID: s.ID(), Description: "Google TV / Android TV Remote transport", Status: strategy.StatusAvailable,
		Operations: []string{"play", "pause", "stop", "next", "previous", "volume-up", "volume-down", "mute"},
		Substrates: []string{string(substrate.Native)}, Promotable: true, EvidenceClass: "transport-fixture",
		Capabilities: map[string]strategy.Capability{
			strategy.CapInput: {
				Name: strategy.CapInput, Status: strategy.StatusAvailable, InputSteps: []string{"key", "text"},
				StateClass: strategy.EventBearing, ProbeEvidence: "Android TV Remote key transport",
				KeySupport: &strategy.KeySupport{
					Mode:          "exact",
					AllowsNumeric: true,
					Keys: []string{
						"HOME", "BACK", "DPAD_UP", "DPAD_DOWN", "DPAD_LEFT", "DPAD_RIGHT", "DPAD_CENTER",
						"VOLUME_UP", "VOLUME_DOWN", "POWER", "VOLUME_MUTE", "MEDIA_PLAY_PAUSE", "MEDIA_STOP",
						"MEDIA_NEXT", "MEDIA_PREVIOUS", "MEDIA_PLAY", "MEDIA_PAUSE", "ENTER", "DEL", "SPACE",
						"MENU", "SEARCH",
					},
					Note: "Android TV Remote v2 exposes the navigation, media and remote control keys; it has no Tab, PageUp, PageDown, End or forward-delete key",
				},
			},
			strategy.CapControllerState: {Name: strategy.CapControllerState, Status: strategy.StatusAvailable, Reason: "digital D-pad and navigation buttons support explicit press/release; analog axes are unsupported", NextAction: "Use an authorized bridge for analog axes", ProbeEvidence: "Android TV Remote v2 RemoteKeyInject START_LONG/END_LONG directions", ControllerProfile: controllerProfile()},
			strategy.CapMedia:           {Name: strategy.CapMedia, Status: strategy.StatusAvailable, StateClass: strategy.EventBearing, ProbeEvidence: "Android TV Remote media transport"},
			strategy.CapPairing:         {Name: strategy.CapPairing, Status: strategy.StatusAvailable, StateClass: strategy.EventBearing, ProbeEvidence: "Android TV Remote pairing-code/certificate exchange"},
			strategy.CapScreenshot:      {Name: strategy.CapScreenshot, Status: strategy.StatusUnavailable, Reason: "Android TV Remote does not expose a screen capture modality"},
			strategy.CapSemanticTree:    {Name: strategy.CapSemanticTree, Status: strategy.StatusUnavailable, Reason: "Android TV Remote does not expose a view hierarchy"},
		},
		Properties: []strategy.PropertyDescriptor{
			{Name: "volume", ValueType: "number", Writable: false, Minimum: &zero, Maximum: &one, StateClass: strategy.StateBearing, StateDomain: "physical_output"},
			{Name: "muted", ValueType: "boolean", Writable: false, StateClass: strategy.StateBearing, StateDomain: "physical_output_mute"},
		},
	}, nil
}

func (s *Strategy) Enumerate(ctx context.Context) ([]strategy.Device, error) {
	devices, err := s.discoveredDevices(ctx)
	if err != nil {
		return nil, err
	}
	out := toDevices(devices)
	for i := range out {
		if !s.IsPaired(ctx, out[i].Serial) {
			out[i].Health = strategy.StatusUnavailable
			out[i].HealthReason = "pairing_required"
		}
	}
	return out, nil
}

func (s *Strategy) DiscoverMDNS(ctx context.Context) ([]Device, error) {
	return s.discoveredDevices(ctx)
}

// DiscoveredServiceTypes returns the mDNS service names this adapter answers.
func (s *Strategy) DiscoveredServiceTypes() []string {
	return append([]string(nil), discovery.AndroidTVRemoteServices...)
}

// DiscoverTargets implements strategy.ServiceDiscoverer.
func (s *Strategy) DiscoverTargets(ctx context.Context) ([]strategy.DiscoveredTarget, error) {
	devices, err := s.discoveredDevices(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]strategy.DiscoveredTarget, 0, len(devices))
	for _, device := range devices {
		out = append(out, strategy.DiscoveredTarget{
			ID: device.InventoryID(), Serial: device.Serial, Name: device.Name, Model: device.Model,
			Endpoint: device.Endpoint, Address: device.Address, Service: device.Service, Port: device.Port,
			TXT: cloneTXT(device.TXT), IdentityKey: device.IdentityKey, IdentityKind: device.IdentityKind,
			Transport: "android-tv-remote", Paired: s.IsPaired(ctx, device.Serial),
			PairingAvailable: s.PairingAvailable(),
		})
	}
	return out, nil
}

// ScopePairingTarget implements strategy.PairingTargetScoper.
func (s *Strategy) ScopePairingTarget(target strategy.DiscoveredTarget) (strategy.Pairer, bool) {
	if strings.TrimSpace(target.Serial) == "" || strings.TrimSpace(target.Endpoint) == "" {
		return nil, false
	}
	device := Device{
		Serial: target.Serial, Name: target.Name, Model: target.Model, Endpoint: target.Endpoint,
		IdentityKey: target.IdentityKey, IdentityKind: target.IdentityKind, Service: target.Service,
		Address: target.Address, Port: target.Port, TXT: cloneTXT(target.TXT),
	}
	return s.ForPairing(device), true
}

func (s *Strategy) discoveredDevices(ctx context.Context) ([]Device, error) {
	if s.discover != nil {
		return s.discover.DiscoverMDNS(ctx)
	}
	if len(s.devices) > 0 {
		return append([]Device(nil), s.devices...), nil
	}
	return discoverMDNS(ctx)
}

func (d Device) InventoryID() string {
	id := strings.TrimSpace(d.IdentityKey)
	if id == "" {
		id = strings.TrimSpace(d.Serial)
	}
	return "android-tv:" + id
}

func (s *Strategy) PairingAvailable() bool { return s.pairings != nil }

// ForPairing pins the selected observation through the code exchange. The
// initial exchange has no stored certificate with which to verify a new peer.
func (s *Strategy) ForPairing(device Device) *Strategy {
	clone := *s
	clone.serial = strings.TrimSpace(device.Serial)
	clone.discover = nil
	clone.devices = []Device{device}
	return &clone
}

func (s *Strategy) ForDevice(serial string) strategy.Strategy {
	clone := *s
	clone.serial = strings.TrimSpace(serial)
	clone.observedTarget = false
	clone.controllerState = &controllerStateTracker{pressed: map[string]string{}}
	return &clone
}

// ForEndpoint binds a composed identity to the exact Remote service profile,
// avoiding any dependence on which transport supplied the canonical serial.
func (s *Strategy) ForEndpoint(endpoint string) strategy.Strategy {
	clone := *s
	clone.endpoint = strings.TrimSpace(endpoint)
	clone.observedTarget = false
	clone.controllerState = &controllerStateTracker{pressed: map[string]string{}}
	return &clone
}

// ForObservedDevice binds a Remote identity and endpoint from the same
// current Device Control observation. Only a pairing with a verified peer
// key can use that endpoint without another discovery.
// ScopeObservedDevice implements strategy.ObservedDeviceScoper.
func (s *Strategy) ScopeObservedDevice(serial, endpoint string) strategy.Strategy {
	return s.ForObservedDevice(serial, endpoint)
}

func (s *Strategy) ForObservedDevice(serial, endpoint string) strategy.Strategy {
	clone := *s
	clone.serial = strings.TrimSpace(serial)
	clone.endpoint = strings.TrimSpace(endpoint)
	clone.observedTarget = clone.serial != "" && clone.endpoint != ""
	clone.controllerState = &controllerStateTracker{pressed: map[string]string{}}
	return &clone
}

// PrepareLeaseEffect implements strategy.LeaseEffectPreparer with the
// interface return type, keeping PrepareLease concrete inside this package.
func (s *Strategy) PrepareLeaseEffect(ctx context.Context) (strategy.Strategy, string, error) {
	prepared, key, err := s.PrepareLease(ctx)
	if prepared == nil {
		return nil, key, err
	}
	return prepared, key, err
}

// PrepareLease binds the same observed endpoint and credential to both the
// reuse key and the client. Constructing the client does not dial the peer.
func (s *Strategy) PrepareLease(ctx context.Context) (*Strategy, string, error) {
	if s.client != nil || s.pairings == nil {
		return s, "", nil
	}
	endpoint, bundle, err := s.pairedTarget(ctx, s.pairings)
	if err != nil {
		return nil, "", err
	}
	client, err := newWireClient(endpoint, bundle)
	if err != nil {
		return nil, "", fmt.Errorf("prepare Android TV Remote transport: %w", err)
	}
	material := strings.Join([]string{
		strings.TrimSpace(s.serial),
		strings.TrimSpace(endpoint),
		bundle.Certificate,
		bundle.PrivateKey,
		strings.TrimSpace(bundle.PeerKeySHA256),
	}, "\x00")
	digest := sha256.Sum256([]byte(material))
	clone := *s
	clone.client = client
	return &clone, hex.EncodeToString(digest[:]), nil
}

func (s *Strategy) Actuate(ctx context.Context, event strategy.Actuation) error {
	client, err := s.ensureClient(ctx)
	if err != nil {
		return err
	}
	if event.Text != "" {
		textClient, ok := client.(TextClient)
		if !ok {
			return &strategy.UnsupportedCapabilityError{Capability: strategy.CapInput, Operation: "android-tv remote text input is unavailable"}
		}
		return textClient.Text(ctx, event.Text)
	}
	if event.Key == nil {
		return &strategy.UnsupportedCapabilityError{Capability: strategy.CapInput, Operation: "android-tv remote accepts key events only"}
	}
	return client.Key(ctx, event.Key.Key)
}

// SetControllerState replaces the remote's currently held digital buttons.
// Android TV Remote v2 exposes key start/end directions, but no analog axes;
// unsupported controls fail before any remote message is sent.
func (s *Strategy) SetControllerState(ctx context.Context, state strategy.ControllerState) error {
	if len(state.Axes) > 0 {
		return &strategy.UnsupportedCapabilityError{Capability: strategy.CapControllerState, Operation: "Android TV Remote does not expose analog axes"}
	}
	desired := make(map[string]string, len(state.Buttons))
	for _, button := range state.Buttons {
		key, ok := controllerButtonKey(button)
		if !ok {
			return &strategy.UnsupportedCapabilityError{Capability: strategy.CapControllerState, Operation: fmt.Sprintf("Android TV Remote controller button %q is unavailable", button)}
		}
		if _, duplicate := desired[key]; duplicate {
			return fmt.Errorf("controller buttons contain duplicate key %q", key)
		}
		desired[key] = key
	}
	if s.controllerState == nil {
		s.controllerState = &controllerStateTracker{pressed: map[string]string{}}
	}
	tracker := s.controllerState
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	client, err := s.ensureClient(ctx)
	if err != nil {
		return err
	}
	directional, ok := client.(DirectionalKeyClient)
	if !ok {
		return &strategy.UnsupportedCapabilityError{Capability: strategy.CapControllerState, Operation: "Android TV Remote client does not support explicit key start/end"}
	}
	if tracker.pressed == nil {
		tracker.pressed = map[string]string{}
	}
	for _, key := range sortedControllerKeys(tracker.pressed) {
		if _, keep := desired[key]; keep {
			continue
		}
		if err := directional.KeyDirection(ctx, key, "END_LONG"); err != nil {
			return s.releaseControllerKeys(ctx, directional, err)
		}
		delete(tracker.pressed, key)
	}
	for _, key := range sortedControllerKeys(desired) {
		if _, alreadyPressed := tracker.pressed[key]; alreadyPressed {
			continue
		}
		// Record before dispatch: the remote may have applied the start event
		// even when the transport reports a lost acknowledgement.
		tracker.pressed[key] = key
		if err := directional.KeyDirection(ctx, key, "START_LONG"); err != nil {
			return s.releaseControllerKeys(ctx, directional, err)
		}
	}
	return nil
}

// ControllerProfile describes the concrete Android TV Remote v2 controls.
// It deliberately publishes no axes: this transport has only digital keys.
func (s *Strategy) ControllerProfile() strategy.ControllerProfile {
	return *controllerProfile()
}

func controllerProfile() *strategy.ControllerProfile {
	return &strategy.ControllerProfile{
		Buttons: []strategy.ControllerButtonProfile{
			{Name: "DPAD_UP", Aliases: []string{"UP", "KEYCODE_UP", "KEYCODE_DPAD_UP"}},
			{Name: "DPAD_DOWN", Aliases: []string{"DOWN", "KEYCODE_DOWN", "KEYCODE_DPAD_DOWN"}},
			{Name: "DPAD_LEFT", Aliases: []string{"LEFT", "KEYCODE_LEFT", "KEYCODE_DPAD_LEFT"}},
			{Name: "DPAD_RIGHT", Aliases: []string{"RIGHT", "KEYCODE_RIGHT", "KEYCODE_DPAD_RIGHT"}},
			{Name: "DPAD_CENTER", Aliases: []string{"CENTER", "OK", "ENTER", "KEYCODE_CENTER", "KEYCODE_DPAD_CENTER", "KEYCODE_OK", "KEYCODE_ENTER"}},
			{Name: "BACK", Aliases: []string{"KEYCODE_BACK"}},
			{Name: "HOME", Aliases: []string{"KEYCODE_HOME"}},
			{Name: "MENU", Aliases: []string{"KEYCODE_MENU"}},
		},
		SimultaneousButtons:    true,
		MaxSimultaneousButtons: 8,
	}
}

func (s *Strategy) WaitControllerDisconnect(ctx context.Context) error {
	client, err := s.ensureClient(ctx)
	if err != nil {
		return err
	}
	watcher, ok := client.(controllerDisconnectClient)
	if !ok {
		<-ctx.Done()
		return ctx.Err()
	}
	return watcher.WaitDisconnect(ctx)
}

func (s *Strategy) releaseControllerKeys(ctx context.Context, client DirectionalKeyClient, cause error) error {
	var releaseErrors []string
	for _, key := range sortedControllerKeys(s.controllerState.pressed) {
		if err := client.KeyDirection(ctx, key, "END_LONG"); err != nil {
			releaseErrors = append(releaseErrors, key+": "+err.Error())
		} else {
			delete(s.controllerState.pressed, key)
		}
	}
	if len(releaseErrors) > 0 {
		return fmt.Errorf("controller transition failed: %v; neutral release incomplete: %s", cause, strings.Join(releaseErrors, "; "))
	}
	return cause
}

func sortedControllerKeys(keys map[string]string) []string {
	out := make([]string, 0, len(keys))
	for key := range keys {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func controllerButtonKey(button string) (string, bool) {
	key := strings.ToUpper(strings.TrimSpace(button))
	key = strings.TrimPrefix(key, "KEYCODE_")
	switch key {
	case "UP", "DPAD_UP":
		return "DPAD_UP", true
	case "DOWN", "DPAD_DOWN":
		return "DPAD_DOWN", true
	case "LEFT", "DPAD_LEFT":
		return "DPAD_LEFT", true
	case "RIGHT", "DPAD_RIGHT":
		return "DPAD_RIGHT", true
	case "CENTER", "DPAD_CENTER", "OK", "ENTER":
		return "DPAD_CENTER", true
	case "BACK":
		return "BACK", true
	case "HOME":
		return "HOME", true
	case "MENU":
		return "MENU", true
	default:
		return "", false
	}
}

func (s *Strategy) ControlMedia(ctx context.Context, command strategy.MediaCommand) error {
	client, err := s.ensureClient(ctx)
	if err != nil {
		return err
	}
	return client.Media(ctx, command)
}

// Close releases the connection created by this scoped wire transport.
func (s *Strategy) Close() error {
	var releaseErr error
	if s.controllerState != nil {
		s.controllerState.mu.Lock()
		hasPressed := len(s.controllerState.pressed) > 0
		s.controllerState.mu.Unlock()
		if hasPressed {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			releaseErr = s.SetControllerState(ctx, strategy.ControllerState{})
			cancel()
		}
	}
	if client, ok := s.client.(*wireClient); ok {
		return errors.Join(releaseErr, client.close())
	}
	return releaseErr
}

func (s *Strategy) ensureClient(ctx context.Context) (Client, error) {
	if s.client != nil {
		return s.client, nil
	}
	client, err := s.storedClient(ctx)
	if err != nil {
		return nil, err
	}
	s.client = client
	return client, nil
}

func (s *Strategy) storedClient(ctx context.Context) (Client, error) {
	if s.pairings == nil {
		return nil, &strategy.AvailabilityError{Reason: "Android TV Remote is not paired", NextAction: "Pair the Google TV transport and retain its certificate."}
	}
	endpoint, bundle, err := s.pairedTarget(ctx, s.pairings)
	if err != nil {
		return nil, err
	}
	client, err := newWireClient(endpoint, bundle)
	if err != nil {
		return nil, fmt.Errorf("prepare Android TV Remote transport: %w", err)
	}
	return client, nil
}

func (s *Strategy) pairedTarget(ctx context.Context, loader CertificateLoader) (string, certificateBundle, error) {
	var bundle certificateBundle
	if s.observedTarget {
		var err error
		bundle, err = loadPairingBundle(ctx, loader, s.serial)
		if err != nil || bundle.PeerKeySHA256 != "" {
			return s.endpoint, bundle, err
		}
	}
	target, err := s.targetDevice(ctx)
	if err != nil {
		return "", certificateBundle{}, err
	}
	if !s.observedTarget {
		bundle, err = loadPairingBundle(ctx, loader, target.Serial)
	}
	return target.Endpoint, bundle, err
}

func loadPairingBundle(ctx context.Context, loader CertificateLoader, serial string) (certificateBundle, error) {
	encoded, err := loader.LoadPairingCertificate(ctx, serial)
	if err != nil {
		return certificateBundle{}, &strategy.AvailabilityError{Reason: "Android TV Remote is not paired", NextAction: "Pair the Google TV transport and retain its certificate."}
	}
	bundle, err := decodeCertificateBundle(encoded)
	if err != nil {
		return certificateBundle{}, fmt.Errorf("decode Android TV Remote certificate: %w", err)
	}
	return bundle, nil
}

func (s *Strategy) targetDevice(ctx context.Context) (Device, error) {
	devices, err := s.discoveredDevices(ctx)
	if err != nil {
		return Device{}, fmt.Errorf("discover Android TV Remote target: %w", err)
	}
	var serialMatch *Device
	for _, device := range devices {
		if strings.TrimSpace(device.Endpoint) == "" {
			continue
		}
		deviceSerial := strings.TrimSpace(device.Serial)
		serialMatches := s.serial != "" && deviceSerial == s.serial
		if s.observedTarget {
			serialMatches = strings.EqualFold(deviceSerial, s.serial)
			if !serialMatches {
				continue
			}
		}
		if s.endpoint != "" && strings.TrimSpace(device.Endpoint) == s.endpoint {
			return device, nil
		}
		if serialMatches && serialMatch == nil {
			candidate := device
			serialMatch = &candidate
		}
	}
	// mDNS endpoints can change across discovery cycles (especially IPv6
	// link-local addresses).  The durable serial is the safe fallback when an
	// endpoint-bound profile is stale.
	if serialMatch != nil {
		return *serialMatch, nil
	}
	return Device{}, fmt.Errorf("android-tv remote target %q was not discovered", s.serial)
}

type strategyPairingSession struct {
	close     func() error
	consumed  atomic.Bool
	protocol  PairingSession
	store     CertificateStore
	serial    string
	transport string
}

// BeginPairing binds the credential destination to the same device that
// displayed this prompt, before the operator provides any code.
func (s *Strategy) BeginPairing(ctx context.Context) (strategy.PairingSession, error) {
	if s.pairings == nil {
		return nil, fmt.Errorf("Android TV Remote certificate storage is unavailable")
	}
	target, err := s.targetForSerial(ctx, s.serial)
	if err != nil {
		return nil, err
	}
	client := s.pairing
	if client == nil {
		client = wirePairingClient{}
	}
	session, err := client.Begin(ctx, target)
	if err != nil {
		return nil, err
	}
	if session == nil {
		return nil, fmt.Errorf("Android TV Remote did not start pairing")
	}
	return &strategyPairingSession{
		protocol: session, store: s.pairings, serial: target.Serial, transport: s.ID(),
		close: sync.OnceValue(session.Close),
	}, nil
}

func (p *strategyPairingSession) Close() error {
	p.consumed.Store(true)
	return p.close()
}

func (p *strategyPairingSession) Complete(ctx context.Context, secret []byte) (strategy.PairResult, error) {
	defer clear(secret)
	failed := func(detail string) (strategy.PairResult, error) {
		return strategy.PairResult{Outcome: "failed", Transport: p.transport, Detail: detail}, errors.New(detail)
	}
	if p.consumed.Swap(true) {
		return failed("pairing prompt is no longer active")
	}
	defer p.Close()
	certificate, err := p.protocol.Complete(ctx, string(secret))
	defer clear(certificate)
	if err != nil || len(certificate) == 0 {
		return failed("pairing exchange failed")
	}
	if err := p.store.SavePairingCertificate(ctx, p.serial, certificate); err != nil {
		return failed("pairing certificate could not be stored")
	}
	return strategy.PairResult{Outcome: "paired", Transport: p.transport, Detail: "certificate stored"}, nil
}

// ReadState uses the optional RemoteSetVolumeLevel status stream when the
// production wire client is paired. Other Remote clients remain explicitly
// unavailable rather than fabricating a zero value.
func (s *Strategy) ReadState(ctx context.Context) (strategy.DeviceState, error) {
	// An observation outside a held transport has no subsequent lease teardown.
	// Own its connection for the duration of this read only. A command's
	// existing connection still supplies its own post-command status.
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	client := s.client
	if client == nil {
		var err error
		client, err = s.storedClient(ctx)
		if err != nil {
			return strategy.DeviceState{Unavailable: map[string]string{"state": "Android TV Remote volume status is unavailable: " + err.Error()}}, nil
		}
		if wire, ok := client.(*wireClient); ok {
			defer wire.close()
		}
	}
	reader, ok := client.(interface {
		ReadRemoteVolumeState(context.Context) (strategy.DeviceState, error)
	})
	if !ok {
		return strategy.DeviceState{Unavailable: map[string]string{"state": "Android TV Remote client does not expose readable volume state"}}, nil
	}
	return reader.ReadRemoteVolumeState(ctx)
}

func (s *Strategy) targetForSerial(ctx context.Context, serial string) (Device, error) {
	serial = strings.TrimSpace(serial)
	if serial == "" {
		return Device{}, fmt.Errorf("android-tv remote pairing requires a serial")
	}
	devices, err := s.discoveredDevices(ctx)
	if err != nil {
		return Device{}, fmt.Errorf("discover Android TV Remote pairing target: %w", err)
	}
	for _, device := range devices {
		if strings.TrimSpace(device.Serial) == serial && strings.TrimSpace(device.Endpoint) != "" {
			return device, nil
		}
	}
	return Device{}, fmt.Errorf("android-tv remote pairing target %q was not discovered", serial)
}

type certificateBundle struct {
	Certificate   string `json:"certificate"`
	PrivateKey    string `json:"private_key"`
	PeerKeySHA256 string `json:"peer_key_sha256,omitempty"`
}

func encodeCertificateBundle(bundle certificateBundle) ([]byte, error) {
	return json.Marshal(bundle)
}

func decodeCertificateBundle(encoded []byte) (certificateBundle, error) {
	var bundle certificateBundle
	if err := json.Unmarshal(encoded, &bundle); err != nil {
		return certificateBundle{}, err
	}
	if strings.TrimSpace(bundle.Certificate) == "" || strings.TrimSpace(bundle.PrivateKey) == "" {
		return certificateBundle{}, fmt.Errorf("certificate bundle is missing certificate or private key")
	}
	return bundle, nil
}

func discoverMDNS(ctx context.Context) ([]Device, error) {
	// Android TV Remote advertises both service names across protocol versions.
	// DNS-SD browse is deliberately performed by the shared multicast browser;
	// DNS-SD enumeration is kept in the shared multicast browser so all
	// transports use the same bounded interface and error semantics.
	var lastErr error
	for _, service := range discovery.AndroidTVRemoteServices {
		records, err := discovery.Browse(ctx, []string{service}, discovery.Options{})
		if err != nil {
			lastErr = err
			continue
		}
		out := make([]Device, 0, len(records))
		seen := map[string]bool{}
		for _, record := range records {
			host := strings.TrimSuffix(strings.TrimSpace(record.Host), ".")
			if host == "" || record.Port == 0 || len(record.Addrs) == 0 {
				continue
			}
			identity := strings.TrimSpace(record.TXT["bt"])
			identityKind := ""
			if identity != "" {
				identityKind = "bluetooth-mac"
			}
			addresses := append([]net.IP(nil), record.Addrs...)
			// Prefer a stable LAN IPv4 endpoint when a service advertises both
			// families. IPv6 remains available through the retained endpoint
			// aliases, but choosing one family consistently keeps independent
			// transport observations correlatable across bounded mDNS browses.
			sort.SliceStable(addresses, func(i, j int) bool {
				return addresses[i].To4() == nil && addresses[j].To4() != nil
			})
			for _, address := range addresses {
				endpoint := formatEndpointForInterface(address, record.Port, record.Interface)
				if seen[endpoint] {
					continue
				}
				seen[endpoint] = true
				serial := identity
				if serial == "" {
					serial = strings.TrimSuffix(record.Instance, ".")
				}
				out = append(out, Device{Serial: serial, IdentityKey: identity, IdentityKind: identityKind, Name: record.TXT["fn"], Model: record.TXT["md"], Endpoint: endpoint, Service: service, Address: address.String(), Port: record.Port, TXT: cloneTXT(record.TXT)})
			}
		}
		if len(out) == 0 {
			lastErr = fmt.Errorf("DNS-SD browse returned no reachable %s instances", service)
			continue
		}
		return out, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no Android TV Remote mDNS service was found")
	}
	return nil, fmt.Errorf("discover Android TV Remote mDNS services: %w", lastErr)
}

func cloneTXT(values map[string]string) map[string]string {
	if len(values) == 0 {
		return nil
	}
	clone := make(map[string]string, len(values))
	for key, value := range values {
		clone[key] = value
	}
	return clone
}

func formatEndpoint(address net.IP, port int) string {
	return formatEndpointForInterface(address, port, "")
}

func formatEndpointForInterface(address net.IP, port int, iface string) string {
	host := address.String()
	if address.IsLinkLocalUnicast() && strings.TrimSpace(iface) != "" {
		host += "%" + strings.TrimSpace(iface)
	}
	return net.JoinHostPort(host, fmt.Sprintf("%d", port))
}

func toDevices(devices []Device) []strategy.Device {
	out := make([]strategy.Device, 0, len(devices))
	for _, device := range devices {
		serial := strings.TrimSpace(device.Serial)
		if serial == "" {
			continue
		}
		out = append(out, strategy.Device{ID: device.InventoryID(), Serial: serial, IdentityKey: device.IdentityKey, IdentityKind: device.IdentityKind, DeviceClass: strategy.ClassTV, Name: device.Name, Model: device.Model, Endpoint: device.Endpoint, StrategyID: "android-tv-remote", Transport: "mdns", Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC()})
	}
	return out
}
