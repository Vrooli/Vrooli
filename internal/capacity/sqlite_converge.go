package capacity

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// ConvergeClaim sets a live claim to its sized ladder: amount, preferred,
// floor and stored profile together, so the claim still names its rung. It
// keeps the status and the amount clock (amount_changed_at): the claim stays
// at the same rung, so its use is still that rung's footprint and recording
// continues. The generation moves, as for any amount change.
func (s *SQLiteStore) ConvergeClaim(ctx context.Context, claimID string, generation int64, to Convergence) (CapacityClaim, error) {
	if strings.TrimSpace(claimID) == "" {
		return CapacityClaim{}, fmt.Errorf("%w: claim_id is required", ErrInvalidClaim)
	}
	if to.AmountBytes < 0 || to.FloorBytes < 0 || to.PreferredBytes < to.FloorBytes {
		return CapacityClaim{}, fmt.Errorf("%w: converged amounts must be non-negative with floor at most preferred", ErrInvalidClaim)
	}
	profile, err := marshalProfile(to.Profile)
	if err != nil {
		return CapacityClaim{}, err
	}
	now := s.now()
	var out CapacityClaim
	err = s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		unresolved, fenceErr := hasUnresolvedResidencyTransitionTx(ctx, tx, claimID, now)
		if fenceErr != nil {
			return fenceErr
		}
		if unresolved {
			return ErrResidencyTransitionOpen
		}
		result, execErr := tx.ExecContext(ctx, `
UPDATE capacity_claims
SET amount_bytes = ?, preferred_bytes = ?, floor_bytes = ?, degrade_profile = ?, generation = generation + 1, updated_at = ?
WHERE claim_id = ? AND generation = ? AND owner_kind = ? AND status IN (?, ?)`,
			to.AmountBytes, to.PreferredBytes, to.FloorBytes, profile, formatTime(now),
			claimID, generation, OwnerKindResource, StatusGranted, StatusDegraded)
		if execErr != nil {
			return fmt.Errorf("converge capacity claim: %w", execErr)
		}
		return finishMutation(ctx, tx, result, claimID, &out)
	})
	if err != nil {
		return CapacityClaim{}, err
	}
	return out, nil
}
