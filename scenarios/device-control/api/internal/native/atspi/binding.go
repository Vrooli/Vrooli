package atspi

import (
	"context"
	"encoding/hex"
	"github.com/godbus/dbus/v5"
	"time"
)

// DialBound verifies the daemon's immutable bus identity against protected
// bootstrap. A daemon replacement at the same path requires explicit rebinding.
func DialBound(ctx context.Context, path, busID string, peerGuard func(context.Context, uint32, uint32) error) (*dbus.Conn, error) {
	id, err := hex.DecodeString(busID)
	if err != nil || len(id) != 16 {
		return nil, ErrRefused
	}
	conn, err := Dial(ctx, path, peerGuard)
	if err != nil {
		return nil, err
	}
	check, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var actual string
	if conn.BusObject().CallWithContext(check, "org.freedesktop.DBus.GetId", dbus.FlagNoAutoStart).Store(&actual) != nil || actual != busID {
		conn.Close()
		return nil, ErrRefused
	}
	return conn, nil
}

// RegistryID is used only at explicit local enrollment. A session bus also
// answers GetId, so require the AT-SPI registry without activating it. Runtime
// callers use DialBound with this pin and never refresh it on an ID mismatch.
func RegistryID(ctx context.Context, path string, check func(context.Context) error) (string, error) {
	if check == nil {
		return "", ErrRefused
	}
	conn, err := Dial(ctx, path, func(ctx context.Context, _, _ uint32) error { return check(ctx) })
	if err != nil {
		return "", err
	}
	defer conn.Close()
	bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var registry bool
	if err = conn.BusObject().CallWithContext(bounded, "org.freedesktop.DBus.NameHasOwner", dbus.FlagNoAutoStart, "org.a11y.atspi.Registry").Store(&registry); err != nil || !registry {
		return "", ErrRefused
	}
	var busID string
	if err = conn.BusObject().CallWithContext(bounded, "org.freedesktop.DBus.GetId", dbus.FlagNoAutoStart).Store(&busID); err != nil {
		return "", ErrRefused
	}
	if id, err := hex.DecodeString(busID); err != nil || len(id) != 16 {
		return "", ErrRefused
	}
	return busID, nil
}
