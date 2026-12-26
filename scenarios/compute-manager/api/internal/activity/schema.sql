-- What happened, appended once and never changed.
CREATE TABLE IF NOT EXISTS activity_entries (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL,
  subject_id TEXT NOT NULL DEFAULT '',
  subject_name TEXT NOT NULL DEFAULT '',
  provider_name TEXT NOT NULL DEFAULT '',
  currency TEXT NOT NULL DEFAULT '',
  micros INTEGER NOT NULL DEFAULT 0,
  at TEXT NOT NULL,
  detail TEXT NOT NULL DEFAULT '',
  by_actor TEXT NOT NULL DEFAULT '',
  operation_id TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_activity_entries_at ON activity_entries(at, id);

-- One row: which notices a person wants and who receives them.
CREATE TABLE IF NOT EXISTS activity_notice_settings (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  needs_you BOOLEAN NOT NULL,
  rental_ended BOOLEAN NOT NULL,
  savings BOOLEAN NOT NULL,
  recipient TEXT NOT NULL DEFAULT '',
  problem TEXT NOT NULL DEFAULT ''
);

-- Facts already told, so that each is told once.
CREATE TABLE IF NOT EXISTS activity_notices_sent (
  fact TEXT PRIMARY KEY,
  sent_at TEXT NOT NULL
);
