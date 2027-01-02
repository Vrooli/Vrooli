package control

import (
	"fmt"
	"strings"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
)

// crossNodeIdentityMatches reports whether a stored device record carries the
// selector as a stable cross-node identity. Remote dispatch names a device by
// its hardware serial or Bridge attachment id so the node can locate its own
// inventory row without sharing local ids.
func crossNodeIdentityMatches(record devicedomain.Record, selector string) bool {
	selector = strings.TrimSpace(selector)
	if selector == "" {
		return false
	}
	for _, candidate := range []string{record.Serial, record.ADBSerialClaim(), record.BridgeID, record.IdentityKey} {
		if candidate = strings.TrimSpace(candidate); candidate != "" && strings.EqualFold(candidate, selector) {
			return true
		}
	}
	return false
}

// resolveDeviceID maps an exact durable device id or a unique cross-node
// identity (hardware serial, ADB serial claim, Bridge attachment id, or
// identity key) to the local inventory id. Unknown selectors are returned
// unchanged so existing callers keep their own not-found errors; ambiguous
// identities fail closed rather than guessing a device.
func (s *Service) resolveDeviceID(selector string) (string, error) {
	selector = strings.TrimSpace(selector)
	if selector == "" {
		return "", fmt.Errorf("device is required")
	}
	if s == nil || s.devices == nil {
		return selector, nil
	}
	if _, found := s.devices.Get(selector); found {
		return selector, nil
	}
	var matches []string
	for _, record := range s.devices.List() {
		if crossNodeIdentityMatches(record, selector) {
			matches = append(matches, record.ID)
		}
	}
	switch len(matches) {
	case 0:
		return selector, nil
	case 1:
		return matches[0], nil
	default:
		return "", fmt.Errorf("device selector %q matches more than one device", selector)
	}
}
