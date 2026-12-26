package control

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	identitydomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/identity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type transportState struct {
	DeviceID    string
	Serial      string
	StrategyID  string
	Transport   string
	Endpoint    string
	ProfileJSON string
	UpdatedAt   time.Time
}

func (s *Service) loadTransportStates() error {
	if s.db == nil {
		return nil
	}
	profileRows, err := s.db.QueryContext(context.Background(), `SELECT device_id, serial, strategy_id, transport, endpoint, updated_at, profile_json, selected FROM device_control_transport_profiles p
 WHERE NOT EXISTS(SELECT 1 FROM device_control_identity_merges m WHERE m.member_id=p.device_id)
 ORDER BY selected,device_id,strategy_id,transport`)
	if err != nil {
		return fmt.Errorf("load device transport profiles: %w", err)
	}
	defer profileRows.Close()
	for profileRows.Next() {
		var selected bool
		var state transportState
		var updated string
		if err := profileRows.Scan(&state.DeviceID, &state.Serial, &state.StrategyID, &state.Transport, &state.Endpoint, &updated, &state.ProfileJSON, &selected); err != nil {
			return fmt.Errorf("read device transport profile: %w", err)
		}
		// Older inventory relabeled the composed TV's Cast/Remote summary as
		// wireless when an ADB promotion was selected. Only ADB owns that route.
		if state.Transport == "wireless" && (state.StrategyID == "google-cast" || state.StrategyID == "android-tv-remote") {
			continue
		}
		state.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
		if selected {
			s.transportStates[state.DeviceID] = state
		}
		if state.DeviceID != "" {
			saved := restoredTransportProfile(state)
			kind := firstNonEmpty(saved.Kind, deviceKind(strategy.Device{StrategyID: state.StrategyID, Serial: state.Serial}))
			s.devices.UpsertIdentity(devicedomain.Record{
				ID: state.DeviceID, IdentityKey: persistedIdentityKey(state), IdentityKind: persistedIdentityKind(state),
				BridgeID: saved.BridgeID, BridgeKind: saved.BridgeKind, HostNodeID: saved.HostNodeID,
				Kind: kind, DeviceClass: saved.DeviceClass, TransportKind: saved.TransportKind, Name: saved.DisplayName, Model: saved.Model, Serial: state.Serial, StrategyID: state.StrategyID,
				Transport: state.Transport, Endpoint: state.Endpoint, Transports: []strategy.DeviceTransport{saved.DeviceTransport},
				Status: strategy.HealthUnreachable, Health: strategy.HealthUnreachable, HealthReason: saved.HealthReason,
			})
		}
	}
	return profileRows.Err()
}

func persistedIdentityKey(state transportState) string {
	if state.StrategyID == "android-tv-remote" || state.StrategyID == "google-cast" {
		return ""
	}
	return state.Serial
}

func persistedIdentityKind(state transportState) string {
	switch state.StrategyID {
	case "android-adb":
		if identitydomain.IsAndroidAVD(state.Serial) {
			return string(identitydomain.AndroidAVD)
		}
		return string(identitydomain.ADBSerial)
	case "android-tv-remote":
		return string(identitydomain.BluetoothMAC)
	case "google-cast":
		return string(identitydomain.CastID)
	default:
		return ""
	}
}

