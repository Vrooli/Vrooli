package control

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/browsertarget"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/hostdesktop"
)

const browserTargetTransport = "browser"

// SetBrowserTargets supplies the managed browser target service used when an
// operator addresses a browser target as a live agent device. The target
// service remains the owner of browser authority, frames, input and lifecycle.
func (s *Service) SetBrowserTargets(targets browsertarget.TargetService) {
	s.mu.Lock()
	s.browserTargets = targets
	s.mu.Unlock()
}

// resolveAgentSessionDevice maps the explicit browser:<target-id> selector to
// a synthetic device registration, leaving ordinary device selectors on the
// existing identity resolution path. The bool reports whether the selector
// named a browser target.
func (s *Service) resolveAgentSessionDevice(ctx context.Context, owner, selector string) (string, error) {
	selector = strings.TrimSpace(selector)
	if selector == hostdesktop.ID {
		deviceID, _, err := s.ensureDesktopAgentDevice(ctx, owner, selector)
		return deviceID, err
	}
	if !strings.HasPrefix(selector, browsertarget.DevicePrefix) {
		return s.resolveDeviceID(selector)
	}
	deviceID, _, err := s.ensureBrowserTargetDevice(ctx, owner, selector)
	return deviceID, err
}

// ensureAgentSessionDevice refreshes an externally owned live-session device
// before observation, action or delegated execution. Ordinary inventory
// devices require no refresh.
func (s *Service) ensureAgentSessionDevice(ctx context.Context, owner, deviceID string) (string, bool, error) {
	normalized := strings.TrimSpace(deviceID)
	if normalized == hostdesktop.ID {
		return s.ensureDesktopAgentDevice(ctx, owner, normalized)
	}
	if strings.HasPrefix(normalized, browsertarget.DevicePrefix) {
		return s.ensureBrowserTargetDevice(ctx, owner, normalized)
	}
	return normalized, false, nil
}

// ensureBrowserTargetDevice registers or refreshes one managed browser target
// as a Device Control device. The synthetic record carries only facts declared
// by the browser target service, and the per-device strategy override maps
// observe/state/tap/key/text onto the target's own claimed operations. Calling
// this again refreshes the observation window and reattaches after a restart.
func (s *Service) ensureBrowserTargetDevice(ctx context.Context, owner, deviceID string) (string, bool, error) {
	deviceID = strings.TrimSpace(deviceID)
	if !strings.HasPrefix(deviceID, browsertarget.DevicePrefix) {
		return deviceID, false, nil
	}
	s.mu.Lock()
	targets := s.browserTargets
	s.mu.Unlock()
	if targets == nil {
		return "", true, fmt.Errorf("managed browser targets are not configured")
	}
	rawID := strings.TrimPrefix(deviceID, browsertarget.DevicePrefix)
	targetID, err := uuid.Parse(rawID)
	if err != nil || targetID == uuid.Nil || targetID.String() != rawID {
		return "", true, fmt.Errorf("browser target device %q must use %s<target-uuid>", deviceID, browsertarget.DevicePrefix)
	}
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return "", true, fmt.Errorf("browser target device requires an operator owner")
	}
	target, err := targets.Get(owner, targetID)
	if err != nil {
		return "", true, fmt.Errorf("browser target %s is unavailable for this operator: %w", targetID, err)
	}
	if target.Availability != "ready" {
		target, err = targets.Open(ctx, owner, targetID)
		if err != nil {
			return "", true, fmt.Errorf("open browser target %s: %w", targetID, err)
		}
	}
	adapter := browsertarget.New(targets, owner, targetID)
	declaration, err := adapter.Describe(ctx)
	if err != nil {
		return "", true, fmt.Errorf("describe browser target %s: %w", targetID, err)
	}
	if declaration.Status != strategy.StatusAvailable {
		reason := strings.TrimSpace(declaration.Reason)
		if reason == "" {
			reason = "managed browser target is unavailable"
		}
		return "", true, fmt.Errorf("browser target %s: %s", targetID, reason)
	}
	now := time.Now().UTC()
	name := strings.TrimSpace(target.Name)
	if name == "" {
		name = "Managed browser target"
	}
	record := devicedomain.Record{
		ID: deviceID, Name: name, Kind: "browser", DeviceClass: "browser",
		Serial: deviceID, Model: "Managed browser target", StrategyID: adapter.ID(),
		Transport: browserTargetTransport, Status: strategy.StatusAvailable, Health: strategy.StatusAvailable,
		ObservedAt: now, Capabilities: mapCaps(declaration), Operations: append([]string(nil), declaration.Operations...),
		Transports: []strategy.DeviceTransport{{
			StrategyID: adapter.ID(), Name: browserTargetTransport, Health: strategy.StatusAvailable,
			ObservedAt: &now, Capabilities: declaration.Capabilities,
		}},
	}
	s.devices.Upsert(record)
	s.setDeviceStrategy(deviceID, adapter)
	return deviceID, true, nil
}

// ResolveSessionDevice returns the canonical device record an agent session
// selector addresses. Synthetic browser targets and the local desktop are
// registered through the same authority path CreateAgentSession uses, so
// benchmark and session callers see one device identity and capability record.
func (s *Service) ResolveSessionDevice(ctx context.Context, owner, selector string) (Device, error) {
	deviceID, _, err := s.ensureAgentSessionDevice(ctx, owner, selector)
	if err != nil {
		return Device{}, err
	}
	record, ok := s.devices.Get(deviceID)
	if !ok {
		return Device{}, fmt.Errorf("device %q was not found in inventory", selector)
	}
	return deviceFromRecord(record), nil
}
