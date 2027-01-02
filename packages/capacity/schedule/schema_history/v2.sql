CREATE TABLE IF NOT EXISTS schedule_jobs (
  job_id            TEXT PRIMARY KEY,
  kind              TEXT NOT NULL,
  owner             TEXT NOT NULL,
  series            TEXT NOT NULL,
  tier              TEXT NOT NULL,
  ram_bytes         INTEGER NOT NULL,
  cpu_milli         INTEGER NOT NULL,
  vram_bytes        INTEGER NOT NULL,
  gpu_uuid          TEXT NOT NULL,
  no_reclaim        INTEGER NOT NULL,
  self_admits       INTEGER NOT NULL,
  command           TEXT NOT NULL,
  model_affinity    TEXT NOT NULL,
  est_seconds       REAL NOT NULL,
  est_items         INTEGER NOT NULL,
  est_tokens        INTEGER NOT NULL,
  value             REAL NOT NULL,
  not_before_at     TEXT NOT NULL,
  deadline_at       TEXT,
  batch_key         TEXT NOT NULL,
  max_batch         INTEGER NOT NULL,
  max_attempts      INTEGER NOT NULL,
  payload_ref       TEXT NOT NULL,
  checkpoint        TEXT NOT NULL,
  state             TEXT NOT NULL,
  attempts          INTEGER NOT NULL,
  leases            INTEGER NOT NULL,
  deferrals         INTEGER NOT NULL,
  hold              TEXT NOT NULL,
  last_reason       TEXT NOT NULL,
  lease_owner       TEXT NOT NULL,
  lease_expires_at  TEXT,
  created_at        TEXT NOT NULL,
  updated_at        TEXT NOT NULL,
  started_at        TEXT,
  finished_at       TEXT,
  start_mode         TEXT NOT NULL DEFAULT 'quiet',
  asked_by_kind      TEXT NOT NULL DEFAULT '',
  asked_by           TEXT NOT NULL DEFAULT '',
  limit_seconds      REAL NOT NULL DEFAULT 0,
  attempt_started_at TEXT,
  failure_kind       TEXT NOT NULL DEFAULT '',
  exit_code          INTEGER,
  peak_ram_bytes     INTEGER NOT NULL DEFAULT 0,
  peak_cpu_milli     INTEGER NOT NULL DEFAULT 0,
  peak_vram_bytes    INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_schedule_jobs_ready
  ON schedule_jobs (state, not_before_at);
CREATE INDEX IF NOT EXISTS idx_schedule_jobs_kind ON schedule_jobs (kind);
CREATE INDEX IF NOT EXISTS idx_schedule_jobs_owner ON schedule_jobs (owner);
CREATE INDEX IF NOT EXISTS idx_schedule_jobs_model ON schedule_jobs (model_affinity);

CREATE TABLE IF NOT EXISTS schedule_runs (
  run_id             TEXT PRIMARY KEY,
  job_id             TEXT NOT NULL,
  kind               TEXT NOT NULL,
  owner              TEXT NOT NULL,
  series             TEXT NOT NULL,
  tier               TEXT NOT NULL,
  model_affinity     TEXT NOT NULL,
  started_at         TEXT NOT NULL,
  finished_at        TEXT,
  estimated_seconds  REAL NOT NULL,
  actual_seconds     REAL NOT NULL,
  items              INTEGER NOT NULL,
  tokens             INTEGER NOT NULL,
  model_load         INTEGER NOT NULL,
  outcome            TEXT NOT NULL,
  failure_kind       TEXT NOT NULL DEFAULT '',
  peak_ram_bytes     INTEGER NOT NULL DEFAULT 0,
  peak_cpu_milli     INTEGER NOT NULL DEFAULT 0,
  peak_vram_bytes    INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_schedule_runs_window ON schedule_runs (started_at);
CREATE INDEX IF NOT EXISTS idx_schedule_runs_job ON schedule_runs (job_id, outcome);
CREATE INDEX IF NOT EXISTS idx_schedule_runs_measure ON schedule_runs (kind, owner, series, outcome, finished_at);

CREATE TABLE IF NOT EXISTS schedule_models (
  model            TEXT PRIMARY KEY,
  first_loaded_at  TEXT NOT NULL,
  last_used_at     TEXT NOT NULL
);
