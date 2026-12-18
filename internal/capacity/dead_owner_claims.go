package capacity

import (
	"context"
	"database/sql"
	"fmt"
)

// expireDeadHolderClaimsTx moves active claims whose holder process is proven
// gone to expired. A killed or timed-out holder never reaches its release, and
// until this sweep its claim kept charging the ledger for its whole TTL.
//
// Only a holder recorded in this process's PID namespace is probed; a PID from
// another namespace (a sandbox, a container) proves nothing here, so those
// claims wait for their TTL. Uncertain probes are "not gone". A claim with an
// unresolved residency transition keeps its row for that transition's owner.
// The caller holds the write transaction.
func (s *SQLiteStore) expireDeadHolderClaimsTx(ctx context.Context, tx *sql.Tx, expired *[]CapacityClaim) error {
	rows, err := tx.QueryContext(ctx, claimSelectSQL+`
WHERE status IN (?, ?, ?) AND holder_pid > 0
ORDER BY created_at ASC`, StatusReserved, StatusGranted, StatusDegraded)
	if err != nil {
		return fmt.Errorf("list held capacity claims: %w", err)
	}
	candidates, scanErr := scanClaims(rows)
	if closeErr := rows.Close(); closeErr != nil && scanErr == nil {
		scanErr = closeErr
	}
	if scanErr != nil {
		return scanErr
	}
	for _, claim := range candidates {
		if !holderGone(claim.Holder) {
			continue
		}
		now := s.now()
		unresolved, err := hasUnresolvedResidencyTransitionTx(ctx, tx, claim.ClaimID, now)
		if err != nil {
			return err
		}
		if unresolved {
			continue
		}
		result, err := tx.ExecContext(ctx, `
UPDATE capacity_claims
SET status = ?, generation = generation + 1, updated_at = ?
WHERE claim_id = ? AND generation = ? AND status IN (?, ?, ?)`, StatusExpired, formatTime(now), claim.ClaimID, claim.Generation, StatusReserved, StatusGranted, StatusDegraded)
		if err != nil {
			return fmt.Errorf("expire dead-holder capacity claim %s: %w", claim.ClaimID, err)
		}
		if n, raErr := result.RowsAffected(); raErr != nil || n == 0 {
			continue
		}
		claim.Status = StatusExpired
		claim.Generation++
		claim.UpdatedAt = now
		*expired = append(*expired, claim)
	}
	return nil
}
