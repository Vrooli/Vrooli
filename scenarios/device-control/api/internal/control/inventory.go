package control

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/identity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

const defaultInventoryTimeout = 10 * time.Second

func (s *Service) Strategies(ctx context.Context) []strategy.Declaration { return s.registry.List(ctx) }

// StrategyProfile returns one adapter's declared static topology, when present.
// The strategy list exposes it so callers read platform, device classes,
// discovery scopes and component requirements from one query.
func (s *Service) StrategyProfile(id string) (strategy.Profile, bool) {
	if s == nil || s.registry == nil {
		return strategy.Profile{}, false
	}
	return s.registry.Profile(id)
}

// ExecutableSteps binds a declaration to its provider without another probe.
func (s *Service) ExecutableSteps(d strategy.Declaration) []string {
	provider, _ := s.registry.Get(d.StrategyID)
	return s.serviceSteps(strategy.ExecutableStepKinds(provider, d))
}

// UnavailableSteps binds a declaration to its provider and names, per step
// kind, the exact capability or interface it is missing — the negative image
// of ExecutableSteps, so the strategy list answers "why is this step
// unavailable?" without the caller re-deriving it.
func (s *Service) UnavailableSteps(d strategy.Declaration) map[string]string {
	provider, _ := s.registry.Get(d.StrategyID)
	return strategy.StepGapsFor(provider, d)
}

func (s *Service) hasArtifactResolver() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.androidArtifactResolver != nil
}

func (s *Service) serviceSteps(steps []string) []string {
	if !s.hasArtifactResolver() {

		steps = slices.DeleteFunc(steps, func(kind string) bool { return strategy.Operation(kind).Route == strategy.RouteArtifact })
	}
	return steps
}

// StoredDevices includes offline identities without revalidating their routes.
func (s *Service) StoredDevices() []Device {
	out := make([]Device, 0)
	for _, row := range s.devices.List() {
		if (row.Kind == "physical" || row.Kind == "emulator" || row.Kind == "desktop") && !retiredObservation(row) && !strings.HasPrefix(row.ID, "unreachable:") {
			out = append(out, deviceFromRecord(row))
		}
	}
	return out
}

// ActionableDevices returns devices whose Device Control observation is
// current and has at least one actionable transport. Benchmark execution uses
// the same invariant as device operations so stale identities are never
// selected for live trials.
func (s *Service) ActionableDevices() []Device {
	out := make([]Device, 0)
	for _, row := range s.devices.List() {
		if _, ok, err := s.requireCurrentDeviceObservation(row.ID); err != nil || !ok {
			continue
		}
		out = append(out, deviceFromRecord(row))
	}
	return out
}

// CachedDevices restricts the passive inventory to recently actionable routes.
func (s *Service) CachedDevices() []Device {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Device, 0)
	now := time.Now().UTC()
	const maxAge = 15 * time.Minute
	for _, item := range s.devices.ListActionable(now, maxAge) {
		// Restored rows are intentionally marked unreachable until a fresh
		// transport probe completes. Do not present those historical rows as
		// live inventory during the dashboard's first paint.
		if item.Status != strategy.StatusAvailable && item.Health != strategy.StatusAvailable && !hasFreshAvailableTransport(item, now, maxAge) {
			continue
		}
		out = append(out, deviceFromRecord(item))
	}
	return out
}

func hasFreshAvailableTransport(record devicedomain.Record, now time.Time, maxAge time.Duration) bool {
	for _, transport := range record.Transports {
		if transport.Health != strategy.StatusAvailable {
			continue
		}
		if transport.ObservedAt == nil || now.Sub(*transport.ObservedAt) <= maxAge {
			return true
		}
	}
	return false
}

func (s *Service) Verify(ctx context.Context, id string) (strategy.ConformanceReport, error) {
	report, err := s.registry.Verify(ctx, id)
	report.ExecutableStepKinds = s.serviceSteps(report.ExecutableStepKinds)
	return report, err
}

// Discovery holds the inventory gate during a refresh. Release only the general
// service lock around external calls, restoring it even if a provider panics.
func (s *Service) inventoryProbe(probe func()) {
	s.mu.Unlock()
	defer s.mu.Lock()
	probe()
}

type baseEnumeration struct {
	done    chan struct{}
	devices []strategy.Device
	err     error
}

