package control

import (
	"context"
	"fmt"
	"strings"
	"time"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// PromoteWireless changes transport on an existing USB-onboarded identity
// only after the strategy verifies the same serial over its wireless endpoint.
func (s *Service) PromoteWireless(ctx context.Context, id string) (Device, error) {
	unlockInventory, err := s.lockInventory(ctx)
	if err != nil {
		return Device{}, err
	}
	defer unlockInventory()
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.devices.Get(strings.TrimSpace(id))
	if !ok {
		return Device{}, fmt.Errorf("unknown device %q", id)
	}
	if record.Transport != "usb" {
		hasKnownUSB := false
		for _, profile := range record.Transports {
			if profile.Name == "usb" && profile.StrategyID == record.StrategyID && record.Serial != "" {
				hasKnownUSB = true
				break
			}
		}
		if !hasKnownUSB {
			return Device{}, fmt.Errorf("device %q must have a known serial-bound USB transport before wireless promotion", id)
		}
	}
	base, ok := s.registry.Get(record.StrategyID)
	if !ok {
		return Device{}, fmt.Errorf("strategy %q is unavailable", record.StrategyID)
	}
	if scoped, ok := base.(strategy.DeviceScoped); ok && record.Serial != "" {
		base = scoped.ForDevice(record.Serial)
	} else if record.Transport != "usb" {
		return Device{}, fmt.Errorf("device %q cannot re-promote without a serial-scoped USB strategy", id)
	}
	promoter, ok := base.(interface{ PromoteWireless(context.Context) error })
	if !ok {
		return Device{}, fmt.Errorf("strategy %q does not support wireless transport", record.StrategyID)
	}
	if err := promoter.PromoteWireless(ctx); err != nil {
		return Device{}, err
	}
	endpointProvider, ok := base.(interface{ WirelessEndpoint() string })
	if !ok || strings.TrimSpace(endpointProvider.WirelessEndpoint()) == "" {
		return Device{}, fmt.Errorf("strategy %q did not expose a verified wireless endpoint", record.StrategyID)
	}
	state := transportState{DeviceID: id, Serial: record.Serial, StrategyID: record.StrategyID, Transport: "wireless", Endpoint: strings.TrimSpace(endpointProvider.WirelessEndpoint()), UpdatedAt: time.Now().UTC()}
	if err := s.persistInventory(ctx, &state); err != nil {
		return Device{}, err
	}
	s.transportStrategies[id] = base
	s.transportStates[id] = state
	record.Transport = "wireless"
	record.Endpoint = state.Endpoint
	record.ObservedAt = state.UpdatedAt
	record.Status = strategy.StatusAvailable
	record.Health = strategy.StatusAvailable
	record.HealthReason = "wireless ADB transport verified against the onboarded serial"
	return deviceFromRecord(s.devices.UpsertIdentity(record)), nil
}

// OnboardNetworkADB adopts a directly-addressable Android ADB endpoint (classic
// TCP ADB on port 5555 for an Android TV or TV box, or Wireless Debugging/TLS)
// as a first-class governed device. It runs the strategy's verified connect,
// derives the stable identity from the hardware serial, probes live
// capabilities, and persists an endpoint-bound transport so subsequent
// state/app-lifecycle/actuation verbs route through the same profile. The
// network I/O runs before the inventory lock is taken.
func (s *Service) OnboardNetworkADB(ctx context.Context, endpoint string) (Device, error) {
	endpoint = strings.TrimSpace(endpoint)
	base, ok := s.registry.Get("android-adb")
	if !ok {
		return Device{}, fmt.Errorf("android-adb strategy is unavailable")
	}
	factory, ok := base.(interface {
		NewNetworkTransport() strategy.Strategy
	})
	if !ok {
		return Device{}, fmt.Errorf("android-adb strategy does not support network onboarding")
	}
	adapter := factory.NewNetworkTransport()
	onboarder, ok := adapter.(interface {
		ConnectNetwork(context.Context, string) (strategy.Device, error)
	})
	if !ok {
		return Device{}, fmt.Errorf("android-adb strategy does not support network onboarding")
	}
	discovered, err := onboarder.ConnectNetwork(ctx, endpoint)
	if err != nil {
		return Device{}, err
	}
	declaration, err := strategy.DescribeInventory(ctx, adapter)
	if err != nil {
		return Device{}, fmt.Errorf("probe onboarded endpoint capabilities: %w", err)
	}

	unlockInventory, err := s.lockInventory(ctx)
	if err != nil {
		return Device{}, err
	}
	defer unlockInventory()
	s.mu.Lock()
	defer s.mu.Unlock()
	identityKey := discovered.IdentityKey
	if identityKey == "" {
		identityKey = discovered.Serial
	}
	topology, _ := s.registry.Profile(discovered.StrategyID)
	record := devicedomain.Record{
		ID: discovered.ID, IdentityKey: identityKey, IdentityKind: discovered.IdentityKind,
		Claims: claimsForDevice(discovered), Name: discovered.Model, Kind: deviceKind(discovered),
		DeviceClass: discovered.DeviceClass, TransportKind: topology.TransportKind,
		Serial: discovered.Serial, Endpoint: discovered.Endpoint, Model: discovered.Model,
		OSVersion: discovered.OSVersion, StrategyID: discovered.StrategyID,
		Status: strategy.StatusAvailable, Health: strategy.StatusAvailable,
		HealthReason: "network ADB endpoint verified against the device serial",
		Transport:    discovered.Transport, ObservedAt: time.Now().UTC(),
		Capabilities: mapCaps(declaration),
		Operations:   append([]string(nil), declaration.Operations...),
		Properties:   append([]strategy.PropertyDescriptor(nil), declaration.Properties...),
	}
	if record.Name == "" {
		record.Name = record.Serial
	}
	merged := s.devices.UpsertIdentity(record)
	state := transportState{DeviceID: merged.ID, Serial: discovered.Serial, StrategyID: adapter.ID(), Transport: discovered.Transport, Endpoint: discovered.Endpoint, UpdatedAt: time.Now().UTC()}
	if err := s.persistInventory(ctx, &state, merged); err != nil {
		return Device{}, err
	}
	s.transportStrategies[merged.ID] = adapter
	s.transportStates[merged.ID] = state

	return deviceFromRecord(merged), nil
}

// PairWireless completes Android's one-time wireless-debugging pairing and
// adopts the paired phone as a first-class device. Pairing is the phone-side
// step the connect ladder cannot perform for the operator; the durable identity
// is still derived from the verified hardware serial via OnboardNetworkADB.
func (s *Service) PairWireless(ctx context.Context, pairingEndpoint, code string) (Device, error) {
	base, ok := s.registry.Get("android-adb")
	if !ok {
		return Device{}, fmt.Errorf("android-adb strategy is unavailable")
	}
	factory, ok := base.(interface {
		NewNetworkTransport() strategy.Strategy
	})
	if !ok {
		return Device{}, fmt.Errorf("android-adb strategy does not support network onboarding")
	}
	adapter := factory.NewNetworkTransport()
	pairer, ok := adapter.(interface {
		PairWireless(context.Context, string, string) (string, error)
	})
	if !ok {
		return Device{}, fmt.Errorf("android-adb strategy does not support wireless pairing")
	}
	endpoint, err := pairer.PairWireless(ctx, pairingEndpoint, code)
	if err != nil {
		return Device{}, err
	}
	return s.OnboardNetworkADB(ctx, endpoint)
}

// ReconnectWireless revalidates a promoted wireless transport, allows the
// Android adapter to replace a stale endpoint through authenticated mDNS
// discovery, and re-promotes through a known serial-bound USB profile when a
// legacy TCP listener stopped after reboot. Identity remains bound to the
// onboarded serial.
func (s *Service) ReconnectWireless(ctx context.Context, id string) (Device, error) {
	id = strings.TrimSpace(id)
	unlockInventory, err := s.lockInventory(ctx)
	if err != nil {
		return Device{}, err
	}
	defer unlockInventory()
	s.mu.Lock()
	s.restoreTransportStrategies()
	record, ok := s.devices.Get(strings.TrimSpace(id))
	adapter, hasAdapter := s.transportStrategies[id]
	s.mu.Unlock()
	if !ok {
		return Device{}, fmt.Errorf("unknown device %q", id)
	}
	if !hasAdapter {
		return Device{}, fmt.Errorf("device %q has no promoted wireless transport", id)
	}
	reconnector, ok := adapter.(strategy.WirelessReconnector)
	if !ok {
		return Device{}, fmt.Errorf("strategy %q does not support wireless reconnect", record.StrategyID)
	}
	repromoted := false
	if err := reconnector.ReconnectWireless(ctx); err != nil {
		if ctx.Err() != nil {
			return Device{}, err
		}
		usbAdapter, attempted, promoteErr := s.repromoteWirelessFromKnownUSB(ctx, record, adapter.ID())
		if !attempted {
			if stateErr := s.recordWirelessReconnectFailure(ctx, id, adapter.ID(), err); stateErr != nil {
				return Device{}, fmt.Errorf("wireless reconnect failed (%v); could not record degraded route: %w", err, stateErr)
			}
			return Device{}, err
		}
		if promoteErr != nil {
			if stateErr := s.recordWirelessReconnectFailure(ctx, id, adapter.ID(), promoteErr); stateErr != nil {
				return Device{}, fmt.Errorf("wireless reconnect failed (%v); USB recovery failed (%v); could not record degraded route: %w", err, promoteErr, stateErr)
			}
			return Device{}, fmt.Errorf("wireless reconnect failed (%v); USB recovery promotion failed: %w", err, promoteErr)
		}
		adapter = usbAdapter
		repromoted = true
	}
	endpointProvider, ok := adapter.(interface{ WirelessEndpoint() string })
	if !ok || strings.TrimSpace(endpointProvider.WirelessEndpoint()) == "" {
		return Device{}, fmt.Errorf("strategy %q did not expose a verified wireless endpoint", record.StrategyID)
	}
	// Reconnect proves identity and reachability. Probe capabilities on that
	// verified endpoint instead of carrying forward a stale capability set.
	declaration, err := strategy.DescribeInventory(ctx, adapter)
	if err != nil {
		return Device{}, fmt.Errorf("probe reconnected endpoint: %w", err)
	}
	if declaration.Status != strategy.StatusAvailable {
		return Device{}, fmt.Errorf("reconnected endpoint is not available: %s", declaration.Status)
	}
	state := transportState{DeviceID: id, Serial: firstNonEmpty(record.ADBSerialClaim(), record.Serial), StrategyID: adapter.ID(), Transport: "wireless", Endpoint: strings.TrimSpace(endpointProvider.WirelessEndpoint()), UpdatedAt: time.Now().UTC()}
	if err := s.persistInventory(ctx, &state); err != nil {
		return Device{}, err
	}
	s.mu.Lock()
	s.transportStates[id] = state
	s.transportStrategies[id] = adapter
	record.Status = strategy.StatusAvailable
	record.Health = strategy.StatusAvailable
	record.HealthReason = "wireless ADB endpoint reconnected and identity verified"
	if repromoted {
		record.HealthReason = "legacy wireless ADB re-enabled over the known USB transport and identity verified"
	}
	// Attribute the new observation to the recovered adapter even when Cast
	// currently supplies the composed device's summary fields.
	record.StrategyID = state.StrategyID
	record.Transport = state.Transport
	record.Serial = state.Serial
	record.Endpoint = state.Endpoint
	record.ObservedAt = state.UpdatedAt
	record.Capabilities = mapCaps(declaration)
	record.Operations = append([]string(nil), declaration.Operations...)
	record.Properties = append([]strategy.PropertyDescriptor(nil), declaration.Properties...)
	updated := s.devices.UpsertIdentity(record)
	s.mu.Unlock()
	return deviceFromRecord(updated), nil
}

func (s *Service) recordWirelessReconnectFailure(ctx context.Context, deviceID, strategyID string, cause error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.withdrawTransportLocked(ctx, deviceID, strategyID, "wireless", cause)
}

// Withdraw only the route that failed. A composed device remains usable
// through its other current profiles and retains the failed route for
// future reconnects. Call while holding s.mu.
func (s *Service) withdrawTransportLocked(ctx context.Context, deviceID, strategyID, transport string, cause error) error {
	now := time.Now().UTC()
	reason := transport + " reconnect failed: " + cause.Error()
	record, found := s.devices.Get(deviceID)
	if !found {
		return fmt.Errorf("device %q disappeared while recording reconnect failure", deviceID)
	}
	matched := false
	for index := range record.Transports {
		profile := &record.Transports[index]
		if !strings.EqualFold(profile.Name, transport) || (strategyID != "" && profile.StrategyID != strategyID) {
			continue
		}
		profile.Health = strategy.StatusUnavailable
		profile.HealthReason = reason
		profile.ObservedAt = strategy.TimePtr(now)
		profile.Capabilities = unavailableCapabilityMap(profile.Capabilities, reason)
		matched = true
	}
	if !matched {
		capabilities := map[string]strategy.Capability{}
		if strings.EqualFold(record.Transport, transport) {
			for _, capability := range record.Capabilities {
				capabilities[capability.Name] = capability
			}
		}
		topology, _ := s.registry.Profile(strategyID)
		record.Transports = append(record.Transports, strategy.DeviceTransport{
			Name: transport, StrategyID: strategyID, TransportKind: topology.TransportKind, DeviceClass: record.DeviceClass, Endpoint: record.Endpoint,
			Health: strategy.StatusUnavailable, HealthReason: reason,
			ObservedAt: strategy.TimePtr(now), Capabilities: unavailableCapabilityMap(capabilities, reason),
		})
	}
	otherRouteAvailable := false
	for _, profile := range record.Transports {
		if strings.EqualFold(profile.Name, transport) || !profileAvailable(profile) {
			continue
		}
		observedAt := record.ObservedAt
		if profile.ObservedAt != nil {
			observedAt = *profile.ObservedAt
		}
		if recentRouteObservation(observedAt, now) {
			otherRouteAvailable = true
			break
		}
	}
	record.ObservedAt = now
	record.HealthReason = reason
	if !otherRouteAvailable {
		record.Status = strategy.StatusUnavailable
		record.Health = "degraded"
		record.Capabilities = unavailableCapabilities(record.Capabilities, reason)
	} else {
		// Preserve device-level readiness from another current route while
		// making the failed route visible as a degraded transport.
		record.Status = strategy.StatusAvailable
		record.Health = "degraded"
	}
	// Update the existing identity without re-merging the aggregate device
	// health into each transport profile; UpsertIdentity would otherwise turn
	// this failed profile back into `degraded` and make it routable.
	updated := s.devices.Upsert(record)
	if err := s.persistInventory(ctx, nil, updated); err != nil {
		return fmt.Errorf("persist degraded %s transport profile: %w", transport, err)
	}
	return nil
}

func unavailableCapabilityMap(capabilities map[string]strategy.Capability, reason string) map[string]strategy.Capability {
	result := make(map[string]strategy.Capability, len(capabilities))
	for name, capability := range capabilities {
		capability.Status = strategy.StatusUnavailable
		capability.Reason = reason
		capability.NextAction = "Refresh Device Control transport inventory"
		result[name] = capability
	}
	return result
}

// repromoteWirelessFromKnownUSB recovers legacy Android ADB-over-TCP after a
// phone reboot. The operation is permitted only for the same serial-bound USB
// profile that established the durable identity; the strategy verifies that
// serial again before the endpoint can be persisted.
func (s *Service) repromoteWirelessFromKnownUSB(ctx context.Context, record devicedomain.Record, strategyID string) (strategy.Strategy, bool, error) {
	serial := firstNonEmpty(record.ADBSerialClaim(), record.Serial)
	knownUSB := false
	for _, profile := range record.Transports {
		if profile.Name == "usb" && profile.StrategyID == strategyID && serial != "" {
			knownUSB = true
			break
		}
	}
	if !knownUSB {
		return nil, false, nil
	}
	base, ok := s.registry.Get(strategyID)
	if !ok {
		return nil, true, fmt.Errorf("strategy %q is unavailable", strategyID)
	}
	scoped, ok := base.(strategy.DeviceScoped)
	if !ok {
		return nil, true, fmt.Errorf("strategy %q cannot bind USB recovery to the enrolled serial", strategyID)
	}
	usbAdapter := scoped.ForDevice(serial)
	promoter, ok := usbAdapter.(interface{ PromoteWireless(context.Context) error })
	if !ok {
		return nil, true, fmt.Errorf("strategy %q does not support USB wireless promotion", strategyID)
	}
	if err := promoter.PromoteWireless(ctx); err != nil {
		return nil, true, err
	}
	return usbAdapter, true, nil
}
