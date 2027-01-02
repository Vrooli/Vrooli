CREATE TABLE IF NOT EXISTS planner_time_requests (
  workspace_id TEXT NOT NULL,
  external_id TEXT NOT NULL,
  date TEXT NOT NULL,
  slot_name TEXT NOT NULL,
  kind TEXT NOT NULL,
  recipe_name TEXT NOT NULL DEFAULT '',
  minutes INTEGER NOT NULL,
  window_json TEXT NOT NULL DEFAULT '{}',
  source_revision TEXT NOT NULL,
  wanted INTEGER NOT NULL DEFAULT 1,
  delivered_revision TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL DEFAULT 'requested',
  placed_date TEXT NOT NULL DEFAULT '',
  placed_start INTEGER NOT NULL DEFAULT -1,
  placed_minutes INTEGER NOT NULL DEFAULT 0,
  planner_reminds INTEGER NOT NULL DEFAULT 0,
  planner_revision INTEGER NOT NULL DEFAULT 0,
  updated_at TEXT NOT NULL,
  PRIMARY KEY(workspace_id, external_id)
);
CREATE INDEX IF NOT EXISTS idx_planner_time_requests_date ON planner_time_requests(workspace_id, date);
CREATE TABLE IF NOT EXISTS planner_link_state (
  workspace_id TEXT PRIMARY KEY,
  list_revision INTEGER NOT NULL DEFAULT 0,
  last_synced_at TEXT NOT NULL DEFAULT '',
  last_attempt_at TEXT NOT NULL DEFAULT '',
  last_error TEXT NOT NULL DEFAULT ''
);
