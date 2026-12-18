package capacity

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ListResidencyTransitionEvents returns the append-only event snapshots for
// one transition in commit order, including recovery observations.
func (s *SQLiteStore) ListResidencyTransitionEvents(ctx context.Context, transitionID string) ([]ResidencyTransitionEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT event_id, transition_id, claim_id, claim_generation, revision, event_kind, recorded_at, transition_json FROM capacity_residency_transition_events WHERE transition_id=? ORDER BY event_id`, strings.TrimSpace(transitionID))
	if err != nil {
		return nil, fmt.Errorf("read residency transition audit history: %w", err)
	}
	defer rows.Close()
	var events []ResidencyTransitionEvent
	for rows.Next() {
		var event ResidencyTransitionEvent
		var transitionID, claimID, recorded, payload string
		var claimGeneration, revision int64
		if err := rows.Scan(&event.EventID, &transitionID, &claimID, &claimGeneration, &revision, &event.EventKind, &recorded, &payload); err != nil {
			return nil, err
		}
		record, err := decodeResidencyRecord(payload)
		if err != nil {
			return nil, err
		}
		if record.Transition.ID != transitionID || record.ClaimID != claimID || record.ClaimGeneration != claimGeneration || record.Revision != revision {
			return nil, fmt.Errorf("residency audit event row and snapshot identity disagree")
		}
		event.RecordedAt, err = time.Parse(time.RFC3339Nano, recorded)
		if err != nil {
			return nil, fmt.Errorf("decode residency event timestamp: %w", err)
		}
		event.Record = record
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return events, nil
}

func appendResidencyEvent(ctx context.Context, tx *sql.Tx, kind string, record ResidencyTransitionRecord, at time.Time) error {
	payload, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("encode residency audit snapshot: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO capacity_residency_transition_events (transition_id, claim_id, claim_generation, revision, event_kind, transition_json, recorded_at) VALUES (?, ?, ?, ?, ?, ?, ?)`, record.Transition.ID, record.ClaimID, record.ClaimGeneration, record.Revision, kind, string(payload), formatTime(at))
	if err != nil {
		return fmt.Errorf("append residency transition audit event: %w", err)
	}
	return nil
}

func decodeResidencyRecord(payload string) (ResidencyTransitionRecord, error) {
	var record ResidencyTransitionRecord
	if err := json.Unmarshal([]byte(payload), &record); err != nil {
		return record, fmt.Errorf("decode residency transition audit snapshot: %w", err)
	}
	return record, nil
}

// validateResidencyRowTimes keeps SQLite's indexed/queryable state in lockstep
// with the durable replay payload. Both representations participate in
// capacity release and recovery authority, so disagreement must fail closed.
func validateResidencyRowTimes(transition ResidencyTransition, state, startedAt string, completedAt sql.NullString) error {
	if startedAt != formatTime(transition.StartedAt) {
		return fmt.Errorf("persisted residency transition row and replay start time disagree")
	}
	switch state {
	case "started":
		if completedAt.Valid || transition.CompletedAt != nil {
			return fmt.Errorf("persisted started residency row and replay completion state disagree")
		}
	case "completed":
		if !completedAt.Valid || transition.CompletedAt == nil {
			return fmt.Errorf("persisted completed residency row and replay completion state disagree")
		}
		if completedAt.String != formatTime(*transition.CompletedAt) {
			return fmt.Errorf("persisted residency transition row and replay completion time disagree")
		}
	default:
		return fmt.Errorf("persisted residency transition row has unexpected state %q", state)
	}
	return nil
}

func decodeResidencyRow(transitionID, claimID string, claimGeneration, revision int64, state, payload, startedAt string, completedAt sql.NullString) (ResidencyTransitionRecord, error) {
	record, err := decodeResidencyRecord(payload)
	if err != nil {
		return ResidencyTransitionRecord{}, err
	}
	if record.Transition.ID != transitionID || record.ClaimID != claimID || record.ClaimGeneration != claimGeneration || record.Revision != revision {
		return ResidencyTransitionRecord{}, fmt.Errorf("persisted residency transition row and replay payload identity disagree")
	}
	if err := validateResidencyRowTimes(record.Transition, state, startedAt, completedAt); err != nil {
		return ResidencyTransitionRecord{}, err
	}
	return record, nil
}
