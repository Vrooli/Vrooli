-- Jobs table — owned by internal/jobs/. Embedded by schema.go and applied via
-- database.EnsureSchemas at boot through the modules.AllSchemas registry. Times
-- are RFC3339Nano strings (matching the time.Time round-trip in store.go).
-- Server-owned durable jobs: rows persist across client disconnects and survive
-- restarts (recovery marks orphaned non-terminal jobs as failed/interrupted).
CREATE TABLE IF NOT EXISTS jobs (
  id                TEXT PRIMARY KEY,
  owner_key         TEXT NOT NULL DEFAULT 'personal-local-owner',
  actor_kind        TEXT NOT NULL DEFAULT 'owner',
  caller_app        TEXT NOT NULL DEFAULT '',
  operation         TEXT NOT NULL,
  lane              TEXT NOT NULL,
  priority          TEXT NOT NULL DEFAULT 'service',
  state             TEXT NOT NULL,
  progress          INTEGER NOT NULL DEFAULT 0,
  message           TEXT NOT NULL DEFAULT '',
  error             TEXT NOT NULL DEFAULT '',
  result_ref        TEXT NOT NULL DEFAULT '',
  -- meta is the backend's JSON record of the run (model, tier, cost_usd). A
  -- column rather than a side table: it is written once with the terminal
  -- state, read whole, and never queried by key.
  meta              TEXT NOT NULL DEFAULT '',
  payload           BLOB,
  client_operation_id TEXT NOT NULL DEFAULT '',
  request_fingerprint TEXT NOT NULL DEFAULT '',
  execution_timeout_seconds INTEGER NOT NULL DEFAULT 0,
  test_mode INTEGER NOT NULL DEFAULT 0,
  estimated_seconds INTEGER NOT NULL DEFAULT 0,
  created_at        TEXT NOT NULL,
  started_at        TEXT NOT NULL DEFAULT '',
  finished_at       TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_jobs_state ON jobs(state);
CREATE INDEX IF NOT EXISTS idx_jobs_created_at ON jobs(created_at DESC);
-- Owner indexes are installed by EnsureOwnerIndexes after additive migration.

-- A reference may belong to several jobs. References selected in any
-- revision, or explicitly kept, outlive the cache budget.
CREATE TABLE IF NOT EXISTS output_usage (
  owner_key TEXT NOT NULL,
  ref TEXT NOT NULL,
  kept INTEGER NOT NULL DEFAULT 0 CHECK (kept IN (0,1)),
  last_used TEXT NOT NULL,
  PRIMARY KEY(owner_key,ref)
);

-- A revision holds its inputs and selected outputs until permanently erased.
-- Explicit Keep is independent so emptying Trash cannot undo it.
CREATE TABLE IF NOT EXISTS output_claim (
  owner_key TEXT NOT NULL,
  ref TEXT NOT NULL,
  revision_id TEXT NOT NULL,
  PRIMARY KEY(owner_key,ref,revision_id)
);
CREATE INDEX IF NOT EXISTS idx_output_claim_revision ON output_claim(revision_id);
CREATE VIEW IF NOT EXISTS protected_output AS
  SELECT u.owner_key,u.ref,u.last_used,
    (u.kept OR EXISTS (SELECT 1 FROM output_claim c WHERE c.owner_key=u.owner_key AND c.ref=u.ref)) AS kept
  FROM output_usage u;