// Preserve the selected device's public name and model for passive inventory.
// A prior observation never grants current reachability.
type savedTransportProfile struct {
	strategy.DeviceTransport
	BridgeID    string `json:"bridge_id,omitempty"`
	BridgeKind  string `json:"bridge_kind,omitempty"`
	HostNodeID  string `json:"host_node_id,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	Model       string `json:"model,omitempty"`
	// Kind carries the adapter's device classification across a restart so a
	// restored record does not need a strategy-id branch to recover it.
	Kind string `json:"kind,omitempty"`
}

func restoredTransportProfile(state transportState) savedTransportProfile {
	profile := savedTransportProfile{DeviceTransport: strategy.DeviceTransport{StrategyID: state.StrategyID, Name: state.Transport, Endpoint: state.Endpoint, Health: strategy.HealthUnreachable, HealthReason: "restored transport has not been probed yet", ObservedAt: strategy.TimePtr(state.UpdatedAt)}}
	if strings.TrimSpace(state.ProfileJSON) != "" {
		if err := json.Unmarshal([]byte(state.ProfileJSON), &profile); err == nil {
			profile.StrategyID = firstNonEmpty(profile.StrategyID, state.StrategyID)
			profile.Name = firstNonEmpty(profile.Name, state.Transport)
			profile.Endpoint = firstNonEmpty(profile.Endpoint, state.Endpoint)
		}
	}
	// Persisted metadata is useful for planning after restart, but reachability
	// must still be re-probed before a write is allowed.
	profile.Health = strategy.HealthUnreachable
	profile.HealthReason = "restored transport has not been probed yet"
	return profile
}

func (s *Service) loadIdentityClaims() error {
	if s.db == nil {
		return nil
	}
	rows, err := s.db.QueryContext(context.Background(), `SELECT device_id, kind, value, strategy_id, evidence FROM device_control_identity_claims`)
	if err != nil {
		return fmt.Errorf("load device identity claims: %w", err)
	}
	defer rows.Close()
	grouped := map[string][]identitydomain.IdentityClaim{}
	for rows.Next() {
		var deviceID, kind, value, strategyID, evidence string
		if err := rows.Scan(&deviceID, &kind, &value, &strategyID, &evidence); err != nil {
			return fmt.Errorf("read device identity claim: %w", err)
		}
		claim, err := identitydomain.NewClaim(kind, value, strategyID, evidence)
		if err != nil {
			continue
		}
		grouped[deviceID] = append(grouped[deviceID], claim)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for deviceID, claims := range grouped {
		record, ok := s.devices.Get(deviceID)
		if !ok {
			record = devicedomain.Record{ID: deviceID, Kind: "physical", Status: strategy.HealthUnreachable, Health: strategy.HealthUnreachable, HealthReason: "identity claims restored before transport probe"}
			for _, claim := range claims {
				if claim.Kind == identitydomain.AndroidAVD {
					record.Kind, record.Serial, record.StrategyID = "emulator", claim.Value, claim.StrategyID
					break
				}
			}
		}
		record.Claims = claims
		if record.IdentityKey == "" {
			record.IdentityKey = claims[0].Value
			record.IdentityKind = string(claims[0].Kind)
		}
		s.devices.Upsert(record)
	}
	return nil
}

func (s *Service) loadIdentityMerges() error {
	if s.db == nil {
		return nil
	}
	rows, err := s.db.QueryContext(context.Background(), `SELECT canonical_id, member_id, claim_kind, claim_value, claim_strategy_id, claim_evidence, canonical_snapshot, member_snapshot FROM device_control_identity_merges ORDER BY merged_at, rowid`)
	if err != nil {
		return fmt.Errorf("load device identity merges: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var canonicalID, memberID, kind, value, strategyID, evidence, canonicalJSON, memberJSON string
		if err := rows.Scan(&canonicalID, &memberID, &kind, &value, &strategyID, &evidence, &canonicalJSON, &memberJSON); err != nil {
			return fmt.Errorf("read device identity merge: %w", err)
		}
		var canonical, member devicedomain.Record
		if err := json.Unmarshal([]byte(canonicalJSON), &canonical); err != nil {
			return fmt.Errorf("decode canonical identity snapshot: %w", err)
		}
		if err := json.Unmarshal([]byte(memberJSON), &member); err != nil {
			return fmt.Errorf("decode member identity snapshot: %w", err)
		}
		claim, err := identitydomain.NewClaim(kind, value, strategyID, evidence)
		if err != nil {
			return err
		}
		s.devices.RestoreMerge(canonicalID, devicedomain.MergeSnapshot{CanonicalBefore: canonical, Members: map[string]devicedomain.Record{memberID: member}, Claim: claim})
	}
	return rows.Err()
}

func writeClaims(ctx context.Context, tx *sql.Tx, record devicedomain.Record) error {
	for _, claim := range record.Claims {
		if err := identitydomain.ValidateClaim(claim); err != nil {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO device_control_identity_claims (device_id, kind, value, strategy_id, evidence) VALUES (?, ?, ?, ?, ?) ON CONFLICT(device_id, kind, value) DO UPDATE SET strategy_id=excluded.strategy_id, evidence=excluded.evidence`, record.ID, claim.Kind, claim.Value, claim.StrategyID, claim.Evidence); err != nil {
			return fmt.Errorf("persist device identity claim: %w", err)
		}
	}
	return nil
}

