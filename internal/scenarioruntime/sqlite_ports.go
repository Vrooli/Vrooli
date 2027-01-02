package scenarioruntime

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/sqliteutil"
)

func (s *SQLiteStore) AcquirePortClaim(ctx context.Context, claim PortClaim) (PortClaim, error) {
	if strings.TrimSpace(claim.ClaimID) == "" {
		claim.ClaimID = newID("claim")
	}
	if strings.TrimSpace(claim.InstanceID) == "" {
		return PortClaim{}, fmt.Errorf("acquire port claim: instance_id is required")
	}
	if strings.TrimSpace(claim.Scenario) == "" {
		return PortClaim{}, fmt.Errorf("acquire port claim: scenario is required")
	}
	claim.Variant = InstanceKey{Scenario: claim.Scenario, Variant: claim.Variant}.Normalize().Variant
	if claim.Port <= 0 {
		return PortClaim{}, fmt.Errorf("acquire port claim: port must be positive")
	}
	if claim.BindHost == "" {
		claim.BindHost = defaultBindHost
	}
	if claim.Status == "" {
		claim.Status = ClaimStatusReserved
	}
	if claim.ListenerStatus == "" {
		claim.ListenerStatus = ListenerStatusUnknown
	}
	now := s.now()
	if claim.CreatedAt.IsZero() {
		claim.CreatedAt = now
	}
	claim.UpdatedAt = now

	err := s.withTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
INSERT INTO runtime_port_claims (
  claim_id, instance_id, scenario, variant, port_name, env_var, port, bind_host, url,
  status, created_at, updated_at, expires_at, last_bound_at, last_listener_check_at,
  last_listener_seen_at, first_unbound_at, consecutive_listener_misses, listener_status,
  listener_pid, listener_process_label
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			claim.ClaimID, claim.InstanceID, claim.Scenario, claim.Variant, claim.PortName, claim.EnvVar, claim.Port, claim.BindHost,
			claim.URL, claim.Status, formatTime(claim.CreatedAt), formatTime(claim.UpdatedAt),
			formatOptionalTime(claim.ExpiresAt), formatOptionalTime(claim.LastBoundAt),
			formatOptionalTime(claim.LastListenerCheckAt), formatOptionalTime(claim.LastListenerSeenAt),
			formatOptionalTime(claim.FirstUnboundAt), claim.ConsecutiveListenerMisses, claim.ListenerStatus,
			sqliteutil.OptionalIntValue(claim.ListenerPID), claim.ListenerProcessLabel)
		if err != nil {
			if isUniqueConstraint(err) {
				return ErrActiveClaimConflict
			}
			return fmt.Errorf("insert runtime port claim: %w", err)
		}
		return nil
	})
	if err != nil {
		return PortClaim{}, err
	}
	return claim, nil
}

func (s *SQLiteStore) ReleasePortClaim(ctx context.Context, claimID string) (PortClaim, error) {
	return s.updateClaimStatus(ctx, claimID, ClaimStatusReleased)
}

// RenewReservedPortClaimsForInstance pushes expires_at forward for every claim
// of the instance that is still reserved (not yet bound), returning how many
// were renewed. The lifecycle calls this alongside its instance heartbeats so
// a slow start cannot have its reservations expired-and-stolen by a concurrent
// allocation. Bound claims carry no expiry (cleared on bind) and are skipped
// by the status filter.
func (s *SQLiteStore) RenewReservedPortClaimsForInstance(ctx context.Context, instanceID string, expiresAt time.Time) (int, error) {
	if strings.TrimSpace(instanceID) == "" {
		return 0, fmt.Errorf("renew reserved port claims: instance_id is required")
	}
	now := s.now()
	var renewed int64
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
UPDATE runtime_port_claims
SET expires_at = ?, updated_at = ?
WHERE instance_id = ? AND status = ?`,
			formatTime(expiresAt.UTC()), formatTime(now), instanceID, ClaimStatusReserved)
		if err != nil {
			return fmt.Errorf("renew reserved port claims: %w", err)
		}
		renewed, err = result.RowsAffected()
		if err != nil {
			return fmt.Errorf("inspect reserved port claim renewal: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return int(renewed), nil
}

func (s *SQLiteStore) BindPortClaim(ctx context.Context, claimID string) (PortClaim, error) {
	now := s.now()
	var out PortClaim
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		// Restrict the UPDATE to rows still in `reserved`. If the row's
		// status was flipped to `expired`, `released`, or `bound` by
		// another path between acquire and bind, the UPDATE matches zero
		// rows and we return a typed error instead of blowing past the
		// partial unique index `(port, bind_host) WHERE status IN
		// ('reserved','bound')` — which would otherwise re-add this row
		// to the index and collide with whatever active row replaced it.
		result, err := tx.ExecContext(ctx, `
UPDATE runtime_port_claims
SET status = ?, updated_at = ?, expires_at = NULL, last_bound_at = ?
WHERE claim_id = ? AND status = ?`,
			ClaimStatusBound, formatTime(now), formatTime(now), claimID, ClaimStatusReserved)
		if err != nil {
			return fmt.Errorf("bind runtime port claim: %w", err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("inspect runtime port claim bind: %w", err)
		}
		if affected == 0 {
			existing, err := getPortClaimTx(ctx, tx, claimID)
			if err != nil {
				return err
			}
			return fmt.Errorf("%w: claim %s status=%s", ErrClaimNotReservable, claimID, existing.Status)
		}
		out, err = getPortClaimTx(ctx, tx, claimID)
		return err
	})
	if err != nil {
		return PortClaim{}, err
	}
	return out, nil
}

