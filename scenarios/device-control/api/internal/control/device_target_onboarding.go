package control

import (
	"context"

	"device-control/strategy"
)

// DiscoverPhysicalDeviceTargets uses the Device Control inventory, which
// retains enrolled identities and verifies Android transports. The workspace
// needs neither raw ADB diagnostics nor serials to guide USB authorization.
func (s *Service) DiscoverPhysicalDeviceTargets(ctx context.Context, owner string) ([]DeviceTarget, error) {
	adapter, _ := s.registry.Get("android-adb")
	if _, canEnumerate := adapter.(strategy.Enumerator); !canEnumerate {
		return nil, ErrDeviceTargetUnavailable
	}
	inventory, err := s.refreshDevices(ctx)
	targets := s.listDeviceTargets(owner, true)
	if err != nil {
		return targets, ErrDeviceTargetUnavailable
	}
	for _, item := range inventory {
		if item.ID == "unreachable:android-adb" && item.ObservedAt.Equal(item.LastSeenAt) {
			// Browsing may fail while a previously enrolled route still works.
			// Return the known targets and let the gateway mark discovery degraded.
			return targets, ErrDeviceTargetUnavailable
		}
	}
	return targets, nil
}

// ReconnectDeviceTarget recovers the selected Android identity through its
// existing transport. A stopped emulator can be launched from its profile.
func (s *Service) ReconnectDeviceTarget(ctx context.Context, id, owner string) (DeviceTarget, error) {
	record, err := s.deviceTarget(id)
	if err != nil {
		return DeviceTarget{}, err
	}
	if deviceFromRecord(record).Kind != "emulator" {
		return s.ReconnectPhysicalDeviceTarget(ctx, id, owner)
	}
	target, err := s.GetDeviceTarget(ctx, id, owner)
	if err != nil {
		return DeviceTarget{}, err
	}
	if target.Availability != "ready" {
		if _, err := s.refreshDevices(ctx); err != nil {
			return DeviceTarget{}, ErrDeviceTargetUnavailable
		}
		target, err = s.GetDeviceTarget(ctx, id, owner)
		if err != nil {
			return DeviceTarget{}, err
		}
	}
	return s.resumeAndroidEmulator(ctx, target, owner)
}

// ReconnectPhysicalDeviceTarget recovers the enrolled route for this exact
// identity. Wireless reconnect verifies the stored hardware identity. USB
// recovery observes the current host connection after the operator authorizes
// it on Android. Neither path grants control or sends input.
func (s *Service) ReconnectPhysicalDeviceTarget(ctx context.Context, id, owner string) (DeviceTarget, error) {
	record, err := s.deviceTarget(id)
	if err != nil || deviceFromRecord(record).Kind != "physical" {
		return DeviceTarget{}, ErrDeviceTargetUnknown
	}
	target, err := s.GetDeviceTarget(ctx, id, owner)
	if err != nil || target.Availability == "ready" {
		return target, err
	}
	if record.Transport == "wireless" {
		if _, err := s.ReconnectWireless(ctx, id); err != nil {
			return DeviceTarget{}, ErrDeviceTargetUnavailable
		}
	} else {
		if _, err := s.refreshDevices(ctx); err != nil {
			return DeviceTarget{}, ErrDeviceTargetUnavailable
		}
	}
	if ctx.Err() != nil {
		return DeviceTarget{}, ErrDeviceTargetUnavailable
	}
	return s.GetDeviceTarget(ctx, id, owner)
}
