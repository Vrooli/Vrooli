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

// RecoverResidencyTransition reconciles a started transition after its owner
// process or control-plane caller restarts. The request is fenced by the exact
// resource owner, claim generation, transition revision, and immutable model
// identity. Unknown placement is durably recorded but remains state=started.
func (s *SQLiteStore) RecoverResidencyTransition(ctx context.Context, ownerID, claimID string, claimGeneration, currentClaimGeneration, expectedRevision int64, transition ResidencyTransition) (ResidencyTransitionRecord, error) {
	ownerID, claimID = strings.TrimSpace(ownerID), strings.TrimSpace(claimID)
	if ownerID == "" || claimID == "" || claimGeneration <= 0 || currentClaimGeneration <= 0 || expectedRevision <= 0 {
		return ResidencyTransitionRecord{}, fmt.Errorf("resource owner, transition claim identity, current claim generation, and positive revision are required")
	}
	if err := validateResidencyRecovery(transition, s.now()); err != nil {
		return ResidencyTransitionRecord{}, err
	}
	var record ResidencyTransitionRecord
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		var oldPayload, storedClaimID, startedAt string
		var completedAt sql.NullString
		var revision, storedGeneration int64
		var state string
		err := tx.QueryRowContext(ctx, `SELECT transition_json, claim_id, claim_generation, revision, state, started_at, completed_at FROM capacity_residency_transitions WHERE transition_id=?`, transition.ID).Scan(&oldPayload, &storedClaimID, &storedGeneration, &revision, &state, &startedAt, &completedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("read residency transition before recovery: %w", err)
		}
		if storedClaimID != claimID {
			return fmt.Errorf("recovery claim does not own the exact transition")
		}
		if storedGeneration != claimGeneration {
			return ErrStaleGeneration
		}
		if revision != expectedRevision || state != "started" {
			return ErrResidencyTransitionConflict
		}
		var old ResidencyTransitionRecord
		if err := json.Unmarshal([]byte(oldPayload), &old); err != nil {
			return fmt.Errorf("decode persisted residency transition: %w", err)
		}
		if old.ClaimID != claimID || old.ClaimGeneration != claimGeneration || old.Revision != revision || old.Transition.ID != transition.ID || !sameResidencyStart(old.Transition, transition) {
			return fmt.Errorf("%w: recovery changed transition, claim, resource, or model identity", ErrResidencyModelMismatch)
		}
		if err := validateResidencyRowTimes(old.Transition, state, startedAt, completedAt); err != nil {
			return err
		}
		claim, err := getClaimTx(ctx, tx, claimID)
		if err != nil {
			return err
		}
		if claim.OwnerKind != OwnerKindResource || claim.OwnerID != ownerID {
			return fmt.Errorf("recovery resource owner does not match the claim")
		}
		if err := validateClaimResidencyModel(claim, transition.Model); err != nil {
			return err
		}
		if claim.Generation != currentClaimGeneration {
			return ErrStaleGeneration
		}
		activeRecovery := IsActiveClaimStatus(claim.Status) && currentClaimGeneration >= claimGeneration
		terminalRecovery := !IsActiveClaimStatus(claim.Status) && currentClaimGeneration == claimGeneration+1 && (claim.Status == StatusReleased || claim.Status == StatusExpired || claim.Status == StatusPreempted)
		if !activeRecovery && !terminalRecovery {
			return ErrStaleGeneration
		}
		state = "started"
		kind := "recovery_unknown"
		if transition.Observed.Known {
			if transition.CompletedAt == nil || !transition.CompletedAt.After(transition.StartedAt) {
				return fmt.Errorf("known recovery requires a completion time after the original start")
			}
			if terminalRecovery {
				if transition.Desired.Backend == ResidencyBackendUnloaded && transition.verifiedUnloadAt(s.now()) {
					state, kind = "completed", "recovered"
				} else {
					kind = "recovery_terminal_observed"
				}
			} else {
				state, kind = "completed", "recovered"
			}
		}
		record = ResidencyTransitionRecord{ClaimID: claimID, ClaimGeneration: claimGeneration, Revision: revision + 1, Transition: transition}
		payload, err := json.Marshal(record)
		if err != nil {
			return fmt.Errorf("encode recovered residency transition: %w", err)
		}
		var result sql.Result
		if state == "completed" {
			result, err = tx.ExecContext(ctx, `UPDATE capacity_residency_transitions SET revision=?, state='completed', transition_json=?, completed_at=? WHERE transition_id=? AND claim_id=? AND claim_generation=? AND revision=? AND state='started'`, record.Revision, string(payload), formatTime(*transition.CompletedAt), transition.ID, claimID, claimGeneration, expectedRevision)
		} else {
			result, err = tx.ExecContext(ctx, `UPDATE capacity_residency_transitions SET revision=?, transition_json=? WHERE transition_id=? AND claim_id=? AND claim_generation=? AND revision=? AND state='started'`, record.Revision, string(payload), transition.ID, claimID, claimGeneration, expectedRevision)
		}
		if err != nil {
			return fmt.Errorf("persist residency recovery: %w", err)
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed != 1 {
			return ErrResidencyTransitionConflict
		}
		return appendResidencyEvent(ctx, tx, kind, record, s.now())
	})
	if err != nil {
		return ResidencyTransitionRecord{}, err
	}
	return record, nil
}

func validateResidencyRecovery(transition ResidencyTransition, now time.Time) error {
	if transition.ID == "" || !transition.Model.Complete() || transition.Reason == "" || transition.StartedAt.IsZero() {
		return fmt.Errorf("residency recovery requires original transition and model identity")
	}
	if transition.Footprint.Source != FootprintSourceMeasured || !transition.Footprint.Verified || transition.Footprint.ObservedAt.IsZero() || transition.Footprint.ObservedAt.After(now) || now.Sub(transition.Footprint.ObservedAt) > maxResidencyFootprintAge {
		return fmt.Errorf("residency recovery requires a fresh measured physical footprint")
	}
	if transition.Footprint.Bytes < 0 {
		return fmt.Errorf("residency recovery footprint cannot be negative")
	}
	if !transition.Footprint.ObservedAt.After(transition.StartedAt) {
		return fmt.Errorf("residency recovery footprint must be measured after the original transition began")
	}
	if transition.CompletedAt != nil && transition.Footprint.ObservedAt.After(*transition.CompletedAt) {
		return fmt.Errorf("residency recovery footprint cannot follow its completion time")
	}
	if !transition.Observed.Known {
		if transition.CompletedAt != nil || transition.EffectsVerified {
			return fmt.Errorf("unknown recovery must remain incomplete and unverified")
		}
		return nil
	}
	if !validResidencyBackend(transition.Observed.Backend) || transition.CompletedAt == nil || !transition.CompletedAt.After(transition.StartedAt) || !transition.EffectsVerified {
		return fmt.Errorf("known recovery requires a valid backend, completion time, and verified owner observation")
	}
	return nil
}
