-- Lifecycle metadata lives in the Planner routing database. Workspace facts
-- are read from the selected owner database and never copied into this table.
CREATE TABLE IF NOT EXISTS workspace_export_jobs (
  id TEXT PRIMARY KEY,
  owner_key TEXT NOT NULL,
  owner_subject TEXT NOT NULL DEFAULT '',
  command_key TEXT NOT NULL,
  state TEXT NOT NULL CHECK(state IN ('queued','running','ready','canceled','failed')),
  records INTEGER NOT NULL DEFAULT 0,
  bytes INTEGER NOT NULL DEFAULT 0,
  failure TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  UNIQUE (owner_key, command_key)
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_workspace_export_active
  ON workspace_export_jobs(owner_key) WHERE state IN ('queued','running');
CREATE INDEX IF NOT EXISTS idx_workspace_export_state
  ON workspace_export_jobs(state, created_at, id);
CREATE INDEX IF NOT EXISTS idx_workspace_export_expiry
  ON workspace_export_jobs(expires_at);
