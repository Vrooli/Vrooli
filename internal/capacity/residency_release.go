package capacity

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// hasUnresolvedResidencyTransitionTx prevents generic claim mutations from
// invalidating an owner transition's generation fence or freeing capacity while
// its physical result is unknown or stale.
func hasUnresolvedResidencyTransitionTx(ctx context.Context, tx *sql.Tx, claimID string, now time.Time) (bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT t.transition_id, t.claim_id, t.claim_generation, t.revision, t.state, t.transition_json, t.started_at, t.completed_at, c.status FROM capacity_residency_transitions t JOIN capacity_claims c ON c.claim_id=t.claim_id WHERE t.claim_id=? ORDER BY t.started_at DESC, t.transition_id DESC`, claimID)
	if err != nil {
		return false, fmt.Errorf("read claim residency transition fence: %w", err)
	}
	defer rows.Close()
	var latest *ResidencyTransitionRecord
	var latestState, latestClaimStatus string
	var ambiguous bool
	for rows.Next() {
		var transitionID, rowClaimID, state, payload, startedAt, claimStatus string
		var claimGeneration, revision int64
		var completedAt sql.NullString
		if err := rows.Scan(&transitionID, &rowClaimID, &claimGeneration, &revision, &state, &payload, &startedAt, &completedAt, &claimStatus); err != nil {
			return false, err
		}
		record, err := decodeResidencyRow(transitionID, rowClaimID, claimGeneration, revision, state, payload, startedAt, completedAt)
		if err != nil {
			return false, err
		}
		if latest == nil || record.Transition.StartedAt.After(latest.Transition.StartedAt) {
			latest = &record
			latestState, latestClaimStatus, ambiguous = state, claimStatus, false
		} else if record.Transition.StartedAt.Equal(latest.Transition.StartedAt) && record.Transition.ID != latest.Transition.ID {
			ambiguous = true
		}
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	if latest == nil {
		return false, nil
	}
	if ambiguous {
		return true, fmt.Errorf("claim has ambiguous residency transitions with equal start times")
	}
	if latestState == "started" {
		return true, nil
	}
	if !latest.Transition.hasFreshVerifiedObservation(now) {
		return true, nil
	}
	if latest.Transition.Desired.Backend == ResidencyBackendUnloaded && latest.Transition.Observed.Known && latest.Transition.Observed.Backend == ResidencyBackendUnloaded {
		if IsActiveClaimStatus(latestClaimStatus) || !latest.Transition.verifiedUnloadAt(now) {
			return true, nil
		}
	}
	return false, nil
}

// ReleaseClaimAfterResidency is the proof-gated capacity path. The claim is
// released only when the exact transition revision has a fresh, verified
// measured unload and the original claim generation is still current.
func (s *SQLiteStore) ReleaseClaimAfterResidency(ctx context.Context, ownerID, claimID string, claimGeneration int64, transitionID string, expectedRevision int64, model ModelIdentity) (CapacityClaim, error) {
	if strings.TrimSpace(ownerID) == "" || strings.TrimSpace(claimID) == "" || claimGeneration <= 0 || strings.TrimSpace(transitionID) == "" || expectedRevision <= 0 || !model.Complete() {
		return CapacityClaim{}, fmt.Errorf("resource owner, claim identity, generation, transition ID, positive revision, and complete model identity are required")
	}
	var out CapacityClaim
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		var revision int64
		var state, payload, startedAt string
		var completedAt sql.NullString
		var storedClaimID string
		var storedGeneration int64
		if err := tx.QueryRowContext(ctx, `SELECT claim_id, claim_generation, revision, state, transition_json, started_at, completed_at
FROM capacity_residency_transitions WHERE transition_id=?`, transitionID).Scan(&storedClaimID, &storedGeneration, &revision, &state, &payload, &startedAt, &completedAt); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("read residency release proof: %w", err)
		}
		if storedClaimID != claimID || storedGeneration != claimGeneration || revision != expectedRevision || state != "completed" {
			return fmt.Errorf("%w: release expected claim=%s generation=%d revision=%d completed; found claim=%s generation=%d revision=%d state=%s", ErrResidencyTransitionConflict, claimID, claimGeneration, expectedRevision, storedClaimID, storedGeneration, revision, state)
		}
		var record ResidencyTransitionRecord
		if err := json.Unmarshal([]byte(payload), &record); err != nil {
			return fmt.Errorf("decode residency release proof: %w", err)
		}
		if record.Transition.ID != transitionID || record.ClaimID != claimID || record.ClaimGeneration != claimGeneration || record.Revision != revision {
			return fmt.Errorf("persisted residency release row and payload identity disagree")
		}
		if err := validateResidencyRowTimes(record.Transition, state, startedAt, completedAt); err != nil {
			return err
		}
		if record.Transition.Model != model {
			return fmt.Errorf("%w: release request does not match the transition artifact", ErrResidencyModelMismatch)
		}
		if !record.Transition.verifiedUnloadAt(s.now()) {
			return ErrResidencyReleaseUnverified
		}
		claim, err := getClaimTx(ctx, tx, claimID)
		if err != nil {
			return err
		}
		if claim.OwnerKind != OwnerKindResource || claim.OwnerID != ownerID {
			return fmt.Errorf("residency release resource owner does not match the claim")
		}
		if err := validateClaimResidencyModel(claim, model); err != nil {
			return err
		}
		if claim.Generation != claimGeneration || !IsActiveClaimStatus(claim.Status) {
			return ErrStaleGeneration
		}
		result, err := tx.ExecContext(ctx, `UPDATE capacity_claims SET status=?, generation=generation+1, updated_at=?
WHERE claim_id=? AND generation=? AND status IN (?, ?, ?)`, StatusReleased, formatTime(s.now()), claimID, claimGeneration, StatusReserved, StatusGranted, StatusDegraded)
		if err != nil {
			return fmt.Errorf("release capacity claim after verified residency transition: %w", err)
		}
		if err := finishMutation(ctx, tx, result, claimID, &out); err != nil {
			return err
		}
		return appendResidencyEvent(ctx, tx, "claim_released", record, s.now())
	})
	return out, err
}
