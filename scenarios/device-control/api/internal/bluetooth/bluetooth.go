// Package bluetooth owns the host's Bluetooth adapter boundary. It speaks to
// BlueZ over D-Bus behind a narrow Backend interface so pairing and discovery
// can be tested without hardware and so no caller has to shell out to
// bluetoothctl.
package bluetooth

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var (
	// ErrNoAdapter means BlueZ reported no Bluetooth adapter on this host.
	ErrNoAdapter = errors.New("no Bluetooth adapter is available")
	// ErrPoweredOff means the adapter exists but is powered off.
	ErrPoweredOff = errors.New("Bluetooth adapter is powered off")
	// ErrDeviceNotFound means no BlueZ device matches the address.
	ErrDeviceNotFound = errors.New("Bluetooth device not found; start discovery and put it in pairing mode")
	// ErrInvalidAddress means the address is not a Bluetooth MAC.
	ErrInvalidAddress = errors.New("address must be a Bluetooth MAC such as AA:BB:CC:DD:EE:FF")
	// ErrUnavailable means the host Bluetooth service could not be reached.
	ErrUnavailable = errors.New("Bluetooth service is unavailable")
)

var macPattern = regexp.MustCompile(`^[0-9A-F]{2}(:[0-9A-F]{2}){5}$`)

// NormalizeAddress upper-cases and validates a Bluetooth MAC address.
func NormalizeAddress(address string) (string, error) {
	normalized := strings.ToUpper(strings.TrimSpace(address))
	if strings.Contains(normalized, "-") {
		normalized = strings.ReplaceAll(normalized, "-", ":")
	}
	if !macPattern.MatchString(normalized) {
		return "", ErrInvalidAddress
	}
	return normalized, nil
}

// AdapterInfo is the operator-facing state of the host Bluetooth adapter.
type AdapterInfo struct {
	Path         string `json:"path,omitempty"`
	Address      string `json:"address,omitempty"`
	Name         string `json:"name,omitempty"`
	Alias        string `json:"alias,omitempty"`
	Powered      bool   `json:"powered"`
	Discoverable bool   `json:"discoverable"`
	Pairable     bool   `json:"pairable"`
	Discovering  bool   `json:"discovering"`
}

// Device is one Bluetooth peer reported by BlueZ. Controller is derived from
// the declared icon class, not guessed from a display name.
type Device struct {
	Address         string   `json:"address"`
	Name            string   `json:"name,omitempty"`
	Alias           string   `json:"alias,omitempty"`
	Icon            string   `json:"icon,omitempty"`
	Paired          bool     `json:"paired"`
	Trusted         bool     `json:"trusted"`
	Connected       bool     `json:"connected"`
	Class           uint32   `json:"class,omitempty"`
	RSSI            *int16   `json:"rssi,omitempty"`
	Adapter         string   `json:"adapter,omitempty"`
	Appearance      uint16   `json:"appearance,omitempty"`
	Modalias        string   `json:"modalias,omitempty"`
	ManufacturerIDs []uint16 `json:"manufacturer_ids,omitempty"`
	Controller      bool     `json:"controller"`
}

// Backend is the narrow host Bluetooth surface. Implementations must bound
// discovery, never pair without an explicit Pair call, and clean up any
// pairing agent they register.
type Backend interface {
	Adapter(context.Context) (AdapterInfo, error)
	StartDiscovery(context.Context) error
	StopDiscovery(context.Context) error
	Devices(context.Context) ([]Device, error)
	Pair(context.Context, string) (Device, error)
	Forget(context.Context, string) error
}

// IsControllerIdentity classifies a peer from declared BlueZ evidence: the
// HID appearance value, Microsoft/USB modalias, HID service UUIDs or vendor
// advertising data can identify a controller before its name resolves.
func IsControllerIdentity(icon string, class uint32, appearance uint16, modalias string, manufacturerIDs []uint16) bool {
	if IsController(icon, class) {
		return true
	}
	if appearance == 0x03c3 || appearance == 0x03c4 {
		return true
	}
	lower := strings.ToLower(strings.TrimSpace(modalias))
	if strings.HasPrefix(lower, "usb:v045e") || strings.HasPrefix(lower, "bluetooth:v045e") {
		return true
	}
	for _, id := range manufacturerIDs {
		if id == 0x0006 {
			return true
		}
	}
	return false
}

// IsController classifies a BlueZ device using its declared icon class and
// Bluetooth Class of Device, never its human name.
func IsController(icon string, class uint32) bool {
	icon = strings.ToLower(strings.TrimSpace(icon))
	if strings.HasPrefix(icon, "input-gaming") || strings.HasPrefix(icon, "input-joystick") || strings.HasPrefix(icon, "input-gamepad") {
		return true
	}
	if strings.Contains(icon, "controller") {
		return true
	}
	// Class of Device: major class 0x05 is Peripheral; minor 0x04 is
	// joystick and 0x08 is gamepad.
	if class>>8&0x1f == 0x05 {
		minor := class >> 2 & 0x3f
		if minor == 0x04 || minor == 0x08 {
			return true
		}
	}
	return false
}

// FilterControllers keeps controller peers unless includeAll is set.
func FilterControllers(devices []Device, includeAll bool) []Device {
	out := make([]Device, 0, len(devices))
	for _, device := range devices {
		if includeAll || device.Controller {
			out = append(out, device)
		}
	}
	return out
}

func describeError(operation string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", operation, err)
}
