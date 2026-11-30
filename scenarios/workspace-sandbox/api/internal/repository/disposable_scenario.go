package repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/schedule"

	"workspace-sandbox/internal/types"
)

// DisposableScenarioStore persists the server-derived lifecycle identity
// before any action is attempted. The active sandbox row remains the source
// of the identity; this store makes retries and teardown recoverable.
type DisposableScenarioStore struct {
	db  *sql.DB
	clk schedule.Clock
}

func NewDisposableScenarioStore(db *sql.DB, clk schedule.Clock) *DisposableScenarioStore {
	if db == nil || clk == nil {
		panic("repository.NewDisposableScenarioStore: db and clock are required")
	}
	return &DisposableScenarioStore{db: db, clk: clk}
}

// Ensure creates the record once and verifies that retries derive the same
// identity. Its only compatibility migration isolates output for a legacy
// row proven never-started; all other retargeting remains forbidden.
func (s *DisposableScenarioStore) Ensure(ctx context.Context, instance types.DisposableScenarioInstance) (*types.DisposableScenarioInstance, error) {
	if instance.SandboxID == uuid.Nil || instance.Scenario == "" || instance.Variant == "" || instance.SourceRoot == "" || instance.StateRoot == "" {
		return nil, fmt.Errorf("disposable scenario identity is incomplete")
	}
	now := s.clk.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO disposable_scenario_instances (
			sandbox_id, scenario, variant, lock_key, port_namespace,
			source_root, build_output_root, state_root, status, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (sandbox_id, scenario) DO NOTHING`,
		instance.SandboxID.String(), instance.Scenario, instance.Variant, instance.LockKey,
		instance.PortNamespace, instance.SourceRoot, instance.BuildOutputRoot,
		instance.StateRoot, instance.Status, now, now)
	if err != nil {
		return nil, fmt.Errorf("persist disposable scenario identity: %w", err)
	}
	stored, err := s.Get(ctx, instance.SandboxID, instance.Scenario)
	if err != nil {
		return nil, err
	}
	if stored.Variant != instance.Variant || stored.LockKey != instance.LockKey || stored.PortNamespace != instance.PortNamespace || stored.SourceRoot != instance.SourceRoot || stored.StateRoot != instance.StateRoot {
		return nil, fmt.Errorf("disposable scenario identity changed for sandbox %s scenario %s; refusing to retarget existing instance", instance.SandboxID, instance.Scenario)
	}
	if stored.BuildOutputRoot != instance.BuildOutputRoot {
		if stored.Child != nil || stored.BuildOutputRoot != stored.SourceRoot || (stored.Status != types.DisposableScenarioPending && stored.Status != types.DisposableScenarioBlocked) {
			return nil, fmt.Errorf("disposable scenario identity changed for sandbox %s scenario %s; refusing to retarget existing instance", instance.SandboxID, instance.Scenario)
		}
		result, err := s.db.ExecContext(ctx, `UPDATE disposable_scenario_instances SET build_output_root = ?, updated_at = ?
			WHERE sandbox_id = ? AND scenario = ? AND variant = ? AND lock_key = ? AND port_namespace = ?
			AND source_root = ? AND build_output_root = source_root AND state_root = ? AND child_pid = 0 AND child_process_group = 0 AND child_start_ticks = 0 AND child_boot_id = '' AND status IN (?, ?)`,
			instance.BuildOutputRoot, now, instance.SandboxID.String(), instance.Scenario,
			instance.Variant, instance.LockKey, instance.PortNamespace, instance.SourceRoot,
			instance.StateRoot, types.DisposableScenarioPending, types.DisposableScenarioBlocked)
		if err != nil {
			return nil, fmt.Errorf("migrate never-started disposable output root: %w", err)
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return nil, fmt.Errorf("migrate never-started disposable output root: expected one unchanged row, updated %d: %v", count, err)
		}
		stored, err = s.Get(ctx, instance.SandboxID, instance.Scenario)
		if err != nil {
			return nil, err
		}
	}
	if stored.BuildOutputRoot != instance.BuildOutputRoot {
		return nil, fmt.Errorf("disposable scenario output root changed for sandbox %s scenario %s; refusing to retarget existing instance", instance.SandboxID, instance.Scenario)
	}
	return stored, nil
}

func (s *DisposableScenarioStore) Get(ctx context.Context, sandboxID uuid.UUID, scenario string) (*types.DisposableScenarioInstance, error) {
	return scanDisposableScenario(s.db.QueryRowContext(ctx, `SELECT sandbox_id, scenario, variant, lock_key, port_namespace, source_root, build_output_root, state_root, child_pid, child_process_group, child_start_ticks, child_boot_id, status FROM disposable_scenario_instances WHERE sandbox_id = ? AND scenario = ?`, sandboxID.String(), scenario))
}

type disposableScenarioScanner interface{ Scan(...any) error }

func scanDisposableScenario(scanner disposableScenarioScanner) (*types.DisposableScenarioInstance, error) {
	var out types.DisposableScenarioInstance
	var id string
	var childPID, childGroup int
	var childStartTicks int64
	var childBootID string
	if err := scanner.Scan(&id, &out.Scenario, &out.Variant, &out.LockKey, &out.PortNamespace, &out.SourceRoot, &out.BuildOutputRoot, &out.StateRoot, &childPID, &childGroup, &childStartTicks, &childBootID, &out.Status); err != nil {
		return nil, err
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return nil, fmt.Errorf("parse disposable scenario sandbox id: %w", err)
	}
	out.SandboxID = parsed
	if childPID > 0 || childGroup > 0 || childStartTicks > 0 || childBootID != "" {
		if childStartTicks < 0 {
			return nil, fmt.Errorf("disposable scenario child start ticks are invalid")
		}
		out.Child = &types.DisposableScenarioChild{PID: childPID, ProcessGroup: childGroup, StartTicks: uint64(childStartTicks), BootID: childBootID}
	}
	return &out, nil
}

func (s *DisposableScenarioStore) List(ctx context.Context, sandboxID uuid.UUID) ([]types.DisposableScenarioInstance, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT sandbox_id, scenario, variant, lock_key, port_namespace, source_root, build_output_root, state_root, child_pid, child_process_group, child_start_ticks, child_boot_id, status FROM disposable_scenario_instances WHERE sandbox_id = ? ORDER BY scenario`, sandboxID.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]types.DisposableScenarioInstance, 0)
	for rows.Next() {
		instance, err := scanDisposableScenario(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *instance)
	}
	return out, rows.Err()
}

