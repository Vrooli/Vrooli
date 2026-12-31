// Package pack is the generic strategy for data-driven device capability
// packs. It projects an activated pack onto the ordinary strategy contract so
// a new device type does not require a bespoke Go adapter: one pack declaration
// plus its bounded tools is enough for every transport, route, lease and flow
// owner to use it.
package pack

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/packs"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const StrategyID = "pack"

// Strategy implements every modality a pack may declare. The base instance
// (no pack id) is the registry-level adapter; ForDevice binds one pack.
type Strategy struct {
	store  *packs.Store
	packID string
}

// New returns the generic pack strategy backed by store.
func New(store *packs.Store) *Strategy { return &Strategy{store: store} }

func (s *Strategy) ID() string { return StrategyID }

// Profile declares the generic adapter's topology. It serves the custom class
// (and any declared class a pack names) over the pack transport; its concrete
// capabilities come from each bound pack, never from this profile.
func (s *Strategy) Profile() strategy.Profile {
	return strategy.Profile{
		DeviceClasses:   strategy.DeviceClasses(),
		DiscoveryScopes: []string{strategy.ScopePack},
		TransportKind:   strategy.TransportKindPack,
		TransportRoles: []string{
			strategy.TransportRoleState, strategy.TransportRoleProperty,
			strategy.TransportRoleSensor, strategy.TransportRoleMedia,
			strategy.TransportRoleDisplay,
		},
		Guidance: []strategy.GuidanceRef{
			{Title: "Device capability packs", Path: "docs/guides/device-packs.md", Kind: strategy.GuidanceGuide},
			{Title: "Device Control capabilities", Path: "docs/reference/capabilities.md", Kind: strategy.GuidanceReference},
		},
	}
}

// ForDevice binds this strategy to the pack with the given id.
func (s *Strategy) ForDevice(serial string) strategy.Strategy {
	return &Strategy{store: s.store, packID: strings.TrimSpace(serial)}
}

// Enumerate lists active, valid packs as devices. Nothing is enumerated until
// an operator explicitly activates the pack.
func (s *Strategy) Enumerate(context.Context) ([]strategy.Device, error) {
	if s.store == nil {
		return []strategy.Device{}, nil
	}
	entries, err := s.store.List()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	out := make([]strategy.Device, 0, len(entries))
	for _, entry := range entries {
		if !entry.Valid || !entry.Active {
			continue
		}
		class := entry.DeviceClass
		if class == "" {
			class = strategy.ClassCustom
		}
		out = append(out, strategy.Device{
			ID: "pack:" + entry.ID, Name: entry.Title, Serial: entry.ID,
			IdentityKey: "pack:" + entry.ID, StrategyID: StrategyID,
			Transport: "pack", Kind: "pack", DeviceClass: class,
			Health: strategy.StatusAvailable, ObservedAt: now,
		})
	}
	return out, nil
}

// Describe describes the base adapter or one bound pack.
func (s *Strategy) Describe(ctx context.Context) (strategy.Declaration, error) {
	if s.packID == "" {
		entries := []packs.Entry{}
		if s.store != nil {
			if list, err := s.store.List(); err == nil {
				entries = list
			}
		}
		active := 0
		for _, entry := range entries {
			if entry.Valid && entry.Active {
				active++
			}
		}
		if active == 0 {
			return strategy.UnavailableDeclaration(StrategyID, "No active device capability packs", nil,
				"Place a pack under the device-control packs directory, verify it and activate it."), nil
		}
		return strategy.Declaration{
			StrategyID: StrategyID, Description: fmt.Sprintf("%d active device capability pack(s)", active),
			Status: strategy.StatusAvailable, Capabilities: map[string]strategy.Capability{},
			Tiers: []string{"floor"}, EvidenceClass: "pack",
		}, nil
	}
	if s.store == nil {
		return strategy.UnavailableDeclaration(StrategyID, "No pack store is configured", nil, "Configure DEVICE_CONTROL_PACKS_DIR or the scenario data directory."), nil
	}
	pack, _, err := s.store.Load(s.packID)
	if err != nil {
		return strategy.UnavailableDeclaration(StrategyID, "Pack is unavailable: "+err.Error(), nil, "Run `device-control pack verify <id>` and fix the pack."), nil
	}
	activation := s.store.Activation(s.packID)
	if !activation.Active {
		return strategy.UnavailableDeclaration(StrategyID, "Pack "+pack.ID+" is not activated", nil, "Activate the pack with `device-control pack activate "+pack.ID+"`."), nil
	}
	return s.declaration(pack, activation), nil
}

