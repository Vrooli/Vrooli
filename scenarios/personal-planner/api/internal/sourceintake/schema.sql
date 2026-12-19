CREATE TABLE IF NOT EXISTS scheduling_source_intents (
  id TEXT PRIMARY KEY,
  source_id TEXT NOT NULL,
  object_type TEXT NOT NULL,
  object_id TEXT NOT NULL,
  occurrence_key TEXT NOT NULL,
  intent_json TEXT NOT NULL,
  work_item_id TEXT NOT NULL UNIQUE,
  allocation_id TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL,
  UNIQUE(source_id,object_type,object_id,occurrence_key)
);
CREATE INDEX IF NOT EXISTS idx_scheduling_source_intents_recent ON scheduling_source_intents(source_id,updated_at DESC);

CREATE TABLE IF NOT EXISTS scheduling_source_deliveries (
  source_id TEXT NOT NULL,
  command_key TEXT NOT NULL,
  fingerprint TEXT NOT NULL,
  PRIMARY KEY(source_id,command_key)
);

CREATE TABLE IF NOT EXISTS scheduling_source_commands (
  intent_id TEXT NOT NULL REFERENCES scheduling_source_intents(id),
  command_key TEXT NOT NULL,
  fingerprint TEXT NOT NULL,
  PRIMARY KEY(intent_id,command_key)
);

CREATE TABLE IF NOT EXISTS scheduling_source_reservations (
  allocation_id TEXT PRIMARY KEY REFERENCES calendar_allocations(id),
  intent_id TEXT NOT NULL REFERENCES scheduling_source_intents(id),
  source_sequence INTEGER NOT NULL,
  source_revision TEXT NOT NULL,
  constraint_version TEXT NOT NULL,
  timezone TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS source_activity (
  id TEXT PRIMARY KEY,
  source_id TEXT NOT NULL,
  object_type TEXT NOT NULL,
  object_id TEXT NOT NULL,
  sequence INTEGER NOT NULL,
  intent_json TEXT NOT NULL,
  removed INTEGER NOT NULL DEFAULT 0,
  state TEXT NOT NULL DEFAULT '',
  window_start TEXT NOT NULL DEFAULT '',
  window_end TEXT NOT NULL DEFAULT '',
  notify_when_done INTEGER NOT NULL DEFAULT 0,
  updated_at TEXT NOT NULL,
  UNIQUE(source_id,object_type,object_id)
);
CREATE INDEX IF NOT EXISTS idx_source_activity_window ON source_activity(window_start,window_end);
