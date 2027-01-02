CREATE TABLE IF NOT EXISTS meal_feedback (
  workspace_id TEXT NOT NULL,
  date TEXT NOT NULL,
  recipe_id TEXT NOT NULL,
  portion TEXT NOT NULL DEFAULT '',
  minutes INTEGER NOT NULL DEFAULT 0,
  recorded_at TEXT NOT NULL,
  PRIMARY KEY(workspace_id, date)
);

CREATE TABLE IF NOT EXISTS meal_preference_signals (
  sequence INTEGER PRIMARY KEY AUTOINCREMENT,
  workspace_id TEXT NOT NULL,
  event_key TEXT NOT NULL,
  recipe_id TEXT NOT NULL,
  source TEXT NOT NULL,
  meal_date TEXT NOT NULL,
  slot_name TEXT NOT NULL,
  signal TEXT NOT NULL,
  recorded_at TEXT NOT NULL,
  cooldown_until TEXT NOT NULL,
  UNIQUE(workspace_id, event_key)
);

CREATE INDEX IF NOT EXISTS meal_preference_signals_by_workspace
  ON meal_preference_signals(workspace_id, sequence);

CREATE TABLE IF NOT EXISTS meal_preference_settings (
  workspace_id TEXT PRIMARY KEY,
  cooldown_days INTEGER NOT NULL CHECK (cooldown_days BETWEEN 1 AND 60),
  learned_reset_sequence INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS meal_discovery_settings (
  workspace_id TEXT PRIMARY KEY,
  quick_active_minutes INTEGER NOT NULL DEFAULT 15 CHECK (quick_active_minutes BETWEEN 5 AND 90 AND quick_active_minutes % 5 = 0)
);

CREATE TABLE IF NOT EXISTS meal_slot_settings (
  workspace_id TEXT PRIMARY KEY,
  frequency INTEGER NOT NULL DEFAULT 2 CHECK (frequency BETWEEN 1 AND 3)
);

CREATE TABLE IF NOT EXISTS meal_slot_pair_settings (
  workspace_id TEXT NOT NULL,
  suggested_slot TEXT NOT NULL,
  target_slot TEXT NOT NULL,
  frequency INTEGER NOT NULL CHECK (frequency BETWEEN 1 AND 3),
  PRIMARY KEY(workspace_id, suggested_slot, target_slot),
  CHECK (suggested_slot <> target_slot)
);

-- Preserve the former workspace-wide preference as each directional pair.
INSERT OR IGNORE INTO meal_slot_pair_settings(workspace_id, suggested_slot, target_slot, frequency)
SELECT legacy.workspace_id, source.slot, target.slot, legacy.frequency
FROM meal_slot_settings AS legacy
CROSS JOIN (SELECT 'breakfast' AS slot UNION ALL SELECT 'lunch' UNION ALL SELECT 'dinner' UNION ALL SELECT 'snack') AS source
CROSS JOIN (SELECT 'breakfast' AS slot UNION ALL SELECT 'lunch' UNION ALL SELECT 'dinner' UNION ALL SELECT 'snack') AS target
WHERE source.slot <> target.slot;
