package scenarioruntime

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/sqliteutil"
)

func (s *SQLiteStore) CreateInstance(ctx context.Context, in Instance) (Instance, error) {
	if strings.TrimSpace(in.InstanceID) == "" {
		in.InstanceID = newID("inst")
	}
	if strings.TrimSpace(in.Scenario) == "" {
		return Instance{}, fmt.Errorf("create instance: scenario is required")
	}
	// Normalize the variant through the InstanceKey SSOT so an empty/whitespace
	// variant becomes "live" and casing is canonical — the per-(scenario,variant)
	// uniqueness and generation counter depend on it being normalized.
	in.Variant = InstanceKey{Scenario: in.Scenario, Variant: in.Variant}.Normalize().Variant
	now := s.now()
	if in.Status == "" {
		in.Status = StatusStarting
	}
	if in.OwnerKind == "" {
		in.OwnerKind = OwnerKindLifecycle
	}
	if in.SupervisionPolicy == "" {
		in.SupervisionPolicy = SupervisionPolicyManaged
	}
	if in.StartedAt.IsZero() {
		in.StartedAt = now
	}
	in.UpdatedAt = now
	in.SchemaVersion = SchemaVersion

	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		if in.Generation <= 0 {
			next, err := nextGeneration(ctx, tx, in.Scenario, in.Variant)
			if err != nil {
				return err
			}
			in.Generation = next
		}
		_, err := tx.ExecContext(ctx, `
INSERT INTO runtime_instances (
  instance_id, scenario, build_identity, runtime_release_id, runtime_release_operation_id, start_operation_id, variant, generation, scope_path, sandbox_id, status, phase,
  started_at, updated_at, last_heartbeat_at, heartbeat_deadline_at, stopped_at,
  stop_reason, owner_kind, owner_pid, working_dir, host_boot_id, host_session_id,
  supervisor_id, supervised_at, last_reconciled_at, reconciliation_status,
  reconciliation_reason, supervision_policy, schema_version
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			in.InstanceID, in.Scenario, in.BuildIdentity, in.RuntimeReleaseID, in.RuntimeReleaseOperationID, in.StartOperationID, in.Variant, in.Generation, in.ScopePath, in.SandboxID, in.Status, in.Phase,
			formatTime(in.StartedAt), formatTime(in.UpdatedAt), formatOptionalTime(in.LastHeartbeatAt),
			formatOptionalTime(in.HeartbeatDeadlineAt), formatOptionalTime(in.StoppedAt),
			in.StopReason, in.OwnerKind, sqliteutil.OptionalIntValue(in.OwnerPID), in.WorkingDir, in.HostBootID, in.HostSessionID,
			in.SupervisorID, formatOptionalTime(in.SupervisedAt), formatOptionalTime(in.LastReconciledAt),
			in.ReconciliationStatus, in.ReconciliationReason, in.SupervisionPolicy, in.SchemaVersion)
		if err != nil {
			return fmt.Errorf("insert runtime instance: %w", err)
		}
		return nil
	})
	if err != nil {
		return Instance{}, err
	}
	return in, nil
}

func (s *SQLiteStore) UpdateInstanceStatus(ctx context.Context, instanceID string, generation int64, status string, phase string) (Instance, error) {
	now := s.now()
	var out Instance
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		// A demand claim may have committed after the lifecycle preflight.
		// A generic update must never steal its generation, even by writing
		// "stopping" over "stopping".
		if err := requireNoDemandStopTx(ctx, tx, instanceID); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `
UPDATE runtime_instances
SET status = ?, phase = ?, updated_at = ?
WHERE instance_id = ? AND generation = ?`,
			status, phase, formatTime(now), instanceID, generation)
		if err != nil {
			return fmt.Errorf("update runtime instance: %w", err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("inspect runtime instance update: %w", err)
		}
		if affected == 0 {
			return ErrStaleGeneration
		}
		out, err = getInstanceTx(ctx, tx, instanceID)
		return err
	})
	if err != nil {
		return Instance{}, err
	}
	return out, nil
}

func (s *SQLiteStore) GetInstance(ctx context.Context, instanceID string) (Instance, error) {
	return scanInstance(s.db.QueryRowContext(ctx, instanceSelectSQL+` WHERE instance_id = ?`, instanceID))
}

func (s *SQLiteStore) UpdateInstanceBuildIdentity(ctx context.Context, instanceID string, generation int64, identity string) (Instance, error) {
	now := s.now()
	var out Instance
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
UPDATE runtime_instances
SET build_identity = ?, updated_at = ?
WHERE instance_id = ? AND generation = ?`,
			identity, formatTime(now), instanceID, generation)
		if err != nil {
			return fmt.Errorf("update runtime instance build identity: %w", err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("inspect runtime instance build identity update: %w", err)
		}
		if affected == 0 {
			return ErrStaleGeneration
		}
		out, err = getInstanceTx(ctx, tx, instanceID)
		return err
	})
	if err != nil {
		return Instance{}, err
	}
	return out, nil
}

