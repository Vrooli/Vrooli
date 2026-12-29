package scenarioruntime

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// ModeSupervision refers to the exact running generation reviewed at migration.
// The registry owns the effects. Operator settings never contain process IDs.
type ModeSupervision struct {
	InstanceID string
	Generation int64
	Policy     string
}

type changedSupervision struct {
	InstanceID string `json:"instance_id"`
	Generation int64  `json:"generation"`
	Before     string `json:"before"`
	After      string `json:"after"`
}

const modeSupervisionEvent = "mode_supervision"

// ApplyModeSupervision records the old policies in the same transaction as the
// changes. The move is rare and needs one durable event independent of the
// rolling lease audit. A later start gets its policy from the new settings.
func (s *SQLiteStore) ApplyModeSupervision(ctx context.Context, move string, requests []ModeSupervision) error {
	if move == "" {
		return errors.New("missing app mode migration identity")
	}
	return s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		var changed []changedSupervision
		for _, request := range requests {
			current, err := getInstanceTx(ctx, tx, request.InstanceID)
			if errors.Is(err, ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			if current.Status != StatusRunning || current.Generation != request.Generation || current.Variant != DefaultVariant {
				continue
			}
			switch request.Policy {
			case SupervisionPolicyManaged:
				if current.SupervisionPolicy != SupervisionPolicyDemand {
					continue
				}
			case SupervisionPolicyDemand:
				// Even an existing demand instance needs its initial grace period.
			default:
				return fmt.Errorf("invalid app mode policy %q", request.Policy)
			}
			if err := s.setSupervisionTx(ctx, tx, current, request.Policy); err != nil {
				return err
			}
			if current.SupervisionPolicy != request.Policy {
				changed = append(changed, changedSupervision{current.InstanceID, current.Generation, current.SupervisionPolicy, request.Policy})
			}
		}
		if len(changed) == 0 {
			return nil
		}
		data, err := json.Marshal(changed)
		if err != nil {
			return err
		}
		_, err = s.recordEvent(ctx, tx, Event{EventID: modeSupervisionEvent + ":" + move, EventType: modeSupervisionEvent, DetailsJSON: string(data)})
		return err
	})
}

// RestoreModeSupervision only reverses effects still present on the original
// process. Missing evidence never implies that an app should be allowed to sleep.
func (s *SQLiteStore) RestoreModeSupervision(ctx context.Context, move string) error {
	return s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		var data []byte
		err := tx.QueryRowContext(ctx, `SELECT details_json FROM runtime_events WHERE event_id = ? AND event_type = ?`, modeSupervisionEvent+":"+move, modeSupervisionEvent).Scan(&data)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var changes []changedSupervision
		if err := json.Unmarshal(data, &changes); err != nil {
			return fmt.Errorf("read app supervision changes: %w", err)
		}
		for _, change := range changes {
			current, err := getInstanceTx(ctx, tx, change.InstanceID)
			if errors.Is(err, ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			if current.Generation != change.Generation || current.Variant != DefaultVariant || current.Status != StatusRunning || current.SupervisionPolicy != change.After {
				continue
			}
			if err := s.setSupervisionTx(ctx, tx, current, change.Before); err != nil {
				return err
			}
		}
		return nil
	})
}
