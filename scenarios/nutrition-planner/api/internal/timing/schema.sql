CREATE TABLE IF NOT EXISTS meal_timing_settings (
  workspace_id TEXT PRIMARY KEY,
  timezone TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL
);
