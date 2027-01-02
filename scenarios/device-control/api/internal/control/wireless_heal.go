package control

import (
	"context"
	"strings"
	"time"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// healWirelessOnUSB re-enables Android Wireless Debugging on a phone that is
// currently reachable over USB but has it switched off. A phone reboot turns
// the setting off, so a plugged-in phone heals itself instead of needing a
// manual step before it can be used wirelessly again. Rate-limited per device
// so a phone that genuinely does not support native wireless debugging is not
// re-probed on every inventory read.
func (s *Service) healWirelessOnUSB(ctx context.Context) {
	if s == nil || s.devices == nil {
		return
	}
	now := time.Now()
	for _, record := range s.devices.ListActionable(now, 15*time.Minute) {
		if !recordHasTransportKind(record, strategy.TransportKindADB) || record.Kind != "physical" {
			continue
		}
		if !freshUSBTransport(record, now) {
			continue
		}
		if !s.wirelessHeal.allow(record.ID, now) {
			continue
		}
		s.enableNativeWireless(ctx, record)
		// Enforce the cooldown regardless of outcome; re-enabling an already-on
		// setting is a harmless no-op, and the gate keeps it rare.
		s.wirelessHeal.record(record.ID, now, false)
	}
}

func freshUSBTransport(record devicedomain.Record, now time.Time) bool {
	for _, transport := range record.Transports {
		if !strings.EqualFold(strings.TrimSpace(transport.Name), "usb") {
			continue
		}
		if transport.Health != strategy.StatusAvailable {
			continue
		}
		if transport.ObservedAt != nil && now.Sub(*transport.ObservedAt) > 15*time.Minute {
			continue
		}
		return true
	}
	return false
}

// enableNativeWireless turns on native Wireless Debugging through the USB-bound
// adapter. Unsupported Android versions and an already-enabled setting both
// return an error or a no-op, which is expected and ignored here.
func (s *Service) enableNativeWireless(ctx context.Context, record devicedomain.Record) {
	if s == nil || s.registry == nil {
		return
	}
	serial := firstNonEmpty(record.ADBSerialClaim(), record.Serial)
	if strings.TrimSpace(serial) == "" {
		return
	}
	for _, base := range s.registry.Strategies() {
		adapter := base
		if scoped, ok := base.(strategy.DeviceScoped); ok {
			adapter = scoped.ForDevice(serial)
		}
		setter, ok := adapter.(strategy.WirelessDebuggingController)
		if !ok {
			continue
		}
		_ = setter.SetWirelessDebugging(ctx, true)
		return
	}
}