func (s *SQLiteStore) ListInstances(ctx context.Context, filter InstanceFilter) ([]Instance, error) {
	query := instanceSelectSQL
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
	if len(filter.Statuses) > 0 {
		clauses = append(clauses, "status IN ("+sqliteutil.Placeholders(len(filter.Statuses))+")")
		for _, status := range filter.Statuses {
			args = append(args, status)
		}
	}
	if filter.SupervisorID != "" {
		clauses = append(clauses, "supervisor_id = ?")
		args = append(args, filter.SupervisorID)
	}
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	if filter.LatestOnly {
		if filter.Scenario == "" || filter.Variant == "" {
			return nil, fmt.Errorf("latest runtime generation requires scenario and variant")
		}
		// The unique (scenario, variant, generation) index supports a
		// reverse seek and stops at the first row that passes the filters.
		query += " ORDER BY generation DESC LIMIT 1"
	} else {
		query += " ORDER BY scenario ASC, generation DESC"
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list runtime instances: %w", err)
	}
	defer rows.Close()
	return scanInstances(rows)
}

func (s *SQLiteStore) ExpireInstance(ctx context.Context, instanceID string, reason string) (Instance, error) {
	if strings.TrimSpace(instanceID) == "" {
		return Instance{}, fmt.Errorf("expire runtime instance: instance_id is required")
	}
	now := s.now()
	if strings.TrimSpace(reason) == "" {
		reason = "runtime reconciliation expired stale instance"
	}
	var out Instance
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
UPDATE runtime_instances
SET status = ?, updated_at = ?, stopped_at = ?, stop_reason = ?
WHERE instance_id = ? AND status IN (?, ?)`,
			StatusExpired, formatTime(now), formatTime(now), reason, instanceID, StatusStarting, StatusRunning)
		if err != nil {
			return fmt.Errorf("expire runtime instance: %w", err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("inspect runtime instance expiry: %w", err)
		}
		if affected == 0 {
			return ErrNotFound
		}
		out, err = getInstanceTx(ctx, tx, instanceID)
		return err
	})
	if err != nil {
		return Instance{}, err
	}
	return out, nil
}

// ExpireStaleStartingLeases reaps leases stuck in status='starting'. A lease is
// only a candidate once its heartbeat deadline has elapsed, and only condemned
// when the guard can show the starter is gone (see StaleStartingTrigger) — a
// live owner mid-setup keeps its lease no matter how long the build runs.
func (s *SQLiteStore) ExpireStaleStartingLeases(ctx context.Context, at time.Time, guard StartingLeaseGuard) ([]Instance, error) {
	at = at.UTC()
	var expired []Instance
	var reasons []string
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, instanceSelectSQL+`
WHERE status = ? AND heartbeat_deadline_at IS NOT NULL AND heartbeat_deadline_at <= ?
ORDER BY scenario ASC, generation DESC`,
			StatusStarting, formatTime(at))
		if err != nil {
			return fmt.Errorf("list stale starting runtime leases: %w", err)
		}
		candidates, err := scanInstances(rows)
		if closeErr := rows.Close(); closeErr != nil && err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
		expired = expired[:0]
		reasons = reasons[:0]
		for _, candidate := range candidates {
			trigger, ok := StaleStartingTrigger(candidate, guard, at)
			if !ok {
				continue
			}
			expired = append(expired, candidate)
			reasons = append(reasons, trigger)
		}
		if len(expired) == 0 {
			return nil
		}
		// Expire by explicit (instance_id, generation) rather than by re-running
		// the deadline predicate, so a row that changed under us fails loudly
		// instead of being swept up by a broad UPDATE.
		for i, instance := range expired {
			result, err := tx.ExecContext(ctx, `
UPDATE runtime_instances
SET status = ?, updated_at = ?, stop_reason = ?
WHERE instance_id = ? AND generation = ? AND status = ?`,
				StatusExpired, formatTime(s.now()), staleStartingStopReason(reasons[i]),
				instance.InstanceID, instance.Generation, StatusStarting)
			if err != nil {
				return fmt.Errorf("expire stale starting runtime lease %s: %w", instance.InstanceID, err)
			}
			affected, err := result.RowsAffected()
			if err != nil {
				return fmt.Errorf("inspect stale starting runtime lease expiry %s: %w", instance.InstanceID, err)
			}
			if affected == 0 {
				return ErrStaleGeneration
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for i := range expired {
		expired[i].Status = StatusExpired
		expired[i].UpdatedAt = s.now()
		expired[i].StopReason = staleStartingStopReason(reasons[i])
	}
	return expired, nil
}

func staleStartingStopReason(trigger string) string {
	if strings.TrimSpace(trigger) == "" {
		return staleStartingStopReasonPrefix
	}
	return staleStartingStopReasonPrefix + " (" + trigger + ")"
}

func nextGeneration(ctx context.Context, tx *sql.Tx, scenario, variant string) (int64, error) {
	var generation sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT MAX(generation) FROM runtime_instances WHERE scenario = ? AND variant = ?`, scenario, variant).Scan(&generation); err != nil {
		return 0, fmt.Errorf("read next runtime generation: %w", err)
	}
	if !generation.Valid {
		return 1, nil
	}
	return generation.Int64 + 1, nil
}
