package scenarioruntime

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/vrooli/vrooli/internal/sqliteutil"
)

// RestoreDemandStopCandidate clears a transient stopping claim after a
// preflight could not prove process identity. It is deliberately scoped to
// demand-managed rows and is idempotent for a candidate already reclaimed by a
// concurrent stop path.
func (s *SQLiteStore) RestoreDemandStopCandidate(ctx context.Context, instanceID string, generation int64, phase string) (Instance, error) {
	instanceID = strings.TrimSpace(instanceID)
	if instanceID == "" {
		return Instance{}, fmt.Errorf("restore demand stop candidate: instance_id is required")
	}
	now := s.now()
	var out Instance
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		var irreversible bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM runtime_demand_stops WHERE instance_id = ? AND generation = ? AND signaling_started = 1)`, instanceID, generation).Scan(&irreversible); err != nil {
			return err
		}
		if irreversible {
			return fmt.Errorf("%w: demand termination has begun; running cannot be restored", ErrDemandLeaseConflict)
		}
		result, err := tx.ExecContext(ctx, `
UPDATE runtime_instances
SET status = ?, phase = ?, stop_reason = '', updated_at = ?
WHERE instance_id = ? AND generation = ?
  AND supervision_policy = ? AND status = ?`,
			StatusRunning, phase, formatTime(now), instanceID, generation,
			SupervisionPolicyDemand, StatusStopping)
		if err != nil {
			return fmt.Errorf("restore demand stop candidate %s: %w", instanceID, err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("inspect restored demand stop candidate %s: %w", instanceID, err)
		}
		if affected == 0 {
			out, err = getInstanceTx(ctx, tx, instanceID)
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM runtime_demand_stops WHERE instance_id = ? AND generation = ?`, instanceID, generation); err != nil {
			return err
		}
		out, err = getInstanceTx(ctx, tx, instanceID)
		if err != nil {
			return err
		}
		return s.auditDemandInstanceTx(ctx, tx, demandAuditStopRestored, out)
	})
	if err != nil {
		return Instance{}, err
	}
	return out, nil
}

func (s *SQLiteStore) getDemandLease(ctx context.Context, leaseID string) (DemandLease, error) {
	return scanDemandLease(s.db.QueryRowContext(ctx, demandLeaseSelectSQL+` WHERE lease_id = ?`, leaseID))
}

type demandLeaseRow interface{ Scan(...any) error }

func getDemandLeaseTx(ctx context.Context, tx *sql.Tx, leaseID string) (DemandLease, error) {
	return scanDemandLease(tx.QueryRowContext(ctx, demandLeaseSelectSQL+` WHERE lease_id = ?`, leaseID))
}

func scanDemandLease(row demandLeaseRow) (DemandLease, error) {
	var out DemandLease
	var created, renewed, expires string
	if err := row.Scan(&out.LeaseID, &out.Scenario, &out.Variant, &out.ConsumerID, &out.Kind, &out.RequestID, &created, &renewed, &expires, &out.Status, &out.StopReason, &out.MetadataJSON); err != nil {
		if err == sql.ErrNoRows {
			return DemandLease{}, ErrNotFound
		}
		return DemandLease{}, err
	}
	var err error
	if out.CreatedAt, err = sqliteutil.ParseRequiredTime(created); err != nil {
		return DemandLease{}, err
	}
	if out.LastRenewedAt, err = sqliteutil.ParseRequiredTime(renewed); err != nil {
		return DemandLease{}, err
	}
	if out.ExpiresAt, err = sqliteutil.ParseRequiredTime(expires); err != nil {
		return DemandLease{}, err
	}
	return out, nil
}

func scanDemandLeases(rows *sql.Rows) ([]DemandLease, error) {
	defer rows.Close()
	var out []DemandLease
	for rows.Next() {
		lease, err := scanDemandLease(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, lease)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func stringsToAny(values []string) []any {
	args := make([]any, len(values))
	for i, value := range values {
		args[i] = value
	}
	return args
}