// RecordChild persists the process incarnation after launch. It advances only
// a pre-recorded starting intent; retries cannot overwrite identity or attach
// a different child to the same disposable scenario row.
func (s *DisposableScenarioStore) RecordChild(ctx context.Context, sandboxID uuid.UUID, scenario string, child types.DisposableScenarioChild) error {
	if !child.Valid() {
		return fmt.Errorf("disposable scenario child identity is incomplete")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE disposable_scenario_instances
		SET child_pid = ?, child_process_group = ?, child_start_ticks = ?, child_boot_id = ?, status = ?, updated_at = ?
		WHERE sandbox_id = ? AND scenario = ? AND status = ? AND child_pid = 0 AND child_process_group = 0 AND child_start_ticks = 0 AND child_boot_id = ''`,
		child.PID, child.ProcessGroup, int64(child.StartTicks), child.BootID,
		types.DisposableScenarioRunning, s.clk.Now().UTC().Format(time.RFC3339Nano),
		sandboxID.String(), scenario, types.DisposableScenarioStarting)
	if err != nil {
		return fmt.Errorf("persist disposable scenario child identity: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return fmt.Errorf("disposable scenario child identity can only be recorded once for a starting instance")
	}
	return nil
}

func (s *DisposableScenarioStore) ListRestartCandidates(ctx context.Context) ([]types.DisposableScenarioInstance, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT sandbox_id, scenario, variant, lock_key, port_namespace, source_root, build_output_root, state_root, child_pid, child_process_group, child_start_ticks, child_boot_id, status FROM disposable_scenario_instances WHERE status IN (?, ?, ?) ORDER BY sandbox_id, scenario`, types.DisposableScenarioStarting, types.DisposableScenarioRunning, types.DisposableScenarioStopping)
	if err != nil {
		return nil, fmt.Errorf("list disposable scenarios for restart recovery: %w", err)
	}
	defer rows.Close()
	var candidates []types.DisposableScenarioInstance
	for rows.Next() {
		instance, err := scanDisposableScenario(rows)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, *instance)
	}
	return candidates, nil
}

func (s *DisposableScenarioStore) SetStatus(ctx context.Context, sandboxID uuid.UUID, scenario, status string) error {
	result, err := s.db.ExecContext(ctx, `UPDATE disposable_scenario_instances SET status = ?, updated_at = ? WHERE sandbox_id = ? AND scenario = ?`, status, s.clk.Now().UTC().Format(time.RFC3339Nano), sandboxID.String(), scenario)
	if err != nil {
		return fmt.Errorf("update disposable scenario status: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return sql.ErrNoRows
	}
	return nil
}

// SetRestartStatus changes a candidate only if its state has not moved since
// reconciliation read it. A concurrent lifecycle action therefore cannot be
// overwritten by stale startup evidence.
func (s *DisposableScenarioStore) SetRestartStatus(ctx context.Context, instance types.DisposableScenarioInstance, status string) (bool, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE disposable_scenario_instances SET status = ?, updated_at = ? WHERE sandbox_id = ? AND scenario = ? AND status = ?`,
		status, s.clk.Now().UTC().Format(time.RFC3339Nano), instance.SandboxID.String(), instance.Scenario, instance.Status)
	if err != nil {
		return false, fmt.Errorf("update disposable scenario restart state: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return count == 1, nil
}

// SetConfirmedChildStopped applies a liveness observation only while both the
// lifecycle state and complete child incarnation still match the read.
func (s *DisposableScenarioStore) SetConfirmedChildStopped(ctx context.Context, instance types.DisposableScenarioInstance) (bool, error) {
	if !instance.Child.Valid() {
		return false, fmt.Errorf("confirmed stop requires a complete child identity")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE disposable_scenario_instances SET status = ?, updated_at = ?
		WHERE sandbox_id = ? AND scenario = ? AND status = ? AND child_pid = ? AND child_process_group = ? AND child_start_ticks = ? AND child_boot_id = ?`,
		types.DisposableScenarioStopped, s.clk.Now().UTC().Format(time.RFC3339Nano),
		instance.SandboxID.String(), instance.Scenario, instance.Status,
		instance.Child.PID, instance.Child.ProcessGroup, int64(instance.Child.StartTicks), instance.Child.BootID)
	if err != nil {
		return false, fmt.Errorf("persist confirmed disposable child stop: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return count == 1, nil
}