type deviceDescription struct {
	done        chan struct{}
	declaration strategy.Declaration
	err         error
}

func unavailableDeviceDeclaration(base strategy.Declaration) strategy.Declaration {
	caps := make([]strategy.Capability, 0, len(base.Capabilities))
	for name, capability := range base.Capabilities {
		caps = append(caps, strategy.Capability{Name: name, Status: strategy.StatusUnavailable, Reason: "device capability probe failed", NextAction: "Retry the device capability probe", StateClass: capability.StateClass})
	}
	return strategy.UnavailableDeclaration(base.StrategyID, "device capability probe failed", caps, "Retry the device capability probe")
}

func unavailableCapabilities(capabilities []strategy.Capability, reason string) []strategy.Capability {
	result := make([]strategy.Capability, len(capabilities))
	for index, capability := range capabilities {
		capability.Status = strategy.StatusUnavailable
		capability.Reason = reason
		capability.NextAction = "Refresh Device Control transport inventory"
		result[index] = capability
	}
	return result
}

// liveCaptureModes reads the adapter's optional live-workspace interfaces so a
// transport profile declares only the live channels its bound adapter serves.
func liveCaptureModes(adapter strategy.Strategy) []string {
	modes := make([]string, 0, 2)
	if _, ok := adapter.(strategy.WorkspaceLiveCapturer); ok {
		modes = append(modes, "frame-stream")
	}
	if _, ok := adapter.(strategy.WorkspaceH264Capturer); ok {
		modes = append(modes, "h264-stream")
	}
	return modes
}

func routeGapTransports(transports []strategy.DeviceTransport, reason string) []strategy.DeviceTransport {
	result := make([]strategy.DeviceTransport, len(transports))
	for index, transport := range transports {
		transport.Health = strategy.StatusUnavailable
		transport.HealthReason = reason
		transport.Endpoint = ""
		transport.Endpoints = nil
		for name, capability := range transport.Capabilities {
			capability.Status = strategy.StatusUnavailable
			capability.Reason = reason
			capability.NextAction = "Refresh Device Control transport inventory"
			transport.Capabilities[name] = capability
		}
		result[index] = transport
	}
	return result
}

// Each discovered serial has an independent capability profile. Start probes
// together while retaining the original device merge order.
func startDeviceDescriptions(ctx context.Context, scoped strategy.DeviceScoped, devices []strategy.Device, promotedEndpoints map[string]string, limit chan struct{}) []*deviceDescription {
	results := make([]*deviceDescription, len(devices))
	for index, device := range devices {
		if strings.TrimSpace(device.Serial) == "" {
			continue
		}
		if _, duplicate := promotedEndpoints[strings.TrimSpace(firstNonEmpty(device.Endpoint, device.Serial))]; duplicate {
			continue
		}
		result := &deviceDescription{done: make(chan struct{})}
		results[index] = result
		go func(result *deviceDescription, device strategy.Device) {
			defer close(result.done)
			defer func() {
				if recover() != nil {
					result.err = fmt.Errorf("device capability probe panicked")
				}
			}()
			select {
			case limit <- struct{}{}:
				defer func() { <-limit }()
			case <-ctx.Done():
				result.err = ctx.Err()
				return
			}
			if err := ctx.Err(); err != nil {
				result.err = err
				return
			}
			probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			adapter := scoped.ForDevice(device.Serial)
			if restorer, ok := adapter.(interface {
				RestoreWireless(string) strategy.Strategy
			}); ok &&
				device.Transport == "wireless" && device.Endpoint != "" {
				adapter = restorer.RestoreWireless(device.Endpoint)
			}
			result.declaration, result.err = strategy.DescribeInventory(probeCtx, adapter)
		}(result, device)
	}
	return results
}

