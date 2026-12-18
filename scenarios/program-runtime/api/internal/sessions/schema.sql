CREATE TABLE IF NOT EXISTS sessions (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL,
  created_at TEXT NOT NULL,
  last_activity_at TEXT NOT NULL,
  sandbox_workspace TEXT NOT NULL DEFAULT '',
  memory_bytes INTEGER NOT NULL DEFAULT 0,
  reclaimed_reason TEXT NOT NULL DEFAULT '',
  inference_cost_micros INTEGER NOT NULL DEFAULT 0,
  inference_tokens INTEGER NOT NULL DEFAULT 0,
  inference_charge_unknown INTEGER NOT NULL DEFAULT 0,
  delegation_cost_micros INTEGER NOT NULL DEFAULT 0,
  inference_ceiling_micros INTEGER NOT NULL DEFAULT 0,
  delegation_ceiling_micros INTEGER NOT NULL DEFAULT 0,
  delegation_spend_measured INTEGER NOT NULL DEFAULT 0,
  delegation_usage_observed INTEGER NOT NULL DEFAULT 0,
  delegation_spend_note TEXT NOT NULL DEFAULT '',
  wall_budget_millis INTEGER NOT NULL DEFAULT 14400000,
  wall_consumed_millis INTEGER NOT NULL DEFAULT 0,
  cpu_budget_millis INTEGER NOT NULL DEFAULT 14400000,
  cpu_consumed_millis INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_sessions_last_activity ON sessions(last_activity_at);

-- A one-shot lease is sealed in the same transaction as session creation.
-- The private admission capability exists only in the creating manager's
-- memory; this durable marker continues to deny reuse after a restart.
CREATE TABLE IF NOT EXISTS session_one_shot (
  session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
  consumed INTEGER NOT NULL DEFAULT 0 CHECK (consumed IN (0, 1))
);

CREATE TABLE IF NOT EXISTS session_grants (
  session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  grant_name TEXT NOT NULL,
  PRIMARY KEY (session_id, grant_name)
);

CREATE INDEX IF NOT EXISTS idx_session_grants_name ON session_grants(grant_name);

CREATE TABLE IF NOT EXISTS reclamation_reasons (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id TEXT NOT NULL,
  reason TEXT NOT NULL,
  reclaimed_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_reclamation_reasons_session ON reclamation_reasons(session_id);
CREATE INDEX IF NOT EXISTS idx_reclamation_reasons_time ON reclamation_reasons(reclaimed_at);

CREATE TABLE IF NOT EXISTS session_delegations (
  -- Delegations are durable evidence and must outlive the ephemeral session
  -- lease that created them. The session id remains an attribution key, not a
  -- cascading ownership relation.
  session_id TEXT NOT NULL,
  execution_id TEXT PRIMARY KEY,
  owner TEXT NOT NULL,
  workflow_key TEXT NOT NULL,
  idempotency_key TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  last_status TEXT NOT NULL DEFAULT '',
  usage_settled INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_session_delegations_session ON session_delegations(session_id, created_at);

-- A recoverable async delegation reserves a private Agent Manager
-- idempotency key before any remote launch. Neither claim nor execution
-- ownership depends on the lifetime of the wrapper session.
CREATE TABLE IF NOT EXISTS delegation_launches (
  request_key TEXT PRIMARY KEY,
  authority TEXT NOT NULL,
  intent_digest TEXT NOT NULL,
  owner_key TEXT NOT NULL UNIQUE,
  origin_session_id TEXT NOT NULL,
  remaining_micros INTEGER NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_session_recoverable_delegation_key ON session_delegations(idempotency_key)
  WHERE idempotency_key GLOB 'program-runtime/launch/*';