func (s *SQLiteStore) ReleaseActivePortClaimsForInstance(ctx context.Context, instanceID string) ([]PortClaim, error) {
	if strings.TrimSpace(instanceID) == "" {
		return nil, fmt.Errorf("release active port claims: instance_id is required")
	}
	now := s.now()
	var released []PortClaim
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		if err := requireNoDemandStopTx(ctx, tx, instanceID); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, portClaimSelectSQL+`
WHERE instance_id = ? AND status IN (?, ?)
ORDER BY port ASC`,
			instanceID, ClaimStatusReserved, ClaimStatusBound)
		if err != nil {
			return fmt.Errorf("list active runtime port claims for release: %w", err)
		}
		released, err = scanPortClaims(rows)
		if closeErr := rows.Close(); closeErr != nil && err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
		if len(released) == 0 {
			return nil
		}
		result, err := tx.ExecContext(ctx, `
UPDATE runtime_port_claims
SET status = ?, updated_at = ?
WHERE instance_id = ? AND status IN (?, ?)`,
			ClaimStatusReleased, formatTime(now), instanceID, ClaimStatusReserved, ClaimStatusBound)
		if err != nil {
			return fmt.Errorf("release active runtime port claims: %w", err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("inspect runtime port claim release: %w", err)
		}
		if int(affected) != len(released) {
			return ErrStaleGeneration
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for i := range released {
		released[i].Status = ClaimStatusReleased
		released[i].UpdatedAt = now
	}
	return released, nil
}

func (s *SQLiteStore) ExpirePortClaim(ctx context.Context, claimID string) (PortClaim, error) {
	return s.updateClaimStatus(ctx, claimID, ClaimStatusExpired)
}

func (s *SQLiteStore) ListPortClaims(ctx context.Context, filter PortClaimFilter) ([]PortClaim, error) {
	query := portClaimSelectSQL
	args := []any{}
	clauses := []string{}
	if filter.Scenario != "" {
		clauses = append(clauses, "scenario = ?")
		args = append(args, filter.Scenario)
	}
	if filter.Variant != "" {
		clauses = append(clauses, "variant = ?")
		args = append(args, filter.Variant)
	}
	if filter.InstanceID != "" {
		clauses = append(clauses, "instance_id = ?")
		args = append(args, filter.InstanceID)
	}
	if len(filter.Statuses) > 0 {
		clauses = append(clauses, "status IN ("+sqliteutil.Placeholders(len(filter.Statuses))+")")
		for _, status := range filter.Statuses {
			args = append(args, status)
		}
	}
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY scenario ASC, port ASC"

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list runtime port claims: %w", err)
	}
	defer rows.Close()
	return scanPortClaims(rows)
}

func (s *SQLiteStore) ListExpiredActivePortClaims(ctx context.Context, at time.Time) ([]PortClaim, error) {
	rows, err := s.db.QueryContext(ctx, portClaimSelectSQL+`
 WHERE status IN (?, ?) AND expires_at IS NOT NULL AND expires_at <= ?
 ORDER BY scenario ASC, port ASC`,
		ClaimStatusReserved, ClaimStatusBound, formatTime(at.UTC()))
	if err != nil {
		return nil, fmt.Errorf("list expired runtime port claims: %w", err)
	}
	defer rows.Close()
	return scanPortClaims(rows)
}