// Probe independent base transports concurrently, then merge their results in
// declaration order. Endpoint-bound promoted transports are probed separately.
func enumerateBaseStrategies(ctx context.Context, candidates *registry.Registry, declarations []strategy.Declaration, limit chan struct{}) []*baseEnumeration {
	results := make([]*baseEnumeration, len(declarations))
	for index, declaration := range declarations {
		base, ok := candidates.Get(declaration.StrategyID)
		if !ok {
			continue
		}
		enumerator, ok := base.(strategy.Enumerator)
		if !ok {
			continue
		}
		result := &baseEnumeration{done: make(chan struct{})}
		results[index] = result
		go func(result *baseEnumeration, enumerator strategy.Enumerator) {
			defer close(result.done)
			defer func() {
				if recover() != nil {
					result.err = fmt.Errorf("strategy enumeration panicked")
				}
			}()
			select {
			case limit <- struct{}{}:
				defer func() { <-limit }()
			case <-ctx.Done():
				result.err = ctx.Err()
				return
			}
			if err := ctx.Err(); err != nil {
				result.err = err
				return
			}
			result.devices, result.err = enumerator.Enumerate(ctx)
		}(result, enumerator)
	}
	return results
}

// Endpoint-bound adapters have independent probes; starting them together avoids
// spending the entire inventory deadline on whichever device happens to come first.
type promotedDiscovery struct {
	done         chan struct{}
	declaration  strategy.Declaration
	describeErr  error
	devices      []strategy.Device
	enumerateErr error
}

// startPromotedDiscoveries probes every endpoint-bound adapter concurrently.
// An adapter whose endpoint is absent from the adb server (the TV slept, adb was
// restarted) is reconnected once when gate allows, so a durable network
// identity heals instead of lingering as "not present" until an operator
// reruns onboarding.
func startPromotedDiscoveries(ctx context.Context, adapters map[string]strategy.Strategy, limit chan struct{}, gate *reconnectGate) map[string]*promotedDiscovery {
	results := make(map[string]*promotedDiscovery, len(adapters))
	for id, adapter := range adapters {
		result := &promotedDiscovery{done: make(chan struct{})}
		results[id] = result
		go func(id string, adapter strategy.Strategy, result *promotedDiscovery) {
			defer close(result.done)
			defer func() {
				if recover() != nil {
					result.describeErr = fmt.Errorf("promoted device probe panicked")
					result.enumerateErr = result.describeErr
				}
			}()
			select {
			case limit <- struct{}{}:
				defer func() { <-limit }()
			case <-ctx.Done():
				result.describeErr, result.enumerateErr = ctx.Err(), ctx.Err()
				return
			}
			if err := ctx.Err(); err != nil {
				result.describeErr, result.enumerateErr = err, err
				return
			}
			if enumerator, ok := adapter.(strategy.Enumerator); ok {
				result.devices, result.enumerateErr = enumerator.Enumerate(ctx)
				if result.enumerateErr == nil && (len(result.devices) == 0 || (len(result.devices) == 1 && result.devices[0].Health == strategy.HealthUnreachable)) {
					if reconnector, ok := adapter.(strategy.WirelessReconnector); ok && gate.allow(id, time.Now()) {
						reconnectCtx, cancelReconnect := context.WithTimeout(ctx, 15*time.Second)
						reconnectErr := reconnector.ReconnectWireless(reconnectCtx)
						cancelReconnect()
						gate.record(id, time.Now(), reconnectErr == nil)
						if reconnectErr == nil {
							result.devices, result.enumerateErr = enumerator.Enumerate(ctx)
						}
					}
				}
				if result.enumerateErr != nil || len(result.devices) == 0 || (len(result.devices) == 1 && result.devices[0].Health == strategy.HealthUnreachable) {
					result.describeErr = ErrDeviceTargetUnavailable
					return
				}
			}
			probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			result.declaration, result.describeErr = strategy.DescribeInventory(probeCtx, adapter)
			cancel()
		}(id, adapter, result)
	}
	return results
}

// Devices performs a full, explicit integration probe. Inventory readers use StoredDevices.
func (s *Service) Devices(ctx context.Context) []Device {
	devices, _ := s.DiscoverDevices(ctx, "all", "")
	return devices
}

