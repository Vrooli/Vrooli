-- Artifact distributions — owned by internal/artifacts/. Embedded by schema.go
-- and applied via database.EnsureSchemas at boot (api/main.go through
-- modules.AllSchemas). Non-git artifact distribution (OT-P1-003): one durable
-- Distribution record per delivery, holding the device-sync-hub reference +
-- metadata only — never the bytes (DATA.md). Times are RFC3339Nano strings
-- matching the wire format and the time.Time round-trip in sqlite.go. Use CREATE
-- TABLE IF NOT EXISTS so re-runs are no-ops (migrate, never recreate). Postgres-
-- compatible column types for forward scale.
CREATE TABLE IF NOT EXISTS distributions (
  id               TEXT PRIMARY KEY,
  node_id          TEXT NOT NULL,
  name             TEXT NOT NULL DEFAULT '',
  source_ref       TEXT NOT NULL DEFAULT '',
  destination_path TEXT NOT NULL DEFAULT '',
  status           INTEGER NOT NULL DEFAULT 0,
  delivery_ref     TEXT NOT NULL DEFAULT '',
  detail           TEXT NOT NULL DEFAULT '',
  created_at       TEXT NOT NULL,
  updated_at       TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_distributions_created_at ON distributions(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_distributions_node_id ON distributions(node_id);

-- Closure shipment intent and receipt. File bytes remain in the directed
-- transfer system or target-side stage; this row is only recovery metadata.
CREATE TABLE IF NOT EXISTS closure_shipments (
  id TEXT PRIMARY KEY,
  idempotency_key TEXT NOT NULL UNIQUE,
  target_id TEXT NOT NULL,
  source_ref TEXT NOT NULL,
  destination TEXT NOT NULL,
  closure_digest TEXT NOT NULL,
  inventory_digest TEXT NOT NULL,
  prior_revision TEXT NOT NULL DEFAULT '',
  new_revision TEXT NOT NULL,
  stage_ref TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL,
  actual_inventory_digest TEXT NOT NULL DEFAULT '',
  actual_files_json TEXT NOT NULL DEFAULT '[]',
  selection_receipt_ref TEXT UNIQUE,
  selection_digest TEXT NOT NULL DEFAULT '',
  deployment_id TEXT NOT NULL DEFAULT '',
  machine_id TEXT NOT NULL DEFAULT '',
  node_id TEXT NOT NULL DEFAULT '',
  enrollment_generation INTEGER NOT NULL DEFAULT 0,
  desired_revision INTEGER NOT NULL DEFAULT 0,
  active_revision TEXT NOT NULL DEFAULT '',
  result TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_closure_shipments_target ON closure_shipments(target_id, created_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS idx_closure_shipments_revision ON closure_shipments(target_id, destination, new_revision);

-- Produced run artifacts are bounded evidence bytes (for example a screenshot),
-- distinct from large artifact distribution. They are owned by the run and may
-- only be written by that run's authenticated node.
CREATE TABLE IF NOT EXISTS produced_artifacts (
  run_id       TEXT NOT NULL,
  name         TEXT NOT NULL,
  media_type   TEXT NOT NULL DEFAULT 'application/octet-stream',
  data         BLOB NOT NULL,
  size_bytes   INTEGER NOT NULL,
  artifact_ref TEXT NOT NULL,
  created_at   TEXT NOT NULL,
  PRIMARY KEY (run_id, name)
);

CREATE INDEX IF NOT EXISTS idx_produced_artifacts_created_at ON produced_artifacts(created_at DESC);

-- One row for each folder sent to a computer or brought back from one. The
-- contents are never here: they are read from and written to the folders at
-- both ends. The state is what callers see; the rest is what it takes to go on
-- after a restart, on either side.
CREATE TABLE IF NOT EXISTS folder_transfers (
  id              TEXT PRIMARY KEY,
  idempotency_key TEXT NOT NULL UNIQUE,
  node_id         TEXT NOT NULL,
  direction       TEXT NOT NULL,
  state           TEXT NOT NULL,
  standby_node_id TEXT NOT NULL DEFAULT '',
  -- 1 while something still has to happen, on this computer or another.
  open            INTEGER NOT NULL DEFAULT 1,
  detail_json     TEXT NOT NULL,
  created_at      TEXT NOT NULL,
  updated_at      TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_folder_transfers_open ON folder_transfers(open, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_folder_transfers_node ON folder_transfers(node_id, created_at DESC);
