package control

import (
	"context"
	"fmt"
	"strings"
	"time"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	identitydomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/identity"
)

// MergeDevices records an explicit owner assertion before combining two
// identities. Automatic inventory reconciliation remains stricter: it only
// merges observations that already share an accepted hardware claim.
func (s *Service) MergeDevices(ctx context.Context, canonicalID, memberID, claimSpec string) (Device, error) {
	unlockInventory, err := s.lockInventory(ctx)
	if err != nil {
		return Device{}, err
	}
	defer unlockInventory()
	canonicalID = strings.TrimSpace(canonicalID)
	memberID = strings.TrimSpace(memberID)
	kind, value, ok := strings.Cut(strings.TrimSpace(claimSpec), "=")
	if !ok || strings.TrimSpace(kind) == "" || strings.TrimSpace(value) == "" {
		return Device{}, fmt.Errorf("claim must have the form kind=value")
	}
	claim, err := identitydomain.NewClaim(kind, value, "device-control", "owner-asserted")
	if err != nil {
		return Device{}, err
	}
	finish, err := s.beginIdentityChange(canonicalID, memberID)
	if err != nil {
		return Device{}, err
	}
	defer func() { finish(err == nil) }()
	merged, err := s.devices.MergeWithPersistence(canonicalID, memberID, claim, func(merged devicedomain.Record, snapshot devicedomain.MergeSnapshot) error {
		return s.persistIdentityMergeTransaction(ctx, canonicalID, memberID, merged, snapshot)
	})
	if err != nil {
		return Device{}, err
	}
	s.addAuditAlias(canonicalID, memberID)
	s.mu.Lock()
	s.clearRouteLocked(memberID)
	s.mu.Unlock()
	return deviceFromRecord(merged), nil
}

// SplitDevice restores the snapshots captured by the most recent merge.
// Historical audit aliases remain durable, so pre-merge records are visible
// from both identities after the split.
func (s *Service) SplitDevice(ctx context.Context, canonicalID string) ([]Device, error) {
	unlockInventory, err := s.lockInventory(ctx)
	if err != nil {
		return nil, err
	}
	defer unlockInventory()
	canonicalID = strings.TrimSpace(canonicalID)
	ids := []string{canonicalID}
	if snapshot, ok := s.devices.MergeSnapshot(canonicalID); ok {
		for id := range snapshot.Members {
			ids = append(ids, id)
		}
	}
	finish, err := s.beginIdentityChange(ids...)
	if err != nil {
		return nil, err
	}
	defer func() { finish(err == nil) }()
	selected := make(map[string]transportState)
	records, err := s.devices.SplitWithPersistence(canonicalID, func(restored []devicedomain.Record) error {
		return s.persistSplit(ctx, canonicalID, restored, selected)
	})
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	for _, record := range records {
		s.clearRouteLocked(record.ID)
		if state, ok := selected[record.ID]; ok {
			s.transportStates[record.ID] = state
			s.restoreTransportStrategy(state)
		}
	}
	s.mu.Unlock()
	return devicesFromRecords(records), nil
}

func devicesFromRecords(records []devicedomain.Record) []Device {
	devices := make([]Device, 0, len(records))
	for _, record := range records {
		devices = append(devices, deviceFromRecord(record))
	}
	return devices
}

// Inventory mutations are serialized. Fence only affected identities against
// new leases while committing so unrelated input and cancellation stay live.
func (s *Service) beginIdentityChange(ids ...string) (func(bool), error) {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	now := time.Now()
	for _, id := range ids {
		if turn := s.deviceTargetTurns[id]; turn != nil && turn.transferring {
			return nil, ErrDeviceTargetBusy
		}
		for _, session := range s.sessions {
			if session.DeviceID == id && ((session.State == "held" && session.ExpiresAt.After(now)) || s.activeCancels[session.ID] != nil || s.sessionDrains[session.ID] != nil) {
				return nil, ErrDeviceTargetBusy
			}
		}
	}
	for _, id := range ids {
		s.deviceTargetTurnLocked(id).transferring = true
	}
	return func(committed bool) {
		s.sessionMu.Lock()
		defer s.sessionMu.Unlock()
		for _, id := range ids {
			// An idle control ID issued for an older identity must never approve
			// sharing a newly composed device with an agent.
			if committed {
				delete(s.deviceTargetTurns, id)
			} else {
				s.deviceTargetTurns[id].transferring = false
			}
		}
	}, nil
}

func (s *Service) clearRouteLocked(id string) {
	delete(s.transportStrategies, id)
	delete(s.transportStates, id)
	if job := s.observerCancels[id]; job != nil {
		job.stopping = true
		job.cancel()
	}
}
