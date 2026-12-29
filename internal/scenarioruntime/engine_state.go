package scenarioruntime

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/sqliteutil"
)

// EngineIdleGrace is how long an engine stays up after the last sign of use. It
// is the same quiet spell an app gets.
const EngineIdleGrace = DemandIdleGrace

// EngineStopLimit bounds a put-to-sleep that never reported back, for example
// because the supervisor died in the middle. After it the engine may be claimed
// or started again.
const EngineStopLimit = 5 * time.Minute

// ErrEngineStopping means the engine is being put to sleep right now. A start
// waits for it instead of reviving a process that is shutting down.
var ErrEngineStopping = errors.New("the engine is being put to sleep")

// EngineState is the last known state of one engine.
type EngineState struct {
	Engine       string
	Installed    bool
	Running      bool
	Healthy      *bool
	Serving      *bool
	Health       string
	StatusCode   string
	Message      string
	ProbeError   string
	DeclaredMode string
	ObservedMode string
	ModeDrift    bool
	ModeReason   string
	ObservedAt   time.Time
	// ChangedAt is when installed, running, healthy or drift last changed.
	ChangedAt time.Time
	// IdleUntil is the end of its grace: it may sleep after this. Nil until the
	// supervisor has watched it once.
	IdleUntil *time.Time
	// StoppingSince is set while it is being put to sleep.
	StoppingSince *time.Time
}

// EngineStateRepository is what the supervisor and the start door need.
type EngineStateRepository interface {
	RecordEngineState(ctx context.Context, state EngineState) error
	ListEngineStates(ctx context.Context) ([]EngineState, error)
	ExtendEngineIdle(ctx context.Context, engines []string, until time.Time) error
	ClaimEngineSleep(ctx context.Context, engine string, users []string) (bool, error)
	ReleaseEngineSleep(ctx context.Context, engine string) error
	RequireEngineAwake(ctx context.Context, engine string) error
}

const engineStateSelectSQL = `
SELECT engine, installed, running, healthy, serving, health, status_code, message, probe_error,
  declared_mode, observed_mode, mode_drift, mode_reason, observed_at, changed_at, idle_until, stopping_since
FROM runtime_engine_states`

// RecordEngineState stores an observation. An observation older than the stored
// one is dropped: a slow sweep must not undo what a stop has just recorded.
func (s *SQLiteStore) RecordEngineState(ctx context.Context, state EngineState) error {
	state.Engine = strings.TrimSpace(state.Engine)
	if state.Engine == "" {
		return errors.New("record engine state: engine is required")
	}
	if state.ObservedAt.IsZero() {
		state.ObservedAt = s.now()
	}
	observed := formatTime(state.ObservedAt)
	return s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
INSERT INTO runtime_engine_states (engine, installed, running, healthy, serving, health, status_code, message,
  probe_error, declared_mode, observed_mode, mode_drift, mode_reason, observed_at, changed_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(engine) DO UPDATE SET
  changed_at = CASE WHEN installed IS NOT excluded.installed OR running IS NOT excluded.running
    OR healthy IS NOT excluded.healthy OR mode_drift IS NOT excluded.mode_drift
    THEN excluded.observed_at ELSE changed_at END,
  installed = excluded.installed, running = excluded.running, healthy = excluded.healthy,
  serving = excluded.serving, health = excluded.health, status_code = excluded.status_code,
  message = excluded.message, probe_error = excluded.probe_error, declared_mode = excluded.declared_mode,
  observed_mode = excluded.observed_mode, mode_drift = excluded.mode_drift, mode_reason = excluded.mode_reason,
  observed_at = excluded.observed_at
WHERE excluded.observed_at >= runtime_engine_states.observed_at`,
			state.Engine, state.Installed, state.Running, sqliteutil.OptionalValue(state.Healthy),
			sqliteutil.OptionalValue(state.Serving), state.Health, state.StatusCode, state.Message, state.ProbeError,
			state.DeclaredMode, state.ObservedMode, state.ModeDrift, state.ModeReason, observed, observed)
		if err != nil {
			return fmt.Errorf("record engine state for %s: %w", state.Engine, err)
		}
		return nil
	})
}

// ListEngineStates returns every recorded engine by name.
func (s *SQLiteStore) ListEngineStates(ctx context.Context) ([]EngineState, error) {
	rows, err := s.db.QueryContext(ctx, engineStateSelectSQL+` ORDER BY engine`)
	if err != nil {
		return nil, fmt.Errorf("list engine states: %w", err)
	}
	defer rows.Close()
	var out []EngineState
	for rows.Next() {
		state, err := scanEngineState(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, state)
	}
	return out, rows.Err()
}

func scanEngineState(row scanner) (EngineState, error) {
	var state EngineState
	var healthy, serving sql.NullBool
	var observed, changed string
	var idle, stopping sql.NullString
	if err := row.Scan(&state.Engine, &state.Installed, &state.Running, &healthy, &serving, &state.Health,
		&state.StatusCode, &state.Message, &state.ProbeError, &state.DeclaredMode, &state.ObservedMode,
		&state.ModeDrift, &state.ModeReason, &observed, &changed, &idle, &stopping); err != nil {
		return EngineState{}, mapRowErr(err)
	}
	if healthy.Valid {
		state.Healthy = &healthy.Bool
	}
	if serving.Valid {
		state.Serving = &serving.Bool
	}
	var err error
	if state.ObservedAt, err = sqliteutil.ParseRequiredTime(observed); err != nil {
		return EngineState{}, fmt.Errorf("parse engine observed_at: %w", err)
	}
	if state.ChangedAt, err = sqliteutil.ParseRequiredTime(changed); err != nil {
		return EngineState{}, fmt.Errorf("parse engine changed_at: %w", err)
	}
	if state.IdleUntil, err = sqliteutil.ParseOptionalTime(idle); err != nil {
		return EngineState{}, fmt.Errorf("parse engine idle_until: %w", err)
	}
	if state.StoppingSince, err = sqliteutil.ParseOptionalTime(stopping); err != nil {
		return EngineState{}, fmt.Errorf("parse engine stopping_since: %w", err)
	}
	return state, nil
}

// ExtendEngineIdle keeps engines awake until the given time. It never shortens
// a grace that is already longer.
func (s *SQLiteStore) ExtendEngineIdle(ctx context.Context, engines []string, until time.Time) error {
	if len(engines) == 0 {
		return nil
	}
	deadline := formatTime(until)
	return s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE runtime_engine_states SET idle_until = ?
WHERE engine IN (`+sqliteutil.Placeholders(len(engines))+`) AND (idle_until IS NULL OR idle_until < ?)`,
			append(append([]any{deadline}, stringsToAny(engines)...), deadline)...)
		if err != nil {
			return fmt.Errorf("extend engine idle: %w", err)
		}
		return nil
	})
}

