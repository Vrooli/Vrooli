// Package googlecast implements the state-bearing Google Cast receiver
// transport. Cast is deliberately complementary to Android TV Remote: it
// reports receiver/media state and absolute volume, while Remote owns keys.
package googlecast

import (
	"context"
	"fmt"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/platform-go/substrate"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/discovery"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/identity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type Device struct {
	ID, Name, Model, Endpoint string
	IdentityKey               string
	IdentityKind              string
	Service                   string
	Address                   string
	Port                      int
	TXT                       map[string]string
	// Cast's DNS-SD service may have both A and AAAA records.
	alternatives []string
	PeerSHA256   string
}

type ReceiverStatus struct {
	Application       string  `json:"application,omitempty"`
	TransportID       string  `json:"transport_id,omitempty"`
	PlayerState       string  `json:"player_state,omitempty"`
	VolumeControlType string  `json:"volume_control_type,omitempty"`
	Volume            float64 `json:"volume"`
	VolumePresent     bool    `json:"-"`
	Muted             bool    `json:"muted"`
	MutedPresent      bool    `json:"-"`
	MediaTitle        string  `json:"media_title,omitempty"`
	MediaArtist       string  `json:"media_artist,omitempty"`
}

type Observer func(strategy.StateChangeEvent)

type Client interface {
	Status(context.Context) (ReceiverStatus, error)
	SetVolume(context.Context, float64) error
	SetMuted(context.Context, bool) error
	Launch(context.Context, string) error
	Observe(context.Context, Observer) error
	Close() error
}

type Discovery interface {
	DiscoverCast(context.Context) ([]Device, error)
}

type Strategy struct {
	devices  []Device
	selected *Device
	client   Client
	discover Discovery
	interval time.Duration
}

type Option func(*Strategy)

func WithDevices(devices ...Device) Option {
	return func(s *Strategy) { s.devices = append([]Device(nil), devices...) }
}
func WithClient(client Client) Option          { return func(s *Strategy) { s.client = client } }
func WithDiscovery(discovery Discovery) Option { return func(s *Strategy) { s.discover = discovery } }
func WithObservationInterval(interval time.Duration) Option {
	return func(s *Strategy) { s.interval = interval }
}

func New(options ...Option) *Strategy {
	s := &Strategy{interval: 2 * time.Second}
	for _, option := range options {
		option(s)
	}
	return s
}

func (s *Strategy) ID() string { return "google-cast" }

// Profile declares the Cast topology: the cast platform, the google-tv
// discovery scope, and the tv and speaker classes.
func (s *Strategy) Profile() strategy.Profile {
	return strategy.Profile{
		Platform:        strategy.PlatformCast,
		DeviceClasses:   []string{strategy.ClassTV, strategy.ClassSpeaker},
		DiscoveryScopes: []string{strategy.ScopeGoogleTV},
		TransportKind:   strategy.TransportKindCast,
		TransportRoles:  []string{strategy.TransportRoleState, strategy.TransportRoleMedia, strategy.TransportRoleProperty, strategy.TransportRoleSensor},
		Guidance: []strategy.GuidanceRef{
			{Title: "Connect and authorize a TV or receiver", Path: "docs/guides/connecting-a-device.md", Kind: strategy.GuidanceGuide},
			{Title: "Device Control capabilities", Path: "docs/reference/capabilities.md", Kind: strategy.GuidanceReference},
		},
	}
}

func (s *Strategy) Describe(context.Context) (strategy.Declaration, error) {
	return strategy.Declaration{
		StrategyID: s.ID(), Description: "Google Cast receiver transport", Status: strategy.StatusAvailable,
		Operations: []string{"volume-set", "mute"},
		Substrates: []string{string(substrate.Native)}, Promotable: false, EvidenceClass: "transport-fixture",
		ObservationMode: "push", ObservationInterval: s.interval,
		StateObservation: strategy.StateObservation{Mode: "push", Interval: s.interval},
		Capabilities: map[string]strategy.Capability{
			strategy.CapMedia:        {Name: strategy.CapMedia, Status: strategy.StatusAvailable, StateClass: strategy.StateBearing, ProbeEvidence: "Cast receiver and media namespaces"},
			strategy.CapProperty:     {Name: strategy.CapProperty, Status: strategy.StatusAvailable, StateClass: strategy.StateBearing, ProbeEvidence: "Cast receiver status properties"},
			strategy.CapSensor:       {Name: strategy.CapSensor, Status: strategy.StatusAvailable, StateClass: strategy.StateBearing, ProbeEvidence: "Cast receiver status observation"},
			strategy.CapInput:        {Name: strategy.CapInput, Status: strategy.StatusUnavailable, Reason: "Google Cast does not expose directional input", NextAction: "Use the Android TV Remote transport for navigation"},
			strategy.CapScreenshot:   {Name: strategy.CapScreenshot, Status: strategy.StatusUnavailable, Reason: "Google Cast does not expose a screen capture modality", NextAction: "Use a screen-bearing transport when a frame is required"},
			strategy.CapSemanticTree: {Name: strategy.CapSemanticTree, Status: strategy.StatusUnavailable, Reason: "Google Cast does not expose a semantic tree"},
		},
		Properties: propertyDescriptors(),
	}, nil
}

func propertyDescriptors() []strategy.PropertyDescriptor {
	zero, one := 0.0, 1.0
	return []strategy.PropertyDescriptor{
		// Cast TVs can expose MASTER (the TV/audio system) or ATTENUATION
		// (the Cast device/input), so the state domain is reported at runtime.
		{Name: "volume", ValueType: "number", Writable: true, Minimum: &zero, Maximum: &one, StateClass: strategy.StateBearing},
		{Name: "muted", ValueType: "boolean", Writable: true, StateClass: strategy.StateBearing},
		{Name: "application", ValueType: "string", Writable: true, StateClass: strategy.StateBearing, StateDomain: "receiver_media"},
		{Name: "player_state", ValueType: "string", Writable: false, StateClass: strategy.StateBearing, StateDomain: "receiver_media"},
		{Name: "input", ValueType: "string", Writable: false, StateClass: strategy.StateBearing, StateDomain: "receiver_media"},
		// Cast reports receiver/media state, not the physical display power
		// state. Keep the property in the declared contract and expose it as
		// unavailable rather than inferring power from a live socket.
		{Name: "power", ValueType: "boolean", Writable: false, StateClass: strategy.StateBearing, StateDomain: "physical_output"},
	}
}

func (d Device) InventoryID() string {
	key := d.IdentityKey
	if key == "" {
		key = d.ID
	}
	return "google-cast:" + key
}

func (s *Strategy) Enumerate(ctx context.Context) ([]strategy.Device, error) {
	if s.selected != nil {
		receiver, err := s.probe(ctx, *s.selected)
		if err != nil {
			return nil, err
		}
		return []strategy.Device{receiver.observed(strategy.StatusAvailable)}, nil
	}
	devices, err := s.discoveredDevices(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]strategy.Device, 0, len(devices))
	for _, d := range devices {
		// A DNS advertisement alone cannot establish control or presence.
		out = append(out, d.observed(strategy.HealthUnreachable))
	}
	return out, nil
}