func (s *Service) refreshInventory(ctx context.Context, scan inventoryScan) ([]Device, error) {
	inventoryCtx, finish, err := s.beginDiscovery(ctx)
	if err != nil {
		return nil, err
	}
	defer finish()
	// A phone that just rebooted can be invisible to a stale local adb server.
	// Restart it (rate-limited) so the phone reappears over USB and can be
	// unlocked, before this refresh enumerates.
	if scan.scope == strategy.ScopeAll || scan.includes(s.registry, "android-adb") {
		s.recoverStaleADBServer(inventoryCtx)
	}
	if err := s.selectCast(inventoryCtx, &scan); err != nil {
		return nil, err
	}
	changes := make(map[string]devicedomain.Record)
	candidates := scan.registry(s.registry)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.restoreTransportStrategies()
	var declarations []strategy.Declaration
	s.inventoryProbe(func() { declarations = candidates.List(inventoryCtx) })
	limit := make(chan struct{}, 8)
	adapters := make(map[string]strategy.Strategy, len(s.transportStrategies))
	for id, adapter := range s.transportStrategies {
		if adapter != nil && scan.includes(s.registry, adapter.ID()) && (scan.id == "" || scan.id == id) && scan.adbEndpoint == "" {
			if _, exists := s.devices.Get(id); !exists {
				continue
			}
			adapters[id] = adapter
		}
	}
	var baseResults []*baseEnumeration
	var promotedResults map[string]*promotedDiscovery
	s.inventoryProbe(func() {
		baseResults = enumerateBaseStrategies(inventoryCtx, candidates, declarations, limit)
		promotedResults = startPromotedDiscoveries(inventoryCtx, adapters, limit, s.reconnects)
	})
	declarationByID := make(map[string]strategy.Declaration, len(declarations))
	for _, declaration := range declarations {
		declarationByID[declaration.StrategyID] = declaration
	}
	hostNodeID := s.hostNodeID
	seen := map[string]bool{}
	promotedEndpoints := make(map[string]string, len(s.transportStates))
	for id := range adapters {
		if endpoint := strings.TrimSpace(s.transportStates[id].Endpoint); endpoint != "" {
			promotedEndpoints[endpoint] = id
		}
	}
	for declarationIndex, d := range declarations {
		if base, ok := candidates.Get(d.StrategyID); ok {
			// Enumerate the unscoped adapter as well as any promoted transport
			// adapters. A promoted wireless phone must stay endpoint-bound for
			// its verbs, but it must not hide a concurrently running emulator
			// from the host inventory.
			type inventoryStrategy struct {
				strategy strategy.Strategy
				promoted bool
				deviceID string
			}
			items := []inventoryStrategy{{strategy: base}}
			for deviceID, promoted := range adapters {
				// A composed device may have Cast or another strategy as its
				// current record. Probe the endpoint under its own adapter.
				if promoted.ID() == d.StrategyID {
					items = append(items, inventoryStrategy{strategy: promoted, promoted: true, deviceID: deviceID})
				}
			}
			for _, candidate := range items {
				item := candidate.strategy
				// A promoted wireless adapter is endpoint-bound. Its capability
				// declaration can differ from the base adapter, so use the
				// effective declaration for the devices it enumerates.
				declaration := d
				// The registry already described the base adapter. Endpoint-bound
				// promoted adapters need their own independent capability probe.
				if candidate.promoted {
					result := promotedResults[candidate.deviceID]
					s.inventoryProbe(func() { <-result.done })
					if result.describeErr == nil {
						declaration = result.declaration
					} else {
						declaration = unavailableDeviceDeclaration(d)
					}
				}
				if _, ok := item.(strategy.Enumerator); ok {
					var discovered []strategy.Device
					var enumerateErr error
					if candidate.promoted {
						result := promotedResults[candidate.deviceID]
						discovered, enumerateErr = result.devices, result.enumerateErr
					} else {
						result := baseResults[declarationIndex]
						s.inventoryProbe(func() { <-result.done })
						discovered, enumerateErr = result.devices, result.err
					}
					if enumerateErr != nil && scan.cast != nil {
						if err := inventoryCtx.Err(); err != nil {
							return nil, err
						}
						if scan.retained {
							if err := s.withdrawTransportLocked(inventoryCtx, scan.id, "google-cast", "cast", ErrDeviceTargetUnavailable); err != nil {
								return nil, err
							}
						}
						return nil, ErrDeviceTargetUnavailable
					}
					if enumerateErr == nil {
						if scan.id != "" || scan.adbEndpoint != "" {
							matching := make([]strategy.Device, 0, 1)
							for _, item := range discovered {
								if (scan.id == "" || item.ID == scan.id || scan.cast != nil && item.ID == scan.cast.InventoryID()) && (scan.adbEndpoint == "" || firstNonEmpty(item.Endpoint, item.Serial) == scan.adbEndpoint) {
									if len(matching) > 0 && (matching[0].Endpoint != item.Endpoint || matching[0].Serial != item.Serial) {
										// A duplicate advertisement must not redirect the selected receiver.
										return nil, ErrDeviceTargetUnavailable
									}
									matching = append(matching, item)
								}
							}
							discovered = matching
						}
						var deviceResults []*deviceDescription
						if scoped, scopedOK := item.(strategy.DeviceScoped); scopedOK && !candidate.promoted {
							s.inventoryProbe(func() {
								deviceResults = startDeviceDescriptions(inventoryCtx, scoped, discovered, promotedEndpoints, limit)
							})
						}
						for deviceIndex, discoveredDevice := range discovered {
							if !candidate.promoted {
								if _, duplicate := promotedEndpoints[strings.TrimSpace(firstNonEmpty(discoveredDevice.Endpoint, discoveredDevice.Serial))]; duplicate {
									continue
								}
							}
							deviceDeclaration := declaration
							// An ADB strategy can enumerate several devices, but its
							// declaration probes whichever serial the adapter owns. Use
							// a device-scoped adapter for the unpromoted inventory so
							// emulator capabilities are not inherited from a phone (or
							// vice versa). Promoted transports retain their endpoint-
							// bound declaration above.
							if deviceResults != nil && deviceResults[deviceIndex] != nil {
								result := deviceResults[deviceIndex]
								s.inventoryProbe(func() { <-result.done })
								if result.err == nil {
									deviceDeclaration = result.declaration
								} else {
									deviceDeclaration = unavailableDeviceDeclaration(declaration)
								}
							}
							identityKey := discoveredDevice.IdentityKey
							if identityKey == "" && discoveredDevice.StrategyID == "android-adb" {
								identityKey = discoveredDevice.Serial
							}
							// Locally enumerated devices are owned by this device-control
							// process. HostNodeID is reserved for Bridge-attached
							// peripherals; populating it here makes the lease fence ask
							// Bridge to authorize a local TV that Bridge never registered.
							topology, _ := candidates.Profile(discoveredDevice.StrategyID)
							deviceClass := discoveredDevice.DeviceClass
							if deviceClass == "" && len(topology.DeviceClasses) == 1 {
								deviceClass = topology.DeviceClasses[0]
							}
							record := devicedomain.Record{ID: discoveredDevice.ID, IdentityKey: identityKey, IdentityKind: discoveredDevice.IdentityKind, Claims: claimsForDevice(discoveredDevice), Name: firstNonEmpty(discoveredDevice.Name, discoveredDevice.Model, discoveredDevice.Serial), Kind: deviceKind(discoveredDevice), DeviceClass: deviceClass, Serial: discoveredDevice.Serial, Endpoint: discoveredDevice.Endpoint, Model: discoveredDevice.Model, OSVersion: discoveredDevice.OSVersion, StrategyID: discoveredDevice.StrategyID, Status: discoveredDevice.Health, Health: discoveredDevice.Health, HealthReason: discoveredDevice.HealthReason, Transport: discoveredDevice.Transport, TransportKind: topology.TransportKind, ObservedAt: discoveredDevice.ObservedAt, Capabilities: mapCaps(deviceDeclaration), Operations: append([]string(nil), deviceDeclaration.Operations...), LiveCapture: liveCaptureModes(item), Properties: append([]strategy.PropertyDescriptor(nil), deviceDeclaration.Properties...)}
							if scan.cast != nil {
								record.Transports = discoveredDevice.Transports
								return s.saveCast(inventoryCtx, scan.id, record)
							}
							merged := s.devices.UpsertIdentity(record)
							changes[merged.ID] = merged
							seen[merged.ID] = true
						}
					} else {
						// Enumeration is part of the device contract. Preserve a
						// diagnostic row instead of silently dropping the transport.
						// The synthetic id is transport-scoped and is replaced by a
						// hardware identity as soon as a browse succeeds.
						reason := fmt.Sprintf("%s enumeration failed: %v", d.StrategyID, enumerateErr)
						id := "unreachable:" + d.StrategyID
						merged := s.devices.Upsert(devicedomain.Record{ID: id, IdentityKey: "", Name: d.Description, Kind: "physical", StrategyID: d.StrategyID, Transport: d.StrategyID, Status: strategy.HealthUnreachable, Health: strategy.HealthUnreachable, HealthReason: reason, HostNodeID: hostNodeID, Capabilities: mapCaps(declaration), ObservedAt: time.Now().UTC()})
						seen[merged.ID] = true
					}
				}
			}
		}
	}
	if inventoryCtx.Err() == nil {
		// Missing from a scoped scan says nothing about other transports.
		keep := make(map[string]bool, len(seen))
		for _, item := range s.devices.List() {
			keep[item.ID] = seen[item.ID] || !scan.includes(s.registry, item.StrategyID) ||
				(scan.id != "" && item.ID != scan.id) || (scan.adbEndpoint != "" && firstNonEmpty(item.Endpoint, item.Serial) != scan.adbEndpoint) ||
				(scan.scope != strategy.ScopeAll && item.HostNodeID != "" && item.BridgeID == "") || s.isRoutedGuestDevice(item.ID)
			for _, profile := range item.Transports {
				if !scan.includes(s.registry, profile.StrategyID) {
					keep[item.ID] = true
				}
			}
		}
		s.devices.MarkAbsentExcept(time.Now().UTC(), keep, func(item devicedomain.Record) string {
			if item.HostNodeID != "" {
				return "device not present on host node " + item.HostNodeID
			}
			return "device not present on host node local"
		})
	}
	out := make([]Device, 0)
	for _, item := range s.devices.ListActionable(time.Now().UTC(), 15*time.Minute) {
		if seen[item.ID] || scan.scope == "all" {
			out = append(out, deviceFromRecord(item))
		}
	}
	if (scan.scope == "all" || scan.scope == "bridge") && s.attached != nil {
		reader := s.attached
		var attached []AttachedDevice
		var err error
		s.inventoryProbe(func() {
			if scan.id != "" {
				var d AttachedDevice
				d, err = reader.Get(inventoryCtx, scan.id)
				if err == nil && !d.Revoked && d.TrustState == "trusted" {
					attached = []AttachedDevice{d}
				}
				return
			}
			attached, err = reader.List(inventoryCtx)
		})
		if err != nil {
			s.bridgeInventoryErr = fmt.Sprintf("list Bridge attached devices: %v", err)
			// A failed bridge lookup must not manufacture a pseudo-device beside
			// locally enumerated physical devices. Consumers expect one row per
			// real device. Keep the failure in the diagnostics projection so a
			// healthy local device cannot hide a broken federation edge.
			if len(out) == 0 {
				out = append(out, Device{ID: "bridge", Name: "Bridge attached-device registry", Kind: "bridge", Status: strategy.StatusUnavailable, Health: "unreachable", HealthReason: "bridge host node is unavailable", Capabilities: make([]strategy.Capability, 0), ObservedAt: time.Now().UTC()})
			}
		} else {
			s.bridgeInventoryErr = ""
			out = s.mergeAttachments(scan, attached, out, seen, changes, declarationByID)
		}
	}
	// Keep the promoted route selected when this refresh verified it. Copy the
	// whole observation so a Cast or USB summary cannot be relabeled wireless.
	for i := range out {
		id := out[i].ID
		result := promotedResults[id]
		if result == nil || result.enumerateErr != nil {
			continue
		}
		for _, device := range result.devices {
			if device.Health != strategy.StatusAvailable || device.Transport != "wireless" {
				continue
			}
			record, found := s.devices.Get(id)
			if !found {
				continue
			}
			for _, profile := range record.Transports {
				if profile.StrategyID != device.StrategyID || profile.Name != device.Transport || profile.Endpoint != device.Endpoint {
					continue
				}
				record.StrategyID, record.Transport, record.Endpoint, record.Serial = device.StrategyID, device.Transport, device.Endpoint, device.Serial
				record.Status, record.Health, record.HealthReason = device.Health, device.Health, device.HealthReason
				record.Capabilities = mapCaps(strategy.Declaration{Capabilities: profile.Capabilities})
				record.Operations, record.Properties = profile.Operations, profile.Properties
				record.OSVersion = firstNonEmpty(device.OSVersion, record.OSVersion)
				record.DeviceClass = firstNonEmpty(record.DeviceClass, device.DeviceClass)
				record.TransportKind = firstNonEmpty(record.TransportKind, profile.TransportKind)
				if enrolled, ok := s.transportStates[id]; ok && enrolled.Endpoint != device.Endpoint {
					enrolled.Endpoint, enrolled.Serial, enrolled.UpdatedAt = device.Endpoint, device.Serial, device.ObservedAt
					if err := s.persistInventory(inventoryCtx, &enrolled); err == nil {
						s.transportStates[id] = enrolled
					}
				}
				out[i] = deviceFromRecord(s.devices.Upsert(record))
				break
			}
		}
	}
	if err := inventoryCtx.Err(); err != nil {
		return out, err
	}
	records := make([]devicedomain.Record, 0, len(changes))
	for _, record := range changes {
		records = append(records, record)
	}
	return out, s.persistInventory(inventoryCtx, nil, records...)
}

