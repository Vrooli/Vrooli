package control

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

var ErrDiscoveryScope = errors.New("choose a supported device discovery scope")

// A scan is an explicit operation. A snapshot never fans out to a transport,
// retries a saved connection or starts a long-running observer.
func (s *Service) DeviceTargetSnapshot(ctx context.Context, owner string) ([]DeviceTarget, bool) {
	return s.listDeviceTargets(ctx, owner, false), s.targetDiscovery.active()
}

type inventoryScan struct {
	scope       string
	retained    bool
	cast        *strategy.DiscoveredTarget
	id          string // only the selected, server-observed service or retained device
	adbEndpoint string // only a verified boot receipt or an enrolled endpoint
	adbSerial   string // enrolled identity, independent of the address
}

// includes reports whether an adapter id belongs to this scan's scope. Scope
// membership is the adapter's declared Profile, so a new adapter joins a scope
// by declaring it rather than by editing this function.
func (p inventoryScan) includes(all *registry.Registry, id string) bool {
	if p.scope == strategy.ScopeAll {
		return true
	}
	profile, ok := all.Profile(id)
	if !ok || !profile.DeclaresScope(p.scope) {
		return false
	}
	// A selected TV or Cast id narrows the google-tv scope to one adapter.
	if p.scope == strategy.ScopeGoogleTV {
		if p.cast != nil {
			return id == "google-cast"
		}
		if p.id != "" {
			return (strings.HasPrefix(p.id, "android-tv:") && id == "android-tv-remote") || (strings.HasPrefix(p.id, "google-cast:") && id == "google-cast")
		}
	}
	return true
}

func (p inventoryScan) registry(all *registry.Registry) *registry.Registry {
	if p.scope == strategy.ScopeAll {
		return all
	}
	var selected []strategy.Strategy
	for _, adapter := range all.Strategies() {
		if !p.includes(all, adapter.ID()) {
			continue
		}
		if scoper, ok := adapter.(strategy.InventoryEndpointScoper); ok && p.adbEndpoint != "" {
			adapter = scoper.ScopeInventoryEndpoint(p.adbEndpoint, p.adbSerial)
		}
		if scoper, ok := adapter.(strategy.ReceiverTargetScoper); ok && p.cast != nil {
			adapter = scoper.ScopeReceiverTarget(*p.cast)
		}
		selected = append(selected, adapter)
	}
	return registry.New(selected...)
}

// DiscoverDevices restricts both capability probes and enumeration to the
// requested transports. A selected TV or Cast ID never supplies an endpoint.
func (s *Service) DiscoverDevices(ctx context.Context, scope, id string) ([]Device, error) {
	// The accepted scopes are the declared vocabulary, so a new scope reaches
	// this path by being declared rather than by editing a switch.
	if !strategy.IsDiscoveryScope(scope) && scope != strategy.ScopeAll {
		return nil, ErrDiscoveryScope
	}
	if id != "" {
		prefix, key, ok := strings.Cut(id, ":")
		if scope != strategy.ScopeGoogleTV || !ok || (prefix != "android-tv" && prefix != "google-cast") ||
			key == "" || len(id) > 512 || strings.ContainsAny(id, "/\\?#\r\n\t\x00") {
			return nil, ErrDiscoveryScope
		}
	}
	rows, err := s.refreshInventory(ctx, inventoryScan{scope: scope, id: id})
	if err == nil && (scope == strategy.ScopeAll || scope == strategy.ScopeAndroid) {
		// A plugged-in phone that lost Wireless Debugging on reboot heals
		// itself, so unplugging still leaves it reachable.
		s.healWirelessOnUSB(ctx)
	}
	if err == nil && id != "" && (len(rows) != 1 || strings.HasPrefix(rows[0].ID, "unreachable:")) {
		return nil, ErrDeviceTargetUnavailable
	}
	return rows, err
}

func (s *Service) beginDiscovery(ctx context.Context) (context.Context, func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	timeout := s.inventoryTimeout
	if timeout <= 0 {
		timeout = defaultInventoryTimeout
	}
	discoveryCtx, cancel := context.WithTimeout(ctx, timeout)
	unlock, err := s.lockInventory(discoveryCtx)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	if !s.targetDiscovery.begin(cancel) {
		unlock()
		cancel()
		return nil, nil, context.Canceled
	}
	return discoveryCtx, func() {
		s.targetDiscovery.finish()
		unlock()
		cancel()
	}, nil
}

// The inventory gate permits exactly one scan. Retain its cancellation
// and completion signals for lifecycle drain, never beyond its caller.
type deviceTargetDiscovery struct {
	mu     sync.Mutex
	done   chan struct{}
	cancel context.CancelFunc
	closed bool
}

func (d *deviceTargetDiscovery) begin(cancel context.CancelFunc) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return false
	}
	d.done, d.cancel = make(chan struct{}), cancel
	return true
}

func (d *deviceTargetDiscovery) finish() {
	d.mu.Lock()
	defer d.mu.Unlock()
	close(d.done)
	d.done, d.cancel = nil, nil
}

func (d *deviceTargetDiscovery) stop() <-chan struct{} {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = true
	if d.cancel != nil {
		d.cancel()
	}
	return d.done
}

func (d *deviceTargetDiscovery) stopped() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.closed
}

func (d *deviceTargetDiscovery) active() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.done != nil
}

// ReconnectDevice verifies the stored identity only. Unknown IDs and Bridge
// records cannot fall back to a broader host probe.
func (s *Service) ReconnectDevice(ctx context.Context, id string) (Device, error) {
	row, ok := s.devices.Get(id)
	if !ok || row.ID != id || !localDeviceRoute(row) || strings.HasPrefix(id, "unreachable:") {
		return Device{}, ErrDeviceTargetUnknown
	}
	if row.BridgeID != "" {
		if err := s.verifyBridgeIdentity(ctx, id, attachmentOf(row)); err != nil {
			return Device{}, err
		}
	}
	if s.hasTransportStrategy(id) {
		device, err := s.ReconnectWireless(ctx, id)
		if err == nil {
			return device, nil
		}
		// A changed DHCP address on a classic-TCP transport cannot be found by
		// mDNS. Re-derive the endpoint from the device's other transports (a
		// Cast receiver's current IP, say) and verify the enrolled serial
		// before giving up, so a moved TV heals without a manual re-onboard.
		if ctx.Err() == nil {
			if recovered, recoverErr := s.reconnectAlternateEndpoint(ctx, row, err); recoverErr == nil {
				return recovered, nil
			}
		}
		return Device{}, err
	}
	// The reconnect scan scope is the adapter's declared discovery scope; an
	// adapter with no declared scope has no reconnect route.
	scan := inventoryScan{scope: s.registry.ScopeOf(row.StrategyID), id: id, retained: true}
	if scan.scope == "" {
		return Device{}, ErrDeviceTargetUnavailable
	}
	if row.StrategyID == "android-adb" {
		scan.adbEndpoint = firstNonEmpty(row.Endpoint, row.Serial)
		scan.adbSerial = firstNonEmpty(row.ADBSerialClaim(), row.Serial)
		if scan.adbEndpoint == "" {
			return Device{}, ErrDeviceTargetUnavailable
		}
	}
	observed, err := s.refreshInventory(ctx, scan)
	if err != nil {
		return Device{}, err
	}
	for _, device := range observed {
		if device.ID == id {
			return device, nil
		}
	}
	return Device{}, ErrDeviceTargetUnavailable
}
