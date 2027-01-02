CREATE TABLE IF NOT EXISTS meal_reminder_preferences (
  workspace_id TEXT NOT NULL,
  category TEXT NOT NULL,
  enabled INTEGER NOT NULL,
  lead_minutes INTEGER NOT NULL,
  PRIMARY KEY(workspace_id, category)
);
CREATE TABLE IF NOT EXISTS meal_reminder_receipts (
  subject TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS meal_reminder_delivery (
  workspace_id TEXT PRIMARY KEY,
  state TEXT NOT NULL DEFAULT 'not_tried',
  last_sent_at TEXT NOT NULL DEFAULT '',
  last_attempt_at TEXT NOT NULL DEFAULT '',
  last_error TEXT NOT NULL DEFAULT ''
);