func (d Device) observed(health string) strategy.Device {
	key := d.IdentityKey
	if key == "" {
		key = d.ID
	}
	device := strategy.Device{ID: d.InventoryID(), Serial: key, IdentityKey: key, IdentityKind: string(identity.CastID), DeviceClass: deviceClass(d), Name: d.Name, Model: d.Model, Endpoint: d.Endpoint, StrategyID: "google-cast", Transport: "cast", Health: health, ObservedAt: time.Now().UTC()}
	if d.PeerSHA256 != "" {
		device.Transports = []strategy.DeviceTransport{{StrategyID: device.StrategyID, Name: device.Transport, CastPeerSHA256: d.PeerSHA256}}
	}
	return device
}

// deviceClass is the Cast adapter's declared class hint: a speaker-class
// device model is a speaker, otherwise the receiver is a TV. The control plane
// persists this class and does not re-classify by model.
var castSpeakerModel = regexp.MustCompile(`(?i)(^|[^a-z0-9])(speakers?|sound[ _-]?bar|google[ _-]home([ _-](mini|max))?|nest[ _-](mini|audio)|chromecast[ _-]audio|audio[ _-]group)([^a-z0-9]|$)`)

func deviceClass(d Device) string {
	if castSpeakerModel.MatchString(d.Model) || castSpeakerModel.MatchString(d.Name) {
		return strategy.ClassSpeaker
	}
	return strategy.ClassTV
}