// persistIdentityMergeTransaction keeps the durable owner assertion, merge
// snapshot, aliases, claims and member-row cleanup in one commit. The device
// store invokes it before publishing the in-memory merge, so a failed commit
// leaves both views on the original identities.
func (s *Service) persistIdentityMergeTransaction(ctx context.Context, canonicalID, memberID string, merged devicedomain.Record, snapshot devicedomain.MergeSnapshot) error {
	if s.db == nil {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin identity merge transaction: %w", err)
	}
	defer tx.Rollback()
	canonicalJSON, err := json.Marshal(snapshot.CanonicalBefore)
	if err != nil {
		return err
	}
	member := snapshot.Members[memberID]
	memberJSON, marshalErr := json.Marshal(member)
	if marshalErr != nil {
		return marshalErr
	}
	claim := snapshot.Claim
	if _, execErr := tx.ExecContext(ctx, `INSERT INTO device_control_identity_merges (canonical_id, member_id, claim_kind, claim_value, claim_strategy_id, claim_evidence, canonical_snapshot, member_snapshot, merged_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, canonicalID, memberID, claim.Kind, claim.Value, claim.StrategyID, claim.Evidence, string(canonicalJSON), string(memberJSON), time.Now().UTC().Format(time.RFC3339Nano)); execErr != nil {
		return fmt.Errorf("persist identity merge snapshot: %w", execErr)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO device_control_identity_aliases (canonical_id, alias_id, created_at) VALUES (?, ?, ?) ON CONFLICT(canonical_id, alias_id) DO NOTHING`, canonicalID, memberID, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("persist device identity alias: %w", err)
	}
	if err := writeDevice(ctx, tx, merged); err != nil {
		return err
	}
	for _, query := range []string{
		`DELETE FROM device_control_identity_claims WHERE device_id = ?`,
		`DELETE FROM device_control_transport_profiles WHERE device_id = ? AND selected=0`,
	} {
		if _, err := tx.ExecContext(ctx, query, memberID); err != nil {
			return fmt.Errorf("remove merged member rows: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit identity merge: %w", err)
	}
	return nil
}

func (s *Service) restoreTransportStrategies() {
	for _, state := range s.transportStates {
		s.restoreTransportStrategy(state)
	}
}

func (s *Service) restoreTransportStrategy(state transportState) {
	id := state.DeviceID
	if state.Transport != "wireless" || state.Endpoint == "" {
		return
	}
	base, ok := s.registry.Get(state.StrategyID)
	if !ok {
		return
	}
	if scoped, ok := base.(strategy.DeviceScoped); ok && state.Serial != "" {
		base = scoped.ForDevice(state.Serial)
	}
	restorer, ok := base.(interface {
		RestoreWireless(string) strategy.Strategy
	})
	if !ok {
		return
	}
	s.transportStrategies[id] = restorer.RestoreWireless(state.Endpoint)
}

// persistInventory commits one discovery batch, including an optional
// explicitly selected route. A probe can refresh health without redirecting
// the endpoint the owner chose.
func (s *Service) persistInventory(ctx context.Context, selected *transportState, records ...devicedomain.Record) error {
	if s.db == nil || (selected == nil && len(records) == 0) {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, record := range records {
		if err := writeDevice(ctx, tx, record); err != nil {
			return err
		}
	}
	if selected != nil {
		if err := selectTransport(ctx, tx, *selected); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func selectTransport(ctx context.Context, tx *sql.Tx, state transportState) error {
	if _, err := tx.ExecContext(ctx, `UPDATE device_control_transport_profiles SET selected=0 WHERE device_id=? AND selected=1`, state.DeviceID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO device_control_transport_profiles
 (device_id,serial,strategy_id,transport,endpoint,updated_at,selected) VALUES (?,?,?,?,?,?,1)
 ON CONFLICT(device_id,strategy_id,transport) DO UPDATE SET
 serial=excluded.serial,endpoint=excluded.endpoint,updated_at=excluded.updated_at,selected=1`, state.DeviceID, state.Serial, state.StrategyID, state.Transport, state.Endpoint, state.UpdatedAt.Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("select device transport: %w", err)
	}
	return nil
}

func writeDevice(ctx context.Context, tx *sql.Tx, record devicedomain.Record) error {
	if err := writeClaims(ctx, tx, record); err != nil {
		return err
	}
	for _, profile := range record.Transports {
		strategyID := strings.TrimSpace(profile.StrategyID)
		name := strings.TrimSpace(profile.Name)
		if strategyID == "" && name == "" {
			continue
		}
		if strategyID == "" {
			strategyID = strings.TrimSpace(record.StrategyID)
		}
		if name == "" {
			name = strategyID
		}
		observedAt := record.ObservedAt
		if profile.ObservedAt != nil {
			observedAt = *profile.ObservedAt
		}
		if observedAt.IsZero() {
			observedAt = time.Now().UTC()
		}
		if profile.DeviceClass == "" {
			profile.DeviceClass = record.DeviceClass
		}
		if profile.TransportKind == "" {
			profile.TransportKind = record.TransportKind
		}
		profileJSON, err := json.Marshal(savedTransportProfile{
			BridgeID: record.BridgeID, BridgeKind: record.BridgeKind, HostNodeID: record.HostNodeID,
			DeviceTransport: profile, DisplayName: targetName(record, ""), Model: safeDeviceLabel(record, record.Model),
			Kind: record.Kind,
		})
		if err != nil {
			return fmt.Errorf("encode observed device transport: %w", err)
		}
		serial := record.Serial
		if strategyID == "android-adb" {
			serial = firstNonEmpty(record.ADBSerialClaim(), serial)
		} else if strategyID == "google-cast" {
			if receiver, ok := retainedCast(record, profile); ok {
				serial = receiver.IdentityKey
			}
		}
		state := transportState{
			DeviceID:    record.ID,
			Serial:      serial,
			StrategyID:  strategyID,
			Transport:   name,
			Endpoint:    profile.Endpoint,
			ProfileJSON: string(profileJSON),
			UpdatedAt:   observedAt,
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO device_control_transport_profiles (device_id, serial, strategy_id, transport, endpoint, updated_at, profile_json) VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT(device_id, strategy_id, transport) DO UPDATE SET
 serial=CASE WHEN selected=1 THEN serial ELSE excluded.serial END,
 endpoint=CASE WHEN selected=1 THEN endpoint ELSE excluded.endpoint END,
 updated_at=excluded.updated_at, profile_json=excluded.profile_json`, state.DeviceID, state.Serial, state.StrategyID, state.Transport, state.Endpoint, state.UpdatedAt.Format(time.RFC3339Nano), state.ProfileJSON); err != nil {
			return fmt.Errorf("persist observed device transport: %w", err)
		}
	}
	return nil
}

// While a device is merged, its selected transport remains hidden behind the
// membership relation. A split restores the original route, never a guess
// based on the current address of its former group.
func (s *Service) persistSplit(ctx context.Context, id string, records []devicedomain.Record, selected map[string]transportState) error {
	if s.db == nil {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	deleted, err := tx.ExecContext(ctx, `DELETE FROM device_control_identity_merges WHERE canonical_id=?`, id)
	if err != nil {
		return err
	}
	if n, err := deleted.RowsAffected(); err != nil || n != int64(len(records)-1) {
		return fmt.Errorf("identity membership has changed")
	}
	for _, record := range records {
		for _, stmt := range []string{`DELETE FROM device_control_identity_claims WHERE device_id=?`, `DELETE FROM device_control_transport_profiles WHERE device_id=? AND selected=0`} {
			if _, err := tx.ExecContext(ctx, stmt, record.ID); err != nil {
				return err
			}
		}
		var state transportState
		var updated string
		err := tx.QueryRowContext(ctx, `SELECT device_id,serial,strategy_id,transport,endpoint,updated_at FROM device_control_transport_profiles WHERE device_id=? AND selected=1`, record.ID).Scan(&state.DeviceID, &state.Serial, &state.StrategyID, &state.Transport, &state.Endpoint, &updated)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil {
			// Selection may have changed while this group existed. Do not pass a
			// route to a restored member that never owned it.
			owned := false
			for _, p := range record.Transports {
				if p.StrategyID == state.StrategyID && p.Name == state.Transport && p.Endpoint == state.Endpoint {
					owned = true
					break
				}
			}
			if owned {
				state.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
				if err != nil {
					return err
				}
				selected[record.ID] = state
			} else if _, err := tx.ExecContext(ctx, `DELETE FROM device_control_transport_profiles WHERE device_id=? AND selected=1`, record.ID); err != nil {
				return err
			}
		}
		if err := writeDevice(ctx, tx, record); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Service) persistForget(ctx context.Context, id string) error {
	if s.db == nil {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, stmt := range []string{
		`DELETE FROM device_control_transport_profiles WHERE device_id=?1 OR device_id IN (SELECT member_id FROM device_control_identity_merges WHERE canonical_id=?1)`,
		`DELETE FROM device_control_identity_claims WHERE device_id=?1`,
		`DELETE FROM device_control_identity_merges WHERE canonical_id=?1 OR member_id=?1`,
		`DELETE FROM device_control_identity_aliases WHERE canonical_id=?1 OR alias_id=?1`,
	} {
		if _, err := tx.ExecContext(ctx, stmt, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