func claimsForDevice(device strategy.Device) []identity.IdentityClaim {
	kind := strings.TrimSpace(device.IdentityKind)
	if kind == "" && device.StrategyID == "android-adb" {
		kind = string(identity.ADBSerial)
	}
	value := strings.TrimSpace(device.IdentityKey)
	if value == "" && kind == string(identity.ADBSerial) {
		value = strings.TrimSpace(device.Serial)
	}
	if kind == "" || value == "" {
		return nil
	}
	claim, err := identity.NewClaim(kind, value, device.StrategyID, "observed")
	if err != nil {
		return nil
	}
	return []identity.IdentityClaim{claim}
}

// DescribeDevice returns a known identity without requiring discovery of every
// other device. Historical observations remain historical; this read does not
// manufacture a new reachability or capability timestamp.
func (s *Service) DescribeDevice(ctx context.Context, id string) (Device, error) {
	id = strings.TrimSpace(id)
	resolved, err := s.resolveDeviceID(id)
	if err != nil {
		return Device{}, err
	}
	id = resolved
	if record, found := s.devices.Get(id); found {
		s.touchRoutedGuest(id)
		return deviceFromRecord(record), nil
	}
	return Device{}, fmt.Errorf("unknown device %q", id)
}

// CorrelationCandidates is a diagnostic-only projection. Candidates are
// deliberately not folded into durable identity until an owner confirms a
// hardware claim through MergeDevices.
func (s *Service) CorrelationCandidates(ctx context.Context) []devicedomain.CorrelationCandidate {
	return s.devices.CorrelationCandidates(time.Now().UTC())
}

