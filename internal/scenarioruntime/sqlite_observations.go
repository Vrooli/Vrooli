package scenarioruntime

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/sqliteutil"
)

func (s *SQLiteStore) UpsertHealthSnapshot(ctx context.Context, snapshot HealthSnapshot) (HealthSnapshot, error) {
	if snapshot.InstanceID == "" {
		return HealthSnapshot{}, fmt.Errorf("upsert health snapshot: instance_id is required")
	}
	if snapshot.Scenario == "" {
		return HealthSnapshot{}, fmt.Errorf("upsert health snapshot: scenario is required")
	}
	if snapshot.Status == "" {
		snapshot.Status = HealthStatusUnknown
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO runtime_health_snapshots (
  instance_id, scenario, build_identity, runtime_release_id, runtime_release_operation_id, start_operation_id, status, readiness, checked_at, latency_ms, error, response_json, schema_valid
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(instance_id) DO UPDATE SET
  scenario = excluded.scenario,
  build_identity = excluded.build_identity,
  runtime_release_id = excluded.runtime_release_id,
  runtime_release_operation_id = excluded.runtime_release_operation_id,
  start_operation_id = excluded.start_operation_id,
  status = excluded.status,
  readiness = excluded.readiness,
  checked_at = excluded.checked_at,
  latency_ms = excluded.latency_ms,
  error = excluded.error,
  response_json = excluded.response_json,
  schema_valid = excluded.schema_valid`,
		snapshot.InstanceID, snapshot.Scenario, snapshot.BuildIdentity, snapshot.RuntimeReleaseID, snapshot.RuntimeReleaseOperationID, snapshot.StartOperationID, snapshot.Status, optionalBoolValue(snapshot.Readiness),
		formatOptionalTime(snapshot.CheckedAt), optionalInt64Value(snapshot.LatencyMillis),
		snapshot.Error, snapshot.ResponseJSON, optionalBoolValue(snapshot.SchemaValid))
	if err != nil {
		return HealthSnapshot{}, fmt.Errorf("upsert health snapshot: %w", err)
	}
	return snapshot, nil
}

func (s *SQLiteStore) GetHealthSnapshot(ctx context.Context, instanceID string) (HealthSnapshot, error) {
	return scanHealthSnapshot(s.db.QueryRowContext(ctx, `
SELECT instance_id, scenario, build_identity, runtime_release_id, runtime_release_operation_id, start_operation_id, status, readiness, checked_at, latency_ms, error, response_json, schema_valid
FROM runtime_health_snapshots
WHERE instance_id = ?`, instanceID))
}

func (s *SQLiteStore) AddProcessRef(ctx context.Context, ref ProcessRef) (ProcessRef, error) {
	if strings.TrimSpace(ref.RefID) == "" {
		ref.RefID = newID("proc")
	}
	if strings.TrimSpace(ref.InstanceID) == "" {
		return ProcessRef{}, fmt.Errorf("add process ref: instance_id is required")
	}
	if ref.StartedAt.IsZero() {
		ref.StartedAt = s.now()
	}
	if strings.TrimSpace(ref.Status) == "" {
		ref.Status = ProcessRefStatusRunning
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO runtime_process_refs (
  ref_id, instance_id, pid, pgid, process_id, step, command, log_file, status, started_at, ended_at, host_boot_id
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ref.RefID, ref.InstanceID, sqliteutil.OptionalIntValue(ref.PID), sqliteutil.OptionalIntValue(ref.PGID),
		ref.ProcessID, ref.Step, ref.Command, ref.LogFile, ref.Status,
		formatTime(ref.StartedAt), formatOptionalTime(ref.EndedAt), ref.HostBootID)
	if err != nil {
		return ProcessRef{}, fmt.Errorf("insert runtime process ref: %w", err)
	}
	return ref, nil
}

func (s *SQLiteStore) UpdateProcessRefStatus(ctx context.Context, refID string, status string, endedAt *time.Time) (ProcessRef, error) {
	if strings.TrimSpace(refID) == "" {
		return ProcessRef{}, fmt.Errorf("update process ref: ref_id is required")
	}
	var ended any
	if endedAt != nil {
		normalized := endedAt.UTC()
		ended = formatTime(normalized)
	}
	var out ProcessRef
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
UPDATE runtime_process_refs
SET status = ?, ended_at = ?
WHERE ref_id = ?`,
			status, ended, refID)
		if err != nil {
			return fmt.Errorf("update runtime process ref: %w", err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("inspect runtime process ref update: %w", err)
		}
		if affected == 0 {
			return ErrNotFound
		}
		out, err = getProcessRefTx(ctx, tx, refID)
		return err
	})
	if err != nil {
		return ProcessRef{}, err
	}
	return out, nil
}

func (s *SQLiteStore) ListProcessRefs(ctx context.Context, instanceID string) ([]ProcessRef, error) {
	query := processRefSelectSQL
	args := []any{}
	if strings.TrimSpace(instanceID) != "" {
		query += ` WHERE instance_id = ?`
		args = append(args, instanceID)
	}
	query += ` ORDER BY started_at ASC, ref_id ASC`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list runtime process refs: %w", err)
	}
	defer rows.Close()
	return scanProcessRefs(rows)
}

func (s *SQLiteStore) RecordEvent(ctx context.Context, event Event) (Event, error) {
	return s.recordEvent(ctx, s.db, event)
}

type eventWriter interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func (s *SQLiteStore) recordEvent(ctx context.Context, dst eventWriter, event Event) (Event, error) {
	if strings.TrimSpace(event.EventID) == "" {
		event.EventID = newID("evt")
	}
	if strings.TrimSpace(event.EventType) == "" {
		return Event{}, fmt.Errorf("record runtime event: event_type is required")
	}
	if event.CreatedAt.IsZero() {
		event.CreatedAt = s.now()
	}
	_, err := dst.ExecContext(ctx, `
INSERT INTO runtime_events (event_id, instance_id, scenario, event_type, created_at, details_json)
VALUES (?, ?, ?, ?, ?, ?)`,
		event.EventID, nullableString(event.InstanceID), event.Scenario, event.EventType,
		formatTime(event.CreatedAt), event.DetailsJSON)
	if err != nil {
		return Event{}, fmt.Errorf("insert runtime event: %w", err)
	}
	return event, nil
}