// PruneTerminalPortClaims deletes expired/released claim rows whose last
// update is older than the cutoff. Terminal rows are resolved history; without
// retention they accumulate forever and every stale-claim consumer ends up
// counting tombstones.
func (s *SQLiteStore) PruneTerminalPortClaims(ctx context.Context, before time.Time) (int, error) {
	result, err := s.db.ExecContext(ctx, `
DELETE FROM runtime_port_claims
 WHERE status IN (?, ?) AND updated_at < ?`,
		ClaimStatusExpired, ClaimStatusReleased, formatTime(before.UTC()))
	if err != nil {
		return 0, fmt.Errorf("prune terminal runtime port claims: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("prune terminal runtime port claims: %w", err)
	}
	return int(affected), nil
}

// UpdatePortClaimListenerEvidenceBatch writes one tick's listener evidence
// for every observed claim inside one transaction: one statement per claim,
// one commit per tick. Under host pressure the previous per-claim
// transactions filled the supervisor log with SQLITE_BUSY. A claim that no
// longer exists is skipped; the caller records observations, not authority.
func (s *SQLiteStore) UpdatePortClaimListenerEvidenceBatch(ctx context.Context, observations map[string]ListenerObservation) (int, error) {
	if len(observations) == 0 {
		return 0, nil
	}
	claimIDs := make([]string, 0, len(observations))
	for claimID := range observations {
		if strings.TrimSpace(claimID) == "" {
			return 0, fmt.Errorf("update listener evidence: claim_id is required")
		}
		claimIDs = append(claimIDs, claimID)
	}
	sort.Strings(claimIDs)
	updated := 0
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		for _, claimID := range claimIDs {
			changed, err := updatePortClaimListenerEvidenceTx(ctx, tx, s.now(), claimID, observations[claimID])
			if err != nil {
				return err
			}
			if changed {
				updated++
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return updated, nil
}

func updatePortClaimListenerEvidenceTx(ctx context.Context, tx *sql.Tx, now time.Time, claimID string, evidence ListenerObservation) (bool, error) {
	status := normalizeListenerStatus(evidence.Status)
	checkedAt := evidence.CheckedAt
	if checkedAt.IsZero() {
		checkedAt = now
	}
	checkedAt = checkedAt.UTC()
	current, err := getPortClaimTx(ctx, tx, claimID)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	lastSeenAt := current.LastListenerSeenAt
	firstUnboundAt := current.FirstUnboundAt
	misses := current.ConsecutiveListenerMisses
	switch status {
	case ListenerStatusListening, ListenerStatusForeignListener:
		lastSeenAt = &checkedAt
		firstUnboundAt = nil
		misses = 0
	case ListenerStatusNotListening:
		if firstUnboundAt == nil {
			firstUnboundAt = &checkedAt
		}
		misses++
	case ListenerStatusInspectionUnavailable, ListenerStatusUnknown:
		// Inspection gaps should be visible, but they are not listener misses.
	}
	result, err := tx.ExecContext(ctx, `
UPDATE runtime_port_claims
SET updated_at = ?, last_listener_check_at = ?, last_listener_seen_at = ?,
  first_unbound_at = ?, consecutive_listener_misses = ?, listener_status = ?,
  listener_pid = ?, listener_process_label = ?
WHERE claim_id = ?`,
		formatTime(now), formatTime(checkedAt), formatOptionalTime(lastSeenAt),
		formatOptionalTime(firstUnboundAt), misses, status, sqliteutil.OptionalIntValue(evidence.PID),
		evidence.ProcessLabel, claimID)
	if err != nil {
		return false, fmt.Errorf("update runtime port listener evidence: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("inspect runtime port listener evidence update: %w", err)
	}
	return affected > 0, nil
}

func (s *SQLiteStore) updateClaimStatus(ctx context.Context, claimID string, status string) (PortClaim, error) {
	now := s.now()
	var out PortClaim
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		claim, err := getPortClaimTx(ctx, tx, claimID)
		if err != nil {
			return err
		}
		if err := requireNoDemandStopTx(ctx, tx, claim.InstanceID); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `
UPDATE runtime_port_claims
SET status = ?, updated_at = ?
WHERE claim_id = ?`,
			status, formatTime(now), claimID)
		if err != nil {
			return fmt.Errorf("update runtime port claim: %w", err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("inspect runtime port claim update: %w", err)
		}
		if affected == 0 {
			return ErrNotFound
		}
		out, err = getPortClaimTx(ctx, tx, claimID)
		return err
	})
	if err != nil {
		return PortClaim{}, err
	}
	return out, nil
}

func normalizeListenerStatus(status string) string {
	switch status {
	case ListenerStatusListening, ListenerStatusNotListening, ListenerStatusInspectionUnavailable, ListenerStatusForeignListener:
		return status
	default:
		return ListenerStatusUnknown
	}
}
