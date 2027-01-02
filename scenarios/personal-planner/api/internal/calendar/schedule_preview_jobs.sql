CREATE TABLE IF NOT EXISTS calendar_schedule_preview_jobs (
  id TEXT PRIMARY KEY,
  owner_key TEXT NOT NULL,
  owner_subject TEXT NOT NULL,
  request_key TEXT NOT NULL,
  input_json TEXT NOT NULL,
  state TEXT NOT NULL CHECK(state IN ('queued','running','ready','canceled','failed')),
  completed INTEGER NOT NULL DEFAULT 0 CHECK(completed >= 0),
  failure TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  UNIQUE(owner_key,request_key)
);

CREATE UNIQUE INDEX IF NOT EXISTS calendar_preview_owner_active
ON calendar_schedule_preview_jobs(owner_key) WHERE state IN ('queued','running');

CREATE INDEX IF NOT EXISTS calendar_preview_worker_queue
ON calendar_schedule_preview_jobs(state,created_at);

CREATE INDEX IF NOT EXISTS calendar_preview_owner_recent
ON calendar_schedule_preview_jobs(owner_key,created_at DESC);