func (s *Service) DiagnosticDevices(ctx context.Context) []Device {
	records := s.devices.Diagnostics(time.Now().UTC(), 15*time.Minute)
	out := make([]Device, 0, len(records))
	for _, record := range records {
		out = append(out, deviceFromRecord(record))
	}
	s.mu.Lock()
	bridgeErr := s.bridgeInventoryErr
	s.mu.Unlock()
	if bridgeErr != "" {
		out = append(out, Device{ID: "bridge-inventory", Name: "Bridge attached-device registry", Kind: "bridge", Status: strategy.StatusUnavailable, Health: strategy.HealthUnreachable, HealthReason: bridgeErr, Capabilities: make([]strategy.Capability, 0), ObservedAt: time.Now().UTC()})
	}
	return out
}

func adbDeviceKind(serial string) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(serial)), "emulator-") {
		return "emulator"
	}
	return "physical"
}

// deviceKind resolves a target's class from the adapter's own classification.
// An adapter that enumerates a non-serial target (an iOS simulator, a desktop
// session) declares its Kind; only an adapter that has not classified a target
// falls back to the Android serial heuristic. The control plane never branches
// on a strategy id to decide a device class.
func deviceKind(device strategy.Device) string {
	if kind := strings.TrimSpace(device.Kind); kind != "" {
		return kind
	}
	return adbDeviceKind(device.Serial)
}

