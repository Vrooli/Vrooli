package control

import (
	"context"
	"fmt"
	"time"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
)

// A physical attachment is named by Bridge. Device Control can reach the
// same hardware under a different local ID, for example over USB.
func attachmentOf(record devicedomain.Record) sessions.BridgeAttachment {
	if record.BridgeID == "" && (record.HostNodeID == "" || record.Kind != "physical") {
		return sessions.BridgeAttachment{}
	}
	return sessions.BridgeAttachment{
		ID: firstNonEmpty(record.BridgeID, record.ID), HostNodeID: record.HostNodeID,
		Kind: record.BridgeKind, Serial: firstNonEmpty(record.ADBSerialClaim(), record.Serial),
	}
}

func (s *Service) attachmentFor(deviceID string) sessions.BridgeAttachment {
	record, _ := s.devices.Get(deviceID)
	return attachmentOf(record)
}

// Only a current exact lookup can authorize a paired route. A list is a
// discovery snapshot and cannot authorize either input or observation.
func (s *Service) checkAttachment(ctx context.Context, deviceID string, expected sessions.BridgeAttachment) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if expected.ID != "" {
		if _, _, err := s.requireCurrentDeviceObservation(deviceID); err != nil {
			return err
		}
	}
	if err := s.verifyBridgeIdentity(ctx, deviceID, expected); err != nil {
		return err
	}
	if expected.ID != "" {
		if _, _, err := s.requireCurrentDeviceObservation(deviceID); err != nil {
			return err
		}
	}
	return nil
}

// Reconnecting a retained, previously observed USB route requires current
// trust before the route itself can be reprobed.
func (s *Service) verifyBridgeIdentity(ctx context.Context, deviceID string, expected sessions.BridgeAttachment) error {
	denied := func() error { return fmt.Errorf("attached device %q is no longer authorized", deviceID) }
	if expected != s.attachmentFor(deviceID) {
		return denied()
	}
	if expected == (sessions.BridgeAttachment{}) {
		return nil
	}
	if s.attached == nil || expected.HostNodeID == "" || expected.ID == "" || expected.Kind == "" {
		return denied()
	}
	probe, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	device, err := s.attached.Get(probe, expected.ID)
	if probe.Err() != nil {
		return probe.Err()
	}
	if err != nil {
		return fmt.Errorf("attached device trust state unavailable: %w", err)
	}
	if device.Revoked || device.TrustState != "trusted" || device.Reachability != "reachable" ||
		device.ID != expected.ID || device.HostNodeID != expected.HostNodeID ||
		device.Kind != expected.Kind || device.Serial != expected.Serial || s.attachmentFor(deviceID) != expected {
		return denied()
	}
	return nil
}

// The lookup runs outside both service mutexes. A concurrent release,
// credential replacement or test-pool retirement invalidates its result.
func (s *Service) checkLeaseAttachment(ctx context.Context, session Session) error {
	if err := s.checkAttachment(ctx, session.DeviceID, session.Bridge); err != nil {
		return err
	}
	if session.Bridge == (sessions.BridgeAttachment{}) {
		return nil
	}
	s.sessionMu.Lock()
	_, _, held := s.operationLeaseLocked(ctx, session, session.DeviceID)
	s.sessionMu.Unlock()
	if !held {
		return ErrDeviceTargetLease
	}
	return ctx.Err()
}

// A device may be unpaired while a provider reads its state or pixels.
// Check again at delivery so a slow capture cannot outlive the grant.
func observeAttached[T any](ctx context.Context, s *Service, row devicedomain.Record, read func() (T, error)) (T, error) {
	var zero T
	expected := attachmentOf(row)
	if expected.ID == "" {
		return read()
	}
	if err := s.checkAttachment(ctx, row.ID, expected); err != nil {
		return zero, err
	}
	value, err := read()
	if validation := s.checkAttachment(ctx, row.ID, expected); validation != nil {
		return zero, validation
	}
	return value, err
}
