CREATE TABLE IF NOT EXISTS fast_schedules (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL,
  revision INTEGER NOT NULL,
  data_json TEXT NOT NULL,
  idempotency_key TEXT NOT NULL,
  request_hash TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(workspace_id, idempotency_key)
);
CREATE INDEX IF NOT EXISTS fast_schedules_by_workspace ON fast_schedules(workspace_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS fast_schedule_revisions (
  schedule_id TEXT NOT NULL,
  revision INTEGER NOT NULL,
  workspace_id TEXT NOT NULL,
  data_json TEXT NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY(schedule_id, revision),
  FOREIGN KEY(schedule_id) REFERENCES fast_schedules(id)
);
