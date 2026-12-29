package scenarioruntime

import (
	"context"
	"database/sql"
	"strings"
)

// agentSessionReapSchemaSQL is the audit of owner-safe agent session reaps
// (schema 14): one row per session stopped, or failed to stop, with the
// owner evidence that made it eligible and the memory it held.
const agentSessionReapSchemaSQL = `
CREATE TABLE IF NOT EXISTS runtime_agent_session_reaps (
  reap_id TEXT PRIMARY KEY,
  session_id TEXT NOT NULL DEFAULT '',
  scope TEXT NOT NULL DEFAULT '',
  owner_kind TEXT NOT NULL DEFAULT '',
  owner_ref TEXT NOT NULL DEFAULT '',
  owner_evidence_json TEXT NOT NULL DEFAULT '',
  liveness_detail TEXT NOT NULL DEFAULT '',
  memory_bytes INTEGER NOT NULL DEFAULT 0,
  swap_bytes INTEGER NOT NULL DEFAULT 0,
  tasks INTEGER NOT NULL DEFAULT 0,
  outcome TEXT NOT NULL,
  error TEXT NOT NULL DEFAULT '',
  initiator TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_runtime_agent_session_reaps_created ON runtime_agent_session_reaps(created_at DESC);
`

// addEditorLeaseOwner is schema 13 -> 14: the owner columns on the lease and
// the reap audit table. Columns are added one at a time and a column that is
// already present is treated as done, so the step is safe to re-run.
func addEditorLeaseOwner(ctx context.Context, db statements) error {
	for _, statement := range []string{
		`ALTER TABLE runtime_editor_leases ADD COLUMN owner_kind TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE runtime_editor_leases ADD COLUMN owner_ref TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE runtime_editor_leases ADD COLUMN owner_evidence_json TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE runtime_editor_leases ADD COLUMN owner_source TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE runtime_editor_leases ADD COLUMN owner_recorded_at TEXT`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil && !strings.Contains(strings.ToLower(err.Error()), "duplicate column name") {
			return err
		}
	}
	_, err := db.ExecContext(ctx, agentSessionReapSchemaSQL)
	return err
}

const recoverySchemaSQL = `
CREATE TABLE IF NOT EXISTS runtime_recovery_policies (
  scenario TEXT NOT NULL,
  variant TEXT NOT NULL DEFAULT 'live',
  critical INTEGER NOT NULL DEFAULT 0,
  dependency_tier INTEGER NOT NULL DEFAULT 0,
  enabled INTEGER NOT NULL DEFAULT 0,
  retry_budget INTEGER NOT NULL DEFAULT 0,
  opt_out INTEGER NOT NULL DEFAULT 0,
  updated_at TEXT NOT NULL,
  PRIMARY KEY (scenario, variant)
);
CREATE INDEX IF NOT EXISTS idx_runtime_recovery_policies_enabled
  ON runtime_recovery_policies(enabled, critical, opt_out, dependency_tier);
CREATE TABLE IF NOT EXISTS runtime_pressure_epochs (
  epoch_id TEXT PRIMARY KEY,
  status TEXT NOT NULL,
  source TEXT NOT NULL DEFAULT '',
  detected_at TEXT NOT NULL,
  cleared_at TEXT,
  updated_at TEXT NOT NULL,
  details_json TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_runtime_pressure_epochs_status
  ON runtime_pressure_epochs(status, detected_at DESC);
CREATE TABLE IF NOT EXISTS runtime_recovery_decisions (
  decision_id TEXT PRIMARY KEY,
  epoch_id TEXT NOT NULL,
  scenario TEXT NOT NULL,
  variant TEXT NOT NULL DEFAULT 'live',
  state TEXT NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  attempt INTEGER NOT NULL DEFAULT 0,
  cooldown_until TEXT,
  idempotency_key TEXT NOT NULL,
  created_at TEXT NOT NULL,
  details_json TEXT NOT NULL DEFAULT '',
  FOREIGN KEY(epoch_id) REFERENCES runtime_pressure_epochs(epoch_id) ON DELETE CASCADE,
  UNIQUE(idempotency_key)
);
CREATE INDEX IF NOT EXISTS idx_runtime_recovery_decisions_epoch
  ON runtime_recovery_decisions(epoch_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_runtime_recovery_decisions_instance
  ON runtime_recovery_decisions(scenario, variant, created_at DESC);
`

func readSchemaVersion(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (int, error) {
	var v int
	if err := db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&v); err != nil {
		return 0, err
	}
	return v, nil
}

func runtimeSchemaExists(ctx context.Context, db *sql.DB) (bool, error) {
	rows, err := db.QueryContext(ctx, `
SELECT name
FROM sqlite_master
WHERE type = 'table'
  AND name IN ('schema_version', 'runtime_instances', 'runtime_port_claims', 'runtime_supervisor_sessions')`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	return rows.Next(), rows.Err()
}