func (s *Strategy) declaration(pack packs.Pack, activation packs.Activation) strategy.Declaration {
	enabled := map[string]bool{}
	for _, id := range activation.Capabilities {
		enabled[id] = true
	}
	caps := map[string]strategy.Capability{}
	addUnavailable := func(name, reason string) {
		if _, exists := caps[name]; !exists {
			caps[name] = strategy.Capability{Name: name, Status: strategy.StatusUnavailable, Reason: reason}
		}
	}
	modalities := map[string]bool{}
	disabled := []string{}
	for _, capability := range pack.Capabilities {
		if !enabled[capability.ID] {
			disabled = append(disabled, capability.ID)
			continue
		}
		modalities[capability.Modality] = true
	}
	reasonDisabled := ""
	if len(disabled) > 0 {
		reasonDisabled = "capabilities not enabled: " + strings.Join(disabled, ", ")
	}
	setAvailable := func(modality, capName, stateClass string) {
		if modalities[modality] {
			caps[capName] = strategy.Capability{Name: capName, Status: strategy.StatusAvailable, StateClass: stateClass}
		} else if reasonDisabled != "" {
			addUnavailable(capName, "pack capability is not enabled: "+reasonDisabled)
		} else {
			addUnavailable(capName, "pack declares no "+modality+" capability")
		}
	}
	setAvailable(packs.ModalityProperty, strategy.CapProperty, strategy.StateBearing)
	setAvailable(packs.ModalitySensor, strategy.CapSensor, strategy.StateBearing)
	setAvailable(packs.ModalityMedia, strategy.CapMedia, strategy.EventBearing)
	setAvailable(packs.ModalityScreenshot, strategy.CapScreenshot, strategy.EventBearing)
	addUnavailable(strategy.CapInput, "pack tools are not mapped to pointer input in v1")
	addUnavailable(strategy.CapSemanticTree, "pack declares no semantic tree")
	declaration := strategy.Declaration{
		StrategyID: StrategyID, DeviceID: "pack:" + pack.ID, Transport: "pack",
		Description: pack.Title + " (" + pack.ID + ")", Status: strategy.StatusAvailable,
		Capabilities: caps, EvidenceClass: "pack", Promotable: false,
	}
	if modalities[packs.ModalityProperty] {
		for _, capability := range pack.Capabilities {
			if enabled[capability.ID] && capability.Modality == packs.ModalityProperty {
				for _, descriptor := range capability.Properties {
					if descriptor.StateClass == "" {
						descriptor.StateClass = strategy.StateBearing
					}
					declaration.Properties = append(declaration.Properties, descriptor)
				}
			}
		}
		if len(declaration.Properties) > 0 {
			declaration.Operations = append(declaration.Operations, "property-get")
			for _, descriptor := range declaration.Properties {
				if descriptor.Writable {
					declaration.Operations = append(declaration.Operations, "property-set")
					break
				}
			}
		}
	}
	if modalities[packs.ModalitySensor] {
		declaration.Operations = append(declaration.Operations, "sensor-read")
	}
	if modalities[packs.ModalityMedia] {
		for _, action := range packs.MediaActions() {
			declaration.Operations = append(declaration.Operations, "media-"+action)
		}
	}
	if modalities[packs.ModalityScreenshot] {
		declaration.Operations = append(declaration.Operations, "observe", "screenshot")
	}
	if declaration.Properties == nil {
		declaration.Properties = []strategy.PropertyDescriptor{}
	}
	return declaration
}

func (s *Strategy) loadBound() (packs.Pack, packs.Activation, error) {
	if s.packID == "" {
		return packs.Pack{}, packs.Activation{}, fmt.Errorf("pack strategy is not bound to a pack")
	}
	if s.store == nil {
		return packs.Pack{}, packs.Activation{}, &strategy.AvailabilityError{Reason: "no pack store is configured"}
	}
	pack, _, err := s.store.Load(s.packID)
	if err != nil {
		return packs.Pack{}, packs.Activation{}, err
	}
	activation := s.store.Activation(s.packID)
	if !activation.Active {
		return packs.Pack{}, packs.Activation{}, &strategy.AvailabilityError{Reason: "pack " + s.packID + " is not activated"}
	}
	return pack, activation, nil
}

