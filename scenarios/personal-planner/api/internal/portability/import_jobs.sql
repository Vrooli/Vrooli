-- Only job metadata and the scrubbed preview go in the routing database.
-- Upload bytes stay in the private cache until apply, discard, or expiry.
CREATE TABLE IF NOT EXISTS workspace_import_jobs (
  id TEXT PRIMARY KEY,
  owner_key TEXT NOT NULL,
  owner_subject TEXT NOT NULL,
  command_key TEXT NOT NULL,
  state TEXT NOT NULL CHECK(state IN ('queued','validating','previewed','apply_queued','applying','committing','restored','canceled','failed')),
  records INTEGER NOT NULL DEFAULT 0,
  bytes INTEGER NOT NULL,
  failure TEXT NOT NULL DEFAULT '',
  preview TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  UNIQUE (owner_key, command_key)
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_workspace_import_active
  ON workspace_import_jobs(owner_key) WHERE state IN ('queued','validating','previewed','apply_queued','applying','committing');
CREATE INDEX IF NOT EXISTS idx_workspace_import_state
  ON workspace_import_jobs(state, created_at, id);
CREATE INDEX IF NOT EXISTS idx_workspace_import_expiry
  ON workspace_import_jobs(expires_at);