// ForgetDevice removes a retained identity only when the owner explicitly
// requests it. Device discovery never calls this path, preserving stable ids
// across disconnects and adb-server restarts.
func (s *Service) ForgetDevice(ctx context.Context, id string) (bool, error) {
	unlockInventory, err := s.lockInventory(ctx)
	if err != nil {
		return false, err
	}
	defer unlockInventory()
	id = strings.TrimSpace(id)
	finish, err := s.beginIdentityChange(id)
	if err != nil {
		return false, err
	}
	var forgotten bool
	defer func() { finish(err == nil && forgotten) }()
	forgotten, err = s.devices.ForgetWithPersistence(id, func() error { return s.persistForget(ctx, id) })
	if err != nil || !forgotten {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clearRouteLocked(id)
	delete(s.auditAliases, id)
	for canonical, aliases := range s.auditAliases {
		delete(aliases, id)
		if len(aliases) == 0 {
			delete(s.auditAliases, canonical)
		}
	}
	return true, nil
}

func mapCaps(d strategy.Declaration) []strategy.Capability {
	names := make([]string, 0, len(d.Capabilities))
	for n := range d.Capabilities {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]strategy.Capability, 0, len(names))
	for _, n := range names {
		capability := d.Capabilities[n]
		capability.Name = n
		out = append(out, capability)
	}
	return out
}