func (s *Strategy) ForDevice(serial string) strategy.Strategy {
	return s.ForReceiver(Device{IdentityKey: strings.TrimSpace(serial)})
}

// ForReceiver is scoped by the Cast identity, even on a composed TV with
// a different primary serial. Only the profile owner supplies an address.
// ScopeReceiver returns one receiver-scoped strategy through the strategy
// interface so discovery/control need not assert the concrete adapter type.
func (s *Strategy) ScopeReceiver(receiver Device) strategy.Strategy {
	return s.ForReceiver(receiver)
}

func (s *Strategy) ForReceiver(receiver Device) *Strategy {
	clone := *s
	clone.selected = &receiver
	return &clone
}

func (s *Strategy) DiscoverCast(ctx context.Context) ([]Device, error) {
	return s.discoveredDevices(ctx)
}

// DiscoveredServiceTypes returns the mDNS service names this adapter answers.
func (s *Strategy) DiscoveredServiceTypes() []string {
	return append([]string(nil), discovery.GoogleCastServices...)
}

// DiscoverTargets implements strategy.ServiceDiscoverer.
func (s *Strategy) DiscoverTargets(ctx context.Context) ([]strategy.DiscoveredTarget, error) {
	devices, err := s.discoveredDevices(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]strategy.DiscoveredTarget, 0, len(devices))
	for _, device := range devices {
		serial := strings.TrimSpace(device.IdentityKey)
		if serial == "" {
			serial = strings.TrimSpace(device.ID)
		}
		out = append(out, strategy.DiscoveredTarget{
			ID: device.InventoryID(), Serial: serial, Name: device.Name, Model: device.Model,
			Endpoint: device.Endpoint, Address: device.Address, Service: device.Service, Port: device.Port,
			TXT: cloneTXT(device.TXT), IdentityKey: device.IdentityKey, IdentityKind: device.IdentityKind,
			PeerSHA256: device.PeerSHA256, Transport: "google-cast",
		})
	}
	return out, nil
}

// ScopeReceiverTarget implements strategy.ReceiverTargetScoper.
func (s *Strategy) ScopeReceiverTarget(target strategy.DiscoveredTarget) strategy.Strategy {
	return s.ForReceiver(Device{
		ID: target.ID, Name: target.Name, Model: target.Model, Endpoint: target.Endpoint,
		IdentityKey: target.IdentityKey, IdentityKind: target.IdentityKind, PeerSHA256: target.PeerSHA256,
	})
}

func (s *Strategy) discoveredDevices(ctx context.Context) ([]Device, error) {
	if s.discover != nil {
		return s.discover.DiscoverCast(ctx)
	}
	if len(s.devices) > 0 {
		return append([]Device(nil), s.devices...), nil
	}
	records, err := discovery.Browse(ctx, discovery.GoogleCastServices, discovery.Options{})
	if err != nil {
		return nil, fmt.Errorf("discover Google Cast services: %w", err)
	}
	return services(records)
}

