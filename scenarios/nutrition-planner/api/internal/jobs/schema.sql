CREATE TABLE IF NOT EXISTS jobs (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL,
  type TEXT NOT NULL,
  dedup_key TEXT NOT NULL,
  request_hash TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL,
  input_revisions_json TEXT NOT NULL DEFAULT '[]',
  attempts INTEGER NOT NULL DEFAULT 0,
  provider TEXT NOT NULL DEFAULT '',
  budget_units INTEGER NOT NULL DEFAULT 0,
  result_reference TEXT NOT NULL DEFAULT '',
  error_code TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(workspace_id, type, dedup_key)
);
CREATE INDEX IF NOT EXISTS idx_jobs_workspace_updated ON jobs(workspace_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS recurring_plan_settings (
  workspace_id TEXT PRIMARY KEY,
  enabled INTEGER NOT NULL,
  weekday INTEGER NOT NULL,
  local_time TEXT NOT NULL,
  timezone TEXT NOT NULL,
  starts_on TEXT NOT NULL,
  revision INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS recurring_plan_drafts (
  workspace_id TEXT NOT NULL,
  period TEXT NOT NULL,
  from_date TEXT NOT NULL,
  to_date TEXT NOT NULL,
  base_revision INTEGER NOT NULL,
  draft_json TEXT NOT NULL,
  dismissed INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (workspace_id, period)
);

CREATE TABLE IF NOT EXISTS recurring_plan_attempts (
  workspace_id TEXT NOT NULL,
  period TEXT NOT NULL,
  schedule_revision INTEGER NOT NULL,
  attempts INTEGER NOT NULL,
  retry_after_ms INTEGER NOT NULL,
  PRIMARY KEY (workspace_id, period)
);
