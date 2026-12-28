-- Nodes table — owned by internal/registry/. Embedded by schema.go and applied
-- via database.EnsureSchemas at boot (api/main.go through modules.AllSchemas).
-- Durable identity of trusted Vrooli nodes (OT-P0-001). Times are RFC3339Nano
-- strings matching the wire format and the time.Time round-trip in
-- sqlite.go::scanNode. Capabilities and scopes are JSON-encoded string arrays.
-- Use CREATE TABLE IF NOT EXISTS so re-runs are no-ops (migrate, never
-- recreate). Postgres-compatible column types for forward scale.
CREATE TABLE IF NOT EXISTS nodes (
  id           TEXT PRIMARY KEY,
  name         TEXT NOT NULL,
  kind         TEXT NOT NULL DEFAULT 'agent',
  deployment_tier TEXT NOT NULL DEFAULT '',
  enrollment_generation INTEGER NOT NULL DEFAULT 0,
  owner_revision INTEGER NOT NULL DEFAULT 1,
  os           TEXT NOT NULL DEFAULT '',
  arch         TEXT NOT NULL DEFAULT '',
  machine_arch TEXT NOT NULL DEFAULT '',
  binary_arch  TEXT NOT NULL DEFAULT '',
  revision     TEXT NOT NULL DEFAULT '',
  endpoint     TEXT NOT NULL DEFAULT '',
  capabilities TEXT NOT NULL DEFAULT '[]',
  scopes       TEXT NOT NULL DEFAULT '[]',
  -- First observation of the owner-side limit. Empty with full control.
  limited_at   TEXT NOT NULL DEFAULT '',
  pairing_correlation_id TEXT NOT NULL DEFAULT '',
  created_at   TEXT NOT NULL,
  updated_at   TEXT NOT NULL,
  last_seen_at TEXT NOT NULL DEFAULT '',
  revoked_at   TEXT NOT NULL DEFAULT ''
  ,capability_inventory TEXT NOT NULL DEFAULT '[]'
  ,capability_probed_at TEXT NOT NULL DEFAULT ''
  ,configuration_op_id TEXT NOT NULL DEFAULT ''
  ,configuration_state TEXT NOT NULL DEFAULT ''
  ,configuration_at TEXT NOT NULL DEFAULT ''
  ,configuration_unmet TEXT NOT NULL DEFAULT '[]'
);

CREATE TABLE IF NOT EXISTS node_update_receipts (
  request_id TEXT PRIMARY KEY,
  actor_id TEXT NOT NULL,
  target_id TEXT NOT NULL,
  subject TEXT NOT NULL,
  expected_revision INTEGER NOT NULL,
  new_revision INTEGER NOT NULL,
  payload_digest TEXT NOT NULL,
  created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_nodes_created_at ON nodes(created_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS idx_nodes_pairing_correlation
  ON nodes(pairing_correlation_id) WHERE pairing_correlation_id <> '';