func services(records []discovery.ServiceInstance) ([]Device, error) {
	out := make([]Device, 0, len(records))
	for _, record := range records {
		if record.Port == 0 || len(record.Addrs) == 0 {
			continue
		}
		key := strings.TrimSpace(record.TXT["id"])
		if _, err := identity.NewClaim(string(identity.CastID), key, "google-cast", "observed"); err != nil {
			continue
		}
		addresses := append([]net.IP(nil), record.Addrs...)
		// Prefer a LAN IPv4 address, then a routable IPv6 address. Keep
		// alternatives on this service, never as additional receivers.
		sort.SliceStable(addresses, func(i, j int) bool { return rankIP(addresses[i]) < rankIP(addresses[j]) })
		device := Device{ID: key, IdentityKey: key, IdentityKind: string(identity.CastID), Name: first(record.TXT["fn"], record.Instance), Model: record.TXT["md"], Service: "_googlecast._tcp", Port: record.Port, TXT: cloneTXT(record.TXT)}
		for _, address := range addresses {
			if address.IsUnspecified() || address.IsMulticast() || address.IsLoopback() {
				continue
			}
			host := address.String()
			if address.To4() == nil && address.IsLinkLocalUnicast() {
				if strings.TrimSpace(record.Interface) == "" {
					continue
				}
				host += "%" + strings.TrimSpace(record.Interface)
			}
			endpoint := net.JoinHostPort(host, strconv.Itoa(record.Port))
			if device.Endpoint == "" {
				device.Endpoint = endpoint
				device.Address = address.String()
			} else if endpoint != device.Endpoint {
				device.alternatives = append(device.alternatives, endpoint)
			}
		}
		if device.Endpoint != "" {
			out = append(out, device)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("DNS-SD browse returned no reachable _googlecast._tcp instances")
	}
	return out, nil
}

func rankIP(ip net.IP) int {
	if ip.To4() != nil {
		return 0
	}
	if ip.IsLinkLocalUnicast() {
		return 2
	}
	return 1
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

func first(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return "Google Cast receiver"
}

func (s *Strategy) boundClient() (Client, error) {
	if s.client != nil {
		return s.client, nil
	}
	if s.selected == nil || s.selected.PeerSHA256 == "" || s.selected.Endpoint == "" || s.selected.IdentityKey == "" {
		return nil, errReceiverProof
	}
	return &wireClient{endpoint: s.selected.Endpoint, expectedKey: s.selected.PeerSHA256}, nil
}

func (s *Strategy) ReadState(ctx context.Context) (strategy.DeviceState, error) {
	client, err := s.boundClient()
	if err != nil {
		return strategy.DeviceState{}, err
	}
	status, err := client.Status(ctx)
	if err != nil {
		return strategy.DeviceState{}, err
	}
	state := strategy.DeviceState{Properties: map[string]strategy.PropertyValue{}, Unavailable: map[string]string{}}
	values := map[string]any{"application": status.Application, "player_state": status.PlayerState}
	if status.VolumePresent {
		values["volume"] = status.Volume
	}
	if status.MutedPresent {
		values["muted"] = status.Muted
	}
	unavailable := map[string]string{
		"volume": "Cast receiver status omitted the volume level",
		"muted":  "Cast receiver status omitted the mute state",
		"input":  "Cast receiver status does not report an input source",
		"power":  "Cast receiver status does not expose physical display power state",
	}
	volumeDomain := "receiver_volume"
	if strings.EqualFold(status.VolumeControlType, "master") {
		// Google Cast defines MASTER as the TV or attached audio device's
		// master system volume, which is the physical output domain here.
		volumeDomain = "physical_output"
	} else {
		// ATTENUATION (and older/unknown Cast responses) controls the Cast
		// device or input, not the TV's master output.
		state.Unavailable["physical_output_volume"] = "Cast reports receiver volume, not the physical output volume"
		state.Unavailable["physical_output_mute"] = "Cast reports receiver mute, not the physical output mute state"
	}
	for _, descriptor := range propertyDescriptors() {
		if reason, unavailable := unavailable[descriptor.Name]; unavailable {
			if _, present := values[descriptor.Name]; !present {
				state.Unavailable[descriptor.Name] = reason
				continue
			}
		}
		value := values[descriptor.Name]
		if err := strategy.ValidateObservedPropertyValue(descriptor, value); err != nil {
			state.Unavailable[descriptor.Name] = err.Error()
			continue
		}
		domain := ""
		confidence := 0.0
		switch descriptor.Name {
		case "volume":
			domain, confidence = volumeDomain, 0.75
		case "muted":
			if volumeDomain == "physical_output" {
				domain = "physical_output_mute"
			} else {
				domain = "receiver_mute"
			}
			confidence = 0.75
		default:
			domain, confidence = "receiver_media", 0.7
		}
		reason := ""
		if descriptor.Name == "volume" || descriptor.Name == "muted" {
			reason = "Google Cast volume control type: " + strings.ToLower(strings.TrimSpace(status.VolumeControlType))
		}
		state.Properties[descriptor.Name] = strategy.PropertyValue{Value: value, Status: strategy.StatusAvailable, Reason: reason, Transport: s.ID(), SourceTransport: s.ID(), StateDomain: domain, ObservedAt: strategy.TimePtr(time.Now().UTC()), Confidence: confidence}
	}
	if len(state.Unavailable) == 0 {
		state.Unavailable = nil
	}
	return state, nil
}

func (s *Strategy) ReadSensors(ctx context.Context) ([]strategy.SensorReading, error) {
	state, err := s.ReadState(ctx)
	if err != nil {
		return nil, err
	}
	observedAt := time.Now().UTC()
	readings := make([]strategy.SensorReading, 0, len(state.Properties))
	for name, property := range state.Properties {
		if property.Status != strategy.StatusAvailable {
			continue
		}
		readings = append(readings, strategy.SensorReading{Name: name, Value: property.Value, ObservedAt: strategy.TimePtr(observedAt), StateClass: strategy.StateBearing})
	}
	return readings, nil
}

func (s *Strategy) GetProperty(ctx context.Context, name string) (any, error) {
	state, err := s.ReadState(ctx)
	if err != nil {
		return nil, err
	}
	value, ok := state.Properties[name]
	if !ok || value.Status != strategy.StatusAvailable {
		return nil, &strategy.AvailabilityError{Reason: "Cast property " + name + " is unavailable", NextAction: "Probe receiver status again"}
	}
	return value.Value, nil
}

func (s *Strategy) SetProperty(ctx context.Context, set strategy.PropertySet) error {
	client, err := s.boundClient()
	if err != nil {
		return err
	}
	switch set.Name {
	case "volume":
		value, ok := asFloat(set.Value)
		if !ok || value < 0 || value > 1 {
			return fmt.Errorf("volume must be between 0 and 1")
		}
		return client.SetVolume(ctx, value)
	case "muted":
		value, ok := set.Value.(bool)
		if !ok {
			return fmt.Errorf("muted must be boolean")
		}
		return client.SetMuted(ctx, value)
	case "application":
		value, ok := set.Value.(string)
		if !ok || strings.TrimSpace(value) == "" {
			return fmt.Errorf("application must be a non-empty Cast application id")
		}
		return client.Launch(ctx, value)
	default:
		return &strategy.UnsupportedCapabilityError{Capability: strategy.CapProperty, Operation: "Cast property " + set.Name + " is read-only or unknown"}
	}
}

func asFloat(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	default:
		return 0, false
	}
}

func (s *Strategy) ControlMedia(ctx context.Context, command strategy.MediaCommand) error {
	action := strings.ToLower(strings.TrimSpace(command.Action))
	// Receiver-level controls use SET_VOLUME. They are independent of the
	// current media session and must preserve the caller's requested value.
	switch action {
	case "volume-set":
		return s.SetProperty(ctx, strategy.PropertySet{Name: "volume", Value: command.Value})
	case "mute":
		value := command.Value
		if value == nil {
			value = true
		}
		return s.SetProperty(ctx, strategy.PropertySet{Name: "muted", Value: value})
	}
	return &strategy.UnsupportedCapabilityError{Capability: strategy.CapMedia, Operation: "Cast media " + action}
}

func (s *Strategy) ObserveState(ctx context.Context, sink strategy.StateChangeSink) error {
	client, err := s.boundClient()
	if err != nil {
		return err
	}
	return client.Observe(ctx, func(event strategy.StateChangeEvent) {
		event.Transport = s.ID()
		event.StateClass = strategy.StateBearing
		sink.Publish(event)
	})
}

func (s *Strategy) Close() error {
	if s.client != nil {
		return s.client.Close()
	}
	return nil
}
