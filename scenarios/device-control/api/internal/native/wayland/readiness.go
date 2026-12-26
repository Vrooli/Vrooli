package wayland

import (
	"context"
	"slices"
	"time"

	"github.com/godbus/dbus/v5"
)

// CheckSharing verifies the two interfaces used by the compositor without
// creating a portal session or activating a service from a readiness poll.
func (b *Backend) CheckSharing(ctx context.Context) error {
	if b.closed.Load() || b.conn == nil {
		return ErrUnavailable
	}
	bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var running bool
	bus := b.conn.BusObject()
	if bus.CallWithContext(bounded, "org.freedesktop.DBus.NameHasOwner", dbus.FlagNoAutoStart, portalName).Store(&running) != nil {
		return ErrUnavailable
	}
	if !running {
		// A D-Bus service can start when an operator opens a
		// session. Its interfaces can only be checked after activation.
		var names []string
		if bus.CallWithContext(bounded, "org.freedesktop.DBus.ListActivatableNames", dbus.FlagNoAutoStart).Store(&names) != nil || !slices.Contains(names, portalName) {
			return ErrUnavailable
		}
		return nil
	}
	const requiredDevices = deviceKeyboard | devicePointer
	if b.portalUint(bounded, "org.freedesktop.portal.ScreenCast", "AvailableSourceTypes")&1 == 0 ||
		b.portalUint(bounded, "org.freedesktop.portal.RemoteDesktop", "AvailableDeviceTypes")&requiredDevices != requiredDevices {
		return ErrUnavailable
	}
	return nil
}
