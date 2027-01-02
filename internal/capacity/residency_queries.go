package capacity

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// GetResidencyTransition is the restart-safe replay/read path for one owner
// transition identity.
func (s *SQLiteStore) GetResidencyTransition(ctx context.Context, transitionID string) (ResidencyTransitionRecord, error) {
	transitionID = strings.TrimSpace(transitionID)
	var rowTransitionID, claimID, state, payload, startedAt string
	var completedAt sql.NullString
	var claimGeneration, revision int64
	if err := s.db.QueryRowContext(ctx, `SELECT transition_id, claim_id, claim_generation, revision, state, transition_json, started_at, completed_at
FROM capacity_residency_transitions WHERE transition_id=?`, transitionID).Scan(&rowTransitionID, &claimID, &claimGeneration, &revision, &state, &payload, &startedAt, &completedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ResidencyTransitionRecord{}, ErrNotFound
		}
		return ResidencyTransitionRecord{}, fmt.Errorf("read residency transition: %w", err)
	}
	var record ResidencyTransitionRecord
	if err := json.Unmarshal([]byte(payload), &record); err != nil {
		return ResidencyTransitionRecord{}, fmt.Errorf("decode residency transition replay: %w", err)
	}
	if record.Transition.ID != rowTransitionID || record.ClaimID != claimID || record.ClaimGeneration != claimGeneration || record.Revision != revision {
		return ResidencyTransitionRecord{}, fmt.Errorf("persisted residency transition row and replay payload identity disagree")
	}
	if err := validateResidencyRowTimes(record.Transition, state, startedAt, completedAt); err != nil {
		return ResidencyTransitionRecord{}, err
	}
	return record, nil
}

// GetLatestResidencyTransitionForClaim returns the exact durable owner record
// used to verify the result of an unload callback.
func (s *SQLiteStore) GetLatestResidencyTransitionForClaim(ctx context.Context, claimID string) (ResidencyTransitionRecord, error) {
	claimID = strings.TrimSpace(claimID)
	rows, err := s.db.QueryContext(ctx, `SELECT transition_id, claim_id, claim_generation, revision, state, transition_json, started_at, completed_at
FROM capacity_residency_transitions WHERE claim_id=? ORDER BY started_at DESC, transition_id DESC`, claimID)
	if err != nil {
		return ResidencyTransitionRecord{}, fmt.Errorf("find latest claim residency transition: %w", err)
	}
	defer rows.Close()
	var latest *ResidencyTransitionRecord
	for rows.Next() {
		var transitionID, rowClaimID, state, payload, startedAt string
		var claimGeneration, revision int64
		var completedAt sql.NullString
		if err := rows.Scan(&transitionID, &rowClaimID, &claimGeneration, &revision, &state, &payload, &startedAt, &completedAt); err != nil {
			return ResidencyTransitionRecord{}, err
		}
		record, err := decodeResidencyRow(transitionID, rowClaimID, claimGeneration, revision, state, payload, startedAt, completedAt)
		if err != nil {
			return ResidencyTransitionRecord{}, err
		}
		if latest == nil {
			latest = &record
		} else if latest.Transition.StartedAt.Equal(record.Transition.StartedAt) && latest.Transition.ID != record.Transition.ID {
			return ResidencyTransitionRecord{}, fmt.Errorf("claim has ambiguous residency transitions with equal start times")
		}
	}
	if err := rows.Err(); err != nil {
		return ResidencyTransitionRecord{}, err
	}
	if latest == nil {
		return ResidencyTransitionRecord{}, ErrNotFound
	}
	return *latest, nil
}

