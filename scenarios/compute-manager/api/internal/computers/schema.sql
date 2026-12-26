-- What a person chose about one computer.
CREATE TABLE IF NOT EXISTS computer_preferences (
  computer_id TEXT PRIMARY KEY,
  name TEXT NOT NULL DEFAULT '',
  never_suggest BOOLEAN NOT NULL DEFAULT FALSE,
  never_run_tasks BOOLEAN NOT NULL DEFAULT FALSE,
  agents_allowed BOOLEAN NOT NULL DEFAULT FALSE,
  remove_after_tasks BOOLEAN NOT NULL DEFAULT FALSE
);

-- One computer keeps one id while it is listed, however many sources come to
-- know it. source_key is node:, rental: or found: and that source's own id.
CREATE TABLE IF NOT EXISTS computer_ids (
  source_key TEXT PRIMARY KEY,
  computer_id TEXT NOT NULL
);

-- Since when a computer has been seen doing nothing without a gap. It is the
-- only evidence for idle days.
CREATE TABLE IF NOT EXISTS computer_idle (
  computer_id TEXT PRIMARY KEY,
  idle_since TEXT NOT NULL,
  observed_at TEXT NOT NULL
);

-- What each watched hour showed. An hour with too few samples is unknown.
CREATE TABLE IF NOT EXISTS computer_hours (
  computer_id TEXT NOT NULL,
  -- Start of the hour in UTC.
  hour TEXT NOT NULL,
  samples INTEGER NOT NULL DEFAULT 0,
  busy INTEGER NOT NULL DEFAULT 0,
  -- The highest seen in that hour. Zero was not read.
  cores REAL NOT NULL DEFAULT 0,
  memory_bytes INTEGER NOT NULL DEFAULT 0,
  gpu_memory_bytes INTEGER NOT NULL DEFAULT 0,
  disk_bytes INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (computer_id, hour)
);

-- Something being installed on a computer, so that it carries on when the
-- screen closes and a second request finds it. A finished System Monitor
-- install stays as the record that the computer has it.
CREATE TABLE IF NOT EXISTS computer_setups (
  computer_id TEXT NOT NULL,
  -- tasks or system_monitor.
  what TEXT NOT NULL,
  -- working, needs_you, failed or done.
  state TEXT NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  -- Bridge's onboarding or run id. Empty until Bridge answered.
  operation_id TEXT NOT NULL DEFAULT '',
  address TEXT NOT NULL DEFAULT '',
  started_at TEXT NOT NULL,
  PRIMARY KEY (computer_id, what)
);
