package control

import (
	"context"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/identity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/googlecast"
)

// A composed TV may have an ADB serial or Bluetooth address as its
// primary identity. Neither identifies its Cast receiver.
func retainedCast(record devices.Record, profile strategy.DeviceTransport) (strategy.DiscoveredTarget, bool) {
	var key string
	for _, claim := range record.Claims {
		if claim.Kind != identity.CastID || claim.StrategyID != "google-cast" || !claim.Valid() {
			continue
		}
		if key != "" && !strings.EqualFold(key, claim.Value) {
			return strategy.DiscoveredTarget{}, false
		}
		key = claim.Value
	}
	if key == "" && record.ID == "google-cast:"+record.Serial {
		if claim, err := identity.NewClaim(string(identity.CastID), record.Serial, "google-cast", "observed"); err == nil {
			key = claim.Value
		}
	}
	if key == "" || profile.StrategyID != "google-cast" {
		return strategy.DiscoveredTarget{}, false
	}
	return strategy.DiscoveredTarget{
		ID: "google-cast:" + key, Serial: key, IdentityKey: key, IdentityKind: string(identity.CastID),
		Name: record.Name, Model: record.Model, Endpoint: profile.Endpoint, PeerSHA256: profile.CastPeerSHA256, Transport: "google-cast",
	}, true
}

// Resolve the selected ID under the inventory gate. A subsequent Add from
// discovery must use the same pin as Reconnect, including after a merge.
func (s *Service) selectCast(ctx context.Context, scan *inventoryScan) error {
	if scan.scope != "google-tv" || scan.id == "" {
		return nil
	}
	chosen := strings.TrimPrefix(scan.id, "google-cast:")
	isCast := chosen != scan.id
	var owner string
	for _, row := range s.devices.List() {
		for _, profile := range row.Transports {
			if profile.StrategyID != "google-cast" {
				continue
			}
			stored, ok := retainedCast(row, profile)
			if row.ID != scan.id && (!isCast || !googlecast.SameReceiver(stored.IdentityKey, chosen)) {
				continue
			}
			if !isCast && (!scan.retained || row.StrategyID != "google-cast") {
				continue
			}
			if !ok || !localDeviceRoute(row) || scan.cast != nil || isCast && !googlecast.SameReceiver(stored.IdentityKey, chosen) {
				return ErrDeviceTargetUnavailable
			}
			// ReconnectDevice has already checked a Bridge attachment. A
			// local Add of its service must pass the same check before I/O.
			if row.BridgeID != "" && !scan.retained {
				if err := s.verifyBridgeIdentity(ctx, row.ID, attachmentOf(row)); err != nil {
					return ErrDeviceTargetUnavailable
				}
			}
			scan.cast = &stored
			owner = row.ID
		}
	}
	if owner != "" {
		scan.id = owner
		scan.retained = true
	} else if isCast {
		scan.cast = &strategy.DiscoveredTarget{ID: "google-cast:" + chosen, Serial: chosen, IdentityKey: chosen, Transport: "google-cast"}
	}
	return nil
}

// A failed upgrade cannot publish a selectable receiver that would lose
// its binding on restart. Commit the resolved record before exposing it.
func (s *Service) saveCast(ctx context.Context, id string, record devices.Record) ([]Device, error) {
	receiver, err := s.devices.UpsertIdentityWithPersistence(record, func(saved devices.Record) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if saved.ID != id {
			return ErrDeviceTargetUnavailable
		}
		return s.persistInventory(ctx, nil, saved)
	})
	if err != nil {
		return nil, err
	}
	return []Device{deviceFromRecord(receiver)}, nil
}
