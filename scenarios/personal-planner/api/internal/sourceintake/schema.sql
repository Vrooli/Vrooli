-- Machine activity (FYI). The scheduling_source_* tables of the retired
-- intent path are no longer created; Time Requests replaced them.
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