// Bridge owns the attachment identity and trust. Only a current local
// observation can supply the endpoint, operation set and transport health.
// In particular a Bridge-only refresh cannot relabel or re-age a USB route.
func (s *Service) mergeAttachments(scan inventoryScan, attached []AttachedDevice, out []Device, seen map[string]bool, changes map[string]devicedomain.Record, declarations map[string]strategy.Declaration) []Device {
	const routeGap = currentRouteObservationGap + "; attached-device route unavailable"
	positions := make(map[string]int, len(out))
	for i, row := range out {
		positions[row.ID] = i
	}
	bySerial := make(map[string]string)
	for _, row := range s.devices.List() {
		if row.Kind == "physical" {
			if serial := row.ADBSerialClaim(); serial != "" {
				bySerial[serial] = row.ID
			}
		}
	}
	for _, d := range attached {
		android := strings.EqualFold(d.Kind, "android")
		if d.ID == "" || d.Kind == "" || d.HostNodeID == "" || (scan.id != "" && (d.ID != scan.id || !android)) {
			continue
		}
		row, found := s.devices.Get(d.ID)
		if android && d.Serial != "" {
			if id := bySerial[d.Serial]; id != "" {
				if found && id != row.ID {
					continue
				}
				row, found = s.devices.Get(id)
			}
		}
		if found {
			// A list refresh must never rebind a previously paired device or
			// transfer a local route to an unrelated platform or serial.
			if row.Kind != "physical" || (row.HostNodeID != "" && row.HostNodeID != d.HostNodeID) ||
				(row.BridgeID != "" && (row.BridgeID != d.ID || row.BridgeKind != d.Kind)) ||
				firstNonEmpty(row.ADBSerialClaim(), row.Serial) != d.Serial {
				continue
			}
		} else {
			row = devicedomain.Record{ID: d.ID, Kind: "physical", Serial: d.Serial, Transport: d.Transport, ObservedAt: time.Now().UTC()}
			if android {
				row.StrategyID = "android-adb"
				row.IdentityKey = d.Serial
				row.Claims = claimsForDevice(strategy.Device{Serial: d.Serial, StrategyID: row.StrategyID})
				row.Capabilities = mapCaps(declarations[row.StrategyID])
			}
		}
		row.Name = firstNonEmpty(d.Name, row.Name)
		row.Model = firstNonEmpty(row.Model, d.Name)
		row.OSVersion = firstNonEmpty(d.OSVersion, row.OSVersion)
		row.HostNodeID, row.BridgeID, row.BridgeKind = d.HostNodeID, d.ID, d.Kind
		if !found || (!seen[row.ID] && scan.scope == "all") || len(row.Transports) == 0 {
			row.Status, row.Health, row.HealthReason = strategy.StatusUnavailable, "degraded", routeGap
			row.Capabilities = unavailableCapabilities(row.Capabilities, routeGap)
			row.Endpoint = ""
			row.Transports = routeGapTransports(row.Transports, routeGap)
		}
		merged := s.devices.Upsert(row)
		changes[merged.ID] = merged
		if serial := merged.ADBSerialClaim(); serial != "" {
			bySerial[serial] = merged.ID
		}
		if i, ok := positions[merged.ID]; ok {
			out[i] = deviceFromRecord(merged)
		} else {
			positions[merged.ID] = len(out)
			out = append(out, deviceFromRecord(merged))
		}
	}
	return out
}
