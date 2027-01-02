package scenarioruntime

// houseSchemaSQL is what the supervisor remembers about the computer as a whole
// (schema 18): the last known state of every engine, how each app was used,
// when things were started after a boot, and what the shared clock did. All of
// it is new tables, so a v17 reader is unaffected.
const houseSchemaSQL = `
CREATE TABLE IF NOT EXISTS runtime_engine_states (
  engine TEXT PRIMARY KEY,
  installed INTEGER NOT NULL,
  running INTEGER NOT NULL,
  healthy INTEGER,
  serving INTEGER,
  health TEXT NOT NULL DEFAULT '',
  status_code TEXT NOT NULL DEFAULT '',
  message TEXT NOT NULL DEFAULT '',
  probe_error TEXT NOT NULL DEFAULT '',
  declared_mode TEXT NOT NULL DEFAULT '',
  observed_mode TEXT NOT NULL DEFAULT '',
  mode_drift INTEGER NOT NULL DEFAULT 0,
  mode_reason TEXT NOT NULL DEFAULT '',
  observed_at TEXT NOT NULL,
  changed_at TEXT NOT NULL,
  idle_until TEXT,
  stopping_since TEXT
);

CREATE TABLE IF NOT EXISTS runtime_app_use (
  scenario TEXT NOT NULL,
  day TEXT NOT NULL,
  watched_seconds INTEGER NOT NULL DEFAULT 0,
  open_seconds INTEGER NOT NULL DEFAULT 0,
  held_seconds INTEGER NOT NULL DEFAULT 0,
  busy_alone_seconds INTEGER NOT NULL DEFAULT 0,
  unseen_seconds INTEGER NOT NULL DEFAULT 0,
  last_opened_at TEXT,
  PRIMARY KEY (scenario, day)
);

CREATE TABLE IF NOT EXISTS runtime_boot_starts (
  host_boot_id TEXT PRIMARY KEY,
  started_at TEXT NOT NULL,
  finished_at TEXT
);

CREATE TABLE IF NOT EXISTS runtime_clock (
  clock_id INTEGER PRIMARY KEY CHECK (clock_id = 1),
  checked_until TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS runtime_job_runs (
  run_id TEXT PRIMARY KEY,
  job_id TEXT NOT NULL,
  app TEXT NOT NULL,
  asked INTEGER NOT NULL DEFAULT 0,
  due_at TEXT,
  started_at TEXT NOT NULL,
  finished_at TEXT,
  outcome TEXT NOT NULL,
  message TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_runtime_job_runs_job ON runtime_job_runs(job_id, started_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS idx_runtime_job_runs_due
  ON runtime_job_runs(job_id, due_at)
  WHERE asked = 0;
`
