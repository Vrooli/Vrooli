package control

import (
	"context"
	"fmt"
	"strings"
	"time"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	identitydomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/identity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func (s *Service) strategyForDevice(deviceID string) (strategy.Strategy, bool) {
	if strat, ok := s.deviceStrategy(deviceID); ok {
		s.touchRoutedGuest(deviceID)
		return strat, true
	}
	if strat, ok := s.registry.Get(deviceID); ok {
		return strat, true
	}
	record, ok := s.devices.Get(deviceID)
	if !ok || legacyEmulatorRecord(record) {
		return nil, false
	}
	strat, ok := s.registry.Get(record.StrategyID)
	if !ok {
		return nil, false
	}
	if scoped, ok := strat.(strategy.DeviceScoped); ok && record.Serial != "" {
		return scoped.ForDevice(record.Serial), true
	}
	return strat, true
}

// hasTransportStrategy reports whether an endpoint-bound transport strategy is
// registered (restoring persisted state first) for the device. It is used to
// decide whether an unselected transport can default to wireless.
func (s *Service) hasTransportStrategy(deviceID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.restoreTransportStrategies()
	_, ok := s.transportStrategies[deviceID]
	return ok
}

// strategyForFlow resolves a requested transport profile against the durable
// identity. Promotion keeps the legacy wireless endpoint-bound strategy
// separate, while ordinary composed identities can select any named profile.
func (s *Service) strategyForFlow(deviceID, requestedTransport string) (strategy.Strategy, bool) {
	return s.strategyForRoute(deviceID, requestedTransport, false)
}

// strategyForEffect is used after current route validation on operations
// that execute under a Device Control lease.
func (s *Service) strategyForEffect(deviceID, requestedTransport string) (strategy.Strategy, bool) {
	return s.strategyForRoute(deviceID, requestedTransport, true)
}

// A flow can outlast a discovery result or a pairing credential. Resolve
// connection-backed effects again before each attempt under the active lease.
func (s *Service) flowEffectStrategy(ctx context.Context, session Session, transport string, selected strategy.Strategy) (strategy.Strategy, error) {
	if _, connectionBacked := selected.(strategy.LeaseEffectPreparer); !connectionBacked {
		return selected, nil
	}
	route, err := s.requireCurrentEffectRoute(session.DeviceID, transport)
	if err != nil {
		return nil, err
	}
	adapter, ok, err := s.leasedEffectStrategy(ctx, session, session.DeviceID, route)
	if err != nil {
		return nil, err
	}
	if !ok || adapter.ID() != selected.ID() {
		return nil, noCurrentEffectRoute(session.DeviceID)
	}
	return adapter, nil
}

// leasedEffectStrategy reuses the Android TV Remote connection only inside
// one still-held lease. The route is resolved afresh before this method, and
// the reuse key includes the currently loaded pairing credential and exact
// observed endpoint. Other strategy types retain their existing lifetimes.
func (s *Service) leasedEffectStrategy(ctx context.Context, session Session, deviceID, requestedTransport string) (strategy.Strategy, bool, error) {
	adapter, ok := s.strategyForEffect(deviceID, requestedTransport)
	if !ok {
		return nil, false, nil
	}
	preparer, connectionBacked := adapter.(strategy.LeaseEffectPreparer)
	if !connectionBacked {
		return adapter, true, nil
	}
	prepared, key, err := preparer.PrepareLeaseEffect(ctx)
	s.sessionMu.Lock()
	_, current, held := s.operationLeaseLocked(ctx, session, deviceID)
	if !held {
		s.sessionMu.Unlock()
		return nil, false, fmt.Errorf("lease is no longer held")
	}
	previous := s.leaseEffectAdapters[session.ID]
	if err == nil && key != "" && previous.deviceID == deviceID && previous.key == key {
		s.sessionMu.Unlock()
		return previous.adapter, true, nil
	}
	if previous.timer != nil {
		previous.timer.Stop()
	}
	// Unpairing or a failed credential lookup also invalidates an existing
	// negotiation, even though there is no replacement connection.
	if err != nil || key == "" {
		delete(s.leaseEffectAdapters, session.ID)
		s.sessionMu.Unlock()
		closeEffectAdapter(previous.adapter)
		if err != nil {
			return nil, false, err
		}
		return prepared, true, nil
	}
	if s.leaseEffectAdapters == nil {
		s.leaseEffectAdapters = make(map[string]leasedEffectAdapter)
	}
	entry := leasedEffectAdapter{deviceID: deviceID, key: key, adapter: prepared}
	entry.timer = time.AfterFunc(time.Until(current.ExpiresAt), func() {
		s.closeExpiredLeaseEffectAdapter(session.ID, key)
	})
	s.leaseEffectAdapters[session.ID] = entry
	s.sessionMu.Unlock()
	closeEffectAdapter(previous.adapter)
	return prepared, true, nil
}

func closeEffectAdapter(adapter strategy.Strategy) {
	if closer, ok := adapter.(interface{ Close() error }); ok {
		_ = closer.Close()
	}
}

// closeLeaseEffectAdapterLocked is called while sessionMu is held whenever a
// lease becomes terminal or expires, so a negotiated input connection cannot
// outlive the authority whose route established it.
func (s *Service) closeLeaseEffectAdapterLocked(sessionID string) {
	if adapter, ok := s.leaseEffectAdapters[sessionID]; ok {
		delete(s.leaseEffectAdapters, sessionID)
		if adapter.timer != nil {
			adapter.timer.Stop()
		}
		closeEffectAdapter(adapter.adapter)
	}
}

func (s *Service) closeExpiredLeaseEffectAdapter(sessionID, key string) {
	s.sessionMu.Lock()
	entry, exists := s.leaseEffectAdapters[sessionID]
	if !exists || entry.key != key {
		s.sessionMu.Unlock()
		return
	}
	if session, held := s.sessions[sessionID]; held && session.State == "held" && time.Now().Before(session.ExpiresAt) {
		entry.timer = time.AfterFunc(time.Until(session.ExpiresAt), func() {
			s.closeExpiredLeaseEffectAdapter(sessionID, key)
		})
		s.leaseEffectAdapters[sessionID] = entry
		s.sessionMu.Unlock()
		return
	}
	delete(s.leaseEffectAdapters, sessionID)
	s.sessionMu.Unlock()
	closeEffectAdapter(entry.adapter)
}

func (s *Service) strategyForRoute(deviceID, requestedTransport string, bindObservedRemote bool) (strategy.Strategy, bool) {
	implicitTransport := strings.TrimSpace(requestedTransport) == ""
	requestedTransport = strings.ToLower(strings.TrimSpace(requestedTransport))
	record, ok := s.devices.Get(deviceID)
	if ok && legacyEmulatorRecord(record) {
		return nil, false
	}
	if override, found := s.deviceStrategy(deviceID); found && ok {
		s.touchRoutedGuest(deviceID)
		if requestedTransport == "" || requestedTransport == "usb" || requestedTransport == strings.ToLower(strings.TrimSpace(record.Transport)) ||
			requestedTransport == strings.ToLower(strings.TrimSpace(record.StrategyID)) {
			return override, true
		}
		return nil, false
	}
	if !ok {
		if requestedTransport == "" || requestedTransport == "usb" {
			return s.strategyForDevice(deviceID)
		}
		return nil, false
	}
	if requestedTransport == "" {
		// Default an unselected transport to the device's current transport. A
		// composed identity's selected REST/mDNS transport is the natural default
		// for a modality-specific device. A wireless device resolves to its
		// endpoint-bound transport when one is registered — this covers both a
		// USB-promoted phone and a directly-onboarded network TV/box, the latter
		// of which has no USB base to fall back to. USB remains the default only
		// when no wireless strategy is available.
		requestedTransport = strings.ToLower(strings.TrimSpace(record.Transport))
		if requestedTransport == "" {
			requestedTransport = "usb"
		}
		if requestedTransport == "wireless" && !s.hasTransportStrategy(deviceID) {
			requestedTransport = "usb"
		}
	}
	if requestedTransport == "wireless" && record.Transport == "wireless" {
		if profile, found := transportProfile(record, requestedTransport); found && profile.Health == strategy.StatusUnavailable {
			if implicitTransport {
				if usb, ok := s.knownSerialAndroidUSB(deviceID); ok {
					return usb, true
				}
			}
			return nil, false
		}
		s.mu.Lock()
		s.restoreTransportStrategies()
		deferred, promoted := s.transportStrategies[deviceID]
		s.mu.Unlock()
		return deferred, promoted
	}
	for _, profile := range record.Transports {
		name := strings.ToLower(strings.TrimSpace(profile.Name))
		strategyID := strings.ToLower(strings.TrimSpace(profile.StrategyID))
		if requestedTransport != name && requestedTransport != strategyID {
			continue
		}
		if profile.Health == strategy.StatusUnavailable {
			return nil, false
		}
		if bindObservedRemote && strategyID == "android-tv-remote" && exactRemoteObservation(record, profile) {
			base, _ := s.registry.Get(profile.StrategyID)
			if scoper, ok := base.(strategy.ObservedDeviceScoper); ok {
				return scoper.ScopeObservedDevice(record.Serial, profile.Endpoint), true
			}
		}
		return s.strategyForTransportProfile(record, profile)
	}
	if requestedTransport != "usb" && requestedTransport != strings.ToLower(strings.TrimSpace(record.Transport)) && requestedTransport != strings.ToLower(strings.TrimSpace(record.StrategyID)) {
		return nil, false
	}
	base, ok := s.registry.Get(record.StrategyID)
	if !ok {
		return nil, false
	}
	if scoped, ok := base.(strategy.DeviceScoped); ok && record.Serial != "" {
		return scoped.ForDevice(record.Serial), true
	}
	return base, true
}

func transportProfile(record devicedomain.Record, transport string) (strategy.DeviceTransport, bool) {
	for _, profile := range record.Transports {
		if strings.EqualFold(strings.TrimSpace(profile.Name), strings.TrimSpace(transport)) {
			return profile, true
		}
	}
	return strategy.DeviceTransport{}, false
}

func exactRemoteObservation(record devicedomain.Record, profile strategy.DeviceTransport) bool {
	// An independently observed Remote record supplies the pairing identity
	// and endpoint together. Other records still need discovery to
	// resolve the Remote transport's identity.
	if record.StrategyID != "android-tv-remote" || record.Kind != "physical" ||
		record.HostNodeID != "" || record.Transport != profile.Name ||
		record.Endpoint == "" || record.Endpoint != profile.Endpoint {
		return false
	}
	serial := strings.TrimSpace(record.Serial)
	claim := identitydomain.IdentityClaim{Kind: identitydomain.ClaimKind(record.IdentityKind), Value: serial}
	if claim.Kind != identitydomain.BluetoothMAC || !claim.Valid() ||
		!strings.EqualFold(record.ID, "android-tv:"+serial) || !strings.EqualFold(record.IdentityKey, serial) {
		return false
	}
	now := time.Now().UTC()
	observed := record.ObservedAt
	if profile.ObservedAt != nil {
		observed = *profile.ObservedAt
	}
	return strings.EqualFold(profile.Health, strategy.StatusAvailable) && recentRouteObservation(record.ObservedAt, now) &&
		recentRouteObservation(observed, now)
}

func (s *Service) strategyForTransportProfile(record devicedomain.Record, profile strategy.DeviceTransport) (strategy.Strategy, bool) {
	if override, found := s.deviceStrategy(record.ID); found {
		s.touchRoutedGuest(record.ID)
		return override, true
	}
	base, found := s.registry.Get(profile.StrategyID)
	if !found {
		return nil, false
	}
	if scoper, ok := base.(strategy.ReceiverTargetScoper); ok {
		receiver, valid := retainedCast(record, profile)
		if !valid {
			return nil, false
		}
		return scoper.ScopeReceiverTarget(receiver), true
	}
	// Apply the durable hardware identity before endpoint scoping. A composed
	// identity can have a different primary serial and several live endpoints.
	serial := record.Serial
	if strings.EqualFold(profile.StrategyID, "android-adb") {
		serial = firstNonEmpty(record.ADBSerialClaim(), record.Serial)
	}
	if scoped, ok := base.(strategy.DeviceScoped); ok && serial != "" {
		base = scoped.ForDevice(serial)
	}
	if restorer, ok := base.(interface {
		RestoreWireless(string) strategy.Strategy
	}); ok &&
		profile.Endpoint != "" && strings.EqualFold(profile.Name, "wireless") {
		return restorer.RestoreWireless(profile.Endpoint), true
	}
	if endpointScoped, ok := base.(interface {
		ForEndpoint(string) strategy.Strategy
	}); ok && profile.Endpoint != "" {
		base = endpointScoped.ForEndpoint(profile.Endpoint)
	}
	return base, true
}

// A legacy emulator record only proved ownership of an ADB port. Keep its
// audit and evidence addressable, but never route a lease through that port.
func legacyEmulatorRecord(record devicedomain.Record) bool {
	return record.StrategyID == "android-adb" && adbDeviceKind(record.Serial) == "emulator" && !identitydomain.IsAndroidAVD(record.Serial)
}

// adbSerialClaim returns the hardware serial an identity carries as an
// adb-serial claim, or "" when it has none.