// GetUnresolvedResidencyTransitionForOwner finds the latest transition that
// still fences an exact resource owner, including completed records whose
// measured evidence has aged out. Recovery never guesses between same-time
// records or replays a terminal record that no longer owns the device.
func (s *SQLiteStore) GetUnresolvedResidencyTransitionForOwner(ctx context.Context, ownerID string) (ResidencyTransitionRecord, error) {
	ownerID = strings.TrimSpace(ownerID)
	if ownerID == "" {
		return ResidencyTransitionRecord{}, fmt.Errorf("residency recovery requires a resource owner")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT t.transition_id, t.claim_id, t.claim_generation, t.revision, t.state, t.transition_json, t.started_at, t.completed_at, c.status
FROM capacity_residency_transitions t
JOIN capacity_claims c ON c.claim_id=t.claim_id
WHERE c.owner_kind=? AND c.owner_id=?
ORDER BY t.started_at DESC, t.transition_id DESC`, OwnerKindResource, ownerID)
	if err != nil {
		return ResidencyTransitionRecord{}, fmt.Errorf("find unresolved resource residency transition: %w", err)
	}
	defer rows.Close()
	var latest *ResidencyTransitionRecord
	var latestState, latestClaimStatus string
	var ambiguous bool
	for rows.Next() {
		var transitionID, claimID, state, payload, startedAt, claimStatus string
		var completedAt sql.NullString
		var claimGeneration, revision int64
		if err := rows.Scan(&transitionID, &claimID, &claimGeneration, &revision, &state, &payload, &startedAt, &completedAt, &claimStatus); err != nil {
			return ResidencyTransitionRecord{}, err
		}
		if state != "started" && state != "completed" {
			return ResidencyTransitionRecord{}, fmt.Errorf("unexpected open residency state %q", state)
		}
		var current ResidencyTransitionRecord
		if err := json.Unmarshal([]byte(payload), &current); err != nil {
			return ResidencyTransitionRecord{}, fmt.Errorf("decode unresolved residency transition: %w", err)
		}
		if current.Transition.ID != transitionID || current.ClaimID != claimID || current.ClaimGeneration != claimGeneration || current.Revision != revision {
			return ResidencyTransitionRecord{}, fmt.Errorf("persisted residency transition row and payload identity disagree")
		}
		if err := validateResidencyRowTimes(current.Transition, state, startedAt, completedAt); err != nil {
			return ResidencyTransitionRecord{}, err
		}
		if latest == nil || current.Transition.StartedAt.After(latest.Transition.StartedAt) {
			copy := current
			latest = &copy
			latestState, latestClaimStatus, ambiguous = state, claimStatus, false
		} else if current.Transition.StartedAt.Equal(latest.Transition.StartedAt) && current.Transition.ID != latest.Transition.ID {
			ambiguous = true
		}
	}
	if err := rows.Err(); err != nil {
		return ResidencyTransitionRecord{}, err
	}
	if latest == nil {
		return ResidencyTransitionRecord{}, ErrNotFound
	}
	if ambiguous || latestState == "started" {
		return *latest, nil
	}
	// A completed transition whose verified outcome matched its desired
	// placement, on a claim that no longer holds capacity, is final history.
	// Its evidence was fresh when written; it cannot go stale afterwards
	// because nothing remains to drift. Without this, a verified unload
	// followed by release locks the owner out of every later start once the
	// footprint ages past maxResidencyFootprintAge.
	if !IsActiveClaimStatus(latestClaimStatus) && latest.Transition.EffectsVerified && latest.Transition.Observed.Known && latest.Transition.Observed.Backend == latest.Transition.Desired.Backend {
		return ResidencyTransitionRecord{}, ErrNotFound
	}
	if !latest.Transition.hasFreshVerifiedObservation(s.now()) || !latest.Transition.Observed.Known {
		return *latest, nil
	}
	if latest.Transition.Desired.Backend == ResidencyBackendUnloaded && latest.Transition.Observed.Backend == ResidencyBackendUnloaded && (IsActiveClaimStatus(latestClaimStatus) || !latest.Transition.verifiedUnloadAt(s.now())) {
		return *latest, nil
	}
	return ResidencyTransitionRecord{}, ErrNotFound
}