func enabledSet(activation packs.Activation) map[string]bool {
	out := map[string]bool{}
	for _, id := range activation.Capabilities {
		out[id] = true
	}
	return out
}

func (s *Strategy) invoke(ctx context.Context, pack packs.Pack, activation packs.Activation, modality, actionName string, vars map[string]any) (packs.ToolResult, error) {
	enabled := enabledSet(activation)
	for _, capability := range pack.Capabilities {
		if capability.Modality != modality || !enabled[capability.ID] {
			continue
		}
		if !slices.ContainsFunc(capability.Actions, func(action packs.Action) bool { return action.Name == actionName }) {
			continue
		}
		return s.store.Invoke(ctx, pack.ID, capability.ID, actionName, vars, packs.InvokeOptions{})
	}
	return packs.ToolResult{}, fmt.Errorf("pack %q has no enabled %s capability with action %q", pack.ID, modality, actionName)
}

// GetProperty implements strategy.PropertyActuator.
func (s *Strategy) GetProperty(ctx context.Context, name string) (any, error) {
	pack, activation, err := s.loadBound()
	if err != nil {
		return nil, err
	}
	if !s.hasProperty(pack, activation, name) {
		return nil, fmt.Errorf("unknown property %q", name)
	}
	result, err := s.invoke(ctx, pack, activation, packs.ModalityProperty, "get", map[string]any{"name": name})
	if err != nil {
		return nil, err
	}
	if object, ok := result.Output.(map[string]any); ok {
		if value, exists := object["value"]; exists {
			return value, nil
		}
	}
	if result.Output == nil {
		return nil, fmt.Errorf("property %q tool returned no JSON value", name)
	}
	return result.Output, nil
}

// SetProperty implements strategy.PropertyActuator.
func (s *Strategy) SetProperty(ctx context.Context, set strategy.PropertySet) error {
	pack, activation, err := s.loadBound()
	if err != nil {
		return err
	}
	descriptor, ok := s.propertyDescriptor(pack, activation, set.Name)
	if !ok {
		return fmt.Errorf("unknown property %q", set.Name)
	}
	if err := strategy.ValidatePropertyValue(descriptor, set.Value); err != nil {
		return err
	}
	_, err = s.invoke(ctx, pack, activation, packs.ModalityProperty, "set", map[string]any{"name": set.Name, "value": set.Value})
	return err
}

// ReadState implements strategy.StateReader so property-bearing packs satisfy
// the ordinary conformance contract.
func (s *Strategy) ReadState(ctx context.Context) (strategy.DeviceState, error) {
	state := strategy.DeviceState{Properties: map[string]strategy.PropertyValue{}}
	pack, activation, err := s.loadBound()
	if err != nil {
		return state, err
	}
	enabled := enabledSet(activation)
	for _, capability := range pack.Capabilities {
		if capability.Modality != packs.ModalityProperty || !enabled[capability.ID] {
			continue
		}
		for _, descriptor := range capability.Properties {
			value, err := s.GetProperty(ctx, descriptor.Name)
			now := time.Now().UTC()
			if err != nil {
				state.Properties[descriptor.Name] = strategy.PropertyValue{Status: strategy.StatusUnavailable, Reason: err.Error(), Transport: "pack", ObservedAt: &now}
				continue
			}
			state.Properties[descriptor.Name] = strategy.PropertyValue{Value: value, Status: strategy.StatusAvailable, Transport: "pack", StateDomain: descriptor.StateDomain, ObservedAt: &now}
		}
	}
	return state, nil
}

func (s *Strategy) propertyDescriptor(pack packs.Pack, activation packs.Activation, name string) (strategy.PropertyDescriptor, bool) {
	enabled := enabledSet(activation)
	for _, capability := range pack.Capabilities {
		if capability.Modality != packs.ModalityProperty || !enabled[capability.ID] {
			continue
		}
		for _, descriptor := range capability.Properties {
			if descriptor.Name == name {
				return descriptor, true
			}
		}
	}
	return strategy.PropertyDescriptor{}, false
}

