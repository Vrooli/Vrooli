package control

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/googlecast"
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
	cast        *googlecast.Device
	id          string // only the selected, server-observed service or retained device
	adbEndpoint string // only a verified boot receipt or an enrolled endpoint
	adbSerial   string // enrolled identity, independent of the address
}

func (p inventoryScan) includes(id string) bool {
	switch p.scope {
	case "all":
		return true
	case "android":
		return id == "android-adb"
	case "google-tv":
		if p.cast != nil {
			return id == "google-cast"
		}
		if p.id != "" {
			return (strings.HasPrefix(p.id, "android-tv:") && id == "android-tv-remote") || (strings.HasPrefix(p.id, "google-cast:") && id == "google-cast")
		}
		return id == "android-tv-remote" || id == "google-cast"
	case "ios":
		return id == "ios-xcuitest" || id == "ios-mirror"
	case "ios-simulator":
		return id == "ios-simctl"
	case "desktop":
		return id == "host-desktop"
	case "home-assistant":
		return id == "home-assistant-rest"
	}
	return false
}

func (p inventoryScan) registry(all *registry.Registry) *registry.Registry {
	if p.scope == "all" {
		return all
	}
	var selected []strategy.Strategy
	for _, adapter := range all.Strategies() {
		if !p.includes(adapter.ID()) {
			continue
		}
		if adb, ok := adapter.(*androidadb.Adapter); ok && p.adbEndpoint != "" {
			adapter = adb.ForInventoryEndpoint(p.adbEndpoint, p.adbSerial)
		}
		if cast, ok := adapter.(*googlecast.Strategy); ok && p.cast != nil {
			adapter = cast.ForReceiver(*p.cast)
		}
		selected = append(selected, adapter)
	}
	return registry.New(selected...)
}

// DiscoverDevices restricts both capability probes and enumeration to the
// requested transports. A selected TV or Cast ID never supplies an endpoint.
func (s *Service) DiscoverDevices(ctx context.Context, scope, id string) ([]Device, error) {
	switch scope {
	case "android", "google-tv", "desktop", "ios", "ios-simulator", "home-assistant", "all":
	default:
		return nil, ErrDiscoveryScope
	}
	if id != "" {
		prefix, key, ok := strings.Cut(id, ":")
		if scope != "google-tv" || !ok || (prefix != "android-tv" && prefix != "google-cast") ||
			key == "" || len(id) > 512 || strings.ContainsAny(id, "/\\?#\r\n\t\x00") {
			return nil, ErrDiscoveryScope
		}
	}
	rows, err := s.refreshInventory(ctx, inventoryScan{scope: scope, id: id})
	if err == nil && (scope == "all" || scope == "android") {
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
	scan := inventoryScan{scope: deviceFromRecord(row).OnboardingKind, id: id, retained: true}
	switch row.StrategyID {
	case "android-adb":
		scan.scope, scan.adbEndpoint = "android", firstNonEmpty(row.Endpoint, row.Serial)
		scan.adbSerial = firstNonEmpty(row.ADBSerialClaim(), row.Serial)
		if scan.adbEndpoint == "" {
			return Device{}, ErrDeviceTargetUnavailable
		}
	case "host-desktop":
		scan.scope = "desktop"
	case "home-assistant-rest":
		scan.scope = "home-assistant"
	case "android-tv-remote", "google-cast", "ios-simctl", "ios-xcuitest", "ios-mirror":
	default:
		return Device{}, ErrDeviceTargetUnavailable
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