// ClaimEngineSleep decides, in one transaction, that an engine may be stopped:
// it is running, its grace is over, nobody else is stopping it, and none of the
// apps that use it is running or on its way up. Start operations are recorded
// before an app touches its engines, so an app that starts at this moment either
// is seen here or finds the claim and waits.
func (s *SQLiteStore) ClaimEngineSleep(ctx context.Context, engine string, users []string) (bool, error) {
	now := s.now()
	claimed := false
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		claimed = false
		if len(users) > 0 {
			held := `SELECT EXISTS (SELECT 1 FROM runtime_instances WHERE status IN (?, ?) AND scenario IN (` + sqliteutil.Placeholders(len(users)) + `))
  OR EXISTS (SELECT 1 FROM runtime_start_operations WHERE status = ? AND scenario IN (` + sqliteutil.Placeholders(len(users)) + `))`
			args := append([]any{StatusStarting, StatusRunning}, stringsToAny(users)...)
			args = append(append(args, StartOperationStatusRunning), stringsToAny(users)...)
			var inUse bool
			if err := tx.QueryRowContext(ctx, held, args...).Scan(&inUse); err != nil {
				return fmt.Errorf("check who uses %s: %w", engine, err)
			}
			if inUse {
				return nil
			}
		}
		result, err := tx.ExecContext(ctx, `UPDATE runtime_engine_states SET stopping_since = ?
WHERE engine = ? AND running = 1 AND idle_until IS NOT NULL AND idle_until <= ?
  AND (stopping_since IS NULL OR stopping_since <= ?)`,
			formatTime(now), engine, formatTime(now), formatTime(now.Add(-EngineStopLimit)))
		if err != nil {
			return fmt.Errorf("claim sleep for %s: %w", engine, err)
		}
		affected, err := result.RowsAffected()
		claimed = affected == 1
		return err
	})
	return claimed, err
}

// ReleaseEngineSleep ends a claim, whether the engine stopped or not.
func (s *SQLiteStore) ReleaseEngineSleep(ctx context.Context, engine string) error {
	return s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE runtime_engine_states SET stopping_since = NULL WHERE engine = ?`, engine)
		return err
	})
}

// RequireEngineAwake is asked before an engine is started or relied on. It also
// starts a new grace, so the engine cannot fall asleep under its new user.
func (s *SQLiteStore) RequireEngineAwake(ctx context.Context, engine string) error {
	now := s.now()
	return s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		var stopping bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM runtime_engine_states
WHERE engine = ? AND stopping_since IS NOT NULL AND stopping_since > ?)`,
			engine, formatTime(now.Add(-EngineStopLimit))).Scan(&stopping); err != nil {
			return fmt.Errorf("check whether %s is going to sleep: %w", engine, err)
		}
		if stopping {
			return fmt.Errorf("%w: %s", ErrEngineStopping, engine)
		}
		deadline := formatTime(now.Add(EngineIdleGrace))
		_, err := tx.ExecContext(ctx, `UPDATE runtime_engine_states SET idle_until = ?, stopping_since = NULL
WHERE engine = ? AND (idle_until IS NULL OR idle_until < ?)`, deadline, engine, deadline)
		return err
	})
}