func (s *Strategy) hasProperty(pack packs.Pack, activation packs.Activation, name string) bool {
	_, ok := s.propertyDescriptor(pack, activation, name)
	return ok
}

// ReadSensors implements strategy.SensorReader by running every enabled sensor
// capability's read action and merging its declared readings.
func (s *Strategy) ReadSensors(ctx context.Context) ([]strategy.SensorReading, error) {
	pack, activation, err := s.loadBound()
	if err != nil {
		return nil, err
	}
	enabled := enabledSet(activation)
	readings := []strategy.SensorReading{}
	for _, capability := range pack.Capabilities {
		if capability.Modality != packs.ModalitySensor || !enabled[capability.ID] {
			continue
		}
		result, err := s.store.Invoke(ctx, pack.ID, capability.ID, "read", nil, packs.InvokeOptions{})
		if err != nil {
			return nil, err
		}
		parsed, err := parseReadings(result.Output)
		if err != nil {
			return nil, fmt.Errorf("capability %s: %w", capability.ID, err)
		}
		readings = append(readings, parsed...)
	}
	return readings, nil
}

func parseReadings(output any) ([]strategy.SensorReading, error) {
	if output == nil {
		return nil, fmt.Errorf("sensor tool returned no JSON output")
	}
	if object, ok := output.(map[string]any); ok {
		if value, exists := object["readings"]; exists {
			output = value
		} else {
			output = []any{object}
		}
	}
	raw, err := json.Marshal(output)
	if err != nil {
		return nil, err
	}
	var decoded []struct {
		Name       string     `json:"name"`
		Value      any        `json:"value"`
		Unit       string     `json:"unit,omitempty"`
		ObservedAt *time.Time `json:"observed_at,omitempty"`
		StateClass string     `json:"state_class,omitempty"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, fmt.Errorf("sensor output is not a reading or readings array: %w", err)
	}
	now := time.Now().UTC()
	readings := make([]strategy.SensorReading, 0, len(decoded))
	for _, item := range decoded {
		if strings.TrimSpace(item.Name) == "" {
			return nil, fmt.Errorf("sensor reading is missing a name")
		}
		observed := item.ObservedAt
		if observed == nil {
			observed = &now
		}
		stateClass := item.StateClass
		if stateClass == "" {
			stateClass = strategy.StateBearing
		}
		readings = append(readings, strategy.SensorReading{Name: item.Name, Value: item.Value, Unit: item.Unit, ObservedAt: observed, StateClass: stateClass})
	}
	return readings, nil
}

// ControlMedia implements strategy.MediaController.
func (s *Strategy) ControlMedia(ctx context.Context, command strategy.MediaCommand) error {
	pack, activation, err := s.loadBound()
	if err != nil {
		return err
	}
	if !slices.Contains(packs.MediaActions(), command.Action) {
		return fmt.Errorf("unsupported media action %q", command.Action)
	}
	vars := map[string]any{"action": command.Action}
	if command.Action == "volume" {
		vars["value"] = command.Value
	}
	_, err = s.invoke(ctx, pack, activation, packs.ModalityMedia, command.Action, vars)
	return err
}

// Observe implements strategy.Observer for packs that declare a screenshot
// capability. The observe tool returns base64 JSON: media_type and data.
func (s *Strategy) Observe(ctx context.Context) (strategy.Frame, error) {
	pack, activation, err := s.loadBound()
	if err != nil {
		return strategy.Frame{}, err
	}
	result, err := s.invoke(ctx, pack, activation, packs.ModalityScreenshot, "observe", nil)
	if err != nil {
		return strategy.Frame{}, err
	}
	object, ok := result.Output.(map[string]any)
	if !ok {
		return strategy.Frame{}, fmt.Errorf("pack %q observe tool returned invalid JSON", pack.ID)
	}
	encoded, _ := object["data"].(string)
	mediaType, _ := object["media_type"].(string)
	if mediaType == "" {
		mediaType = "image/png"
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) == 0 {
		return strategy.Frame{}, fmt.Errorf("pack %q observe tool returned no base64 image data", pack.ID)
	}
	frame := strategy.Frame{Bytes: data, MediaType: mediaType, Timestamp: time.Now().UTC()}
	if config, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
		frame.Width, frame.Height = config.Width, config.Height
	}
	return frame, nil
}
