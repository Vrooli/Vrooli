CREATE TABLE IF NOT EXISTS artwork_permission (
  workspace_id TEXT PRIMARY KEY REFERENCES workspaces(id),
  local_enabled INTEGER NOT NULL CHECK (local_enabled IN (0, 1))
);

CREATE TABLE IF NOT EXISTS artwork_jobs (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id),
  fingerprint TEXT NOT NULL,
  recipe_id TEXT NOT NULL,
  recipe_revision INTEGER NOT NULL,
  recipe_revision_created_at TEXT NOT NULL,
  recipe_name TEXT NOT NULL,
  kind TEXT NOT NULL,
  appearance TEXT NOT NULL,
  prompt TEXT NOT NULL,
  model_id TEXT NOT NULL,
  provider_url TEXT NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('quoted', 'queued', 'submitting', 'running', 'awaiting_review',
    'approved', 'available', 'rejected', 'failed', 'canceled', 'cancel_pending')),
  expires_at INTEGER NOT NULL,
  created_at INTEGER NOT NULL,
  maximum_provider_charge_cents INTEGER NOT NULL CHECK (maximum_provider_charge_cents = 0),
  reservation TEXT NOT NULL DEFAULT 'none' CHECK (reservation IN ('none', 'held', 'settled', 'released')),
  detail TEXT NOT NULL DEFAULT '',
  provider_job_id TEXT NOT NULL DEFAULT '',
  tier TEXT NOT NULL DEFAULT '',
  content_hash TEXT NOT NULL DEFAULT '',
  content_type TEXT NOT NULL DEFAULT '',
  width INTEGER NOT NULL DEFAULT 0,
  height INTEGER NOT NULL DEFAULT 0,
  content BLOB,
  UNIQUE (workspace_id, fingerprint)
);

CREATE TABLE IF NOT EXISTS artwork_job_prompt_configs (
  job_id TEXT PRIMARY KEY REFERENCES artwork_jobs(id) ON DELETE CASCADE,
  version TEXT NOT NULL,
  snapshot TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_artwork_jobs_workspace ON artwork_jobs(workspace_id, created_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS idx_artwork_active_target
  ON artwork_jobs(workspace_id, recipe_id, recipe_revision, kind, appearance)
  WHERE state = 'available';
