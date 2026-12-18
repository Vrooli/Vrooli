CREATE TABLE IF NOT EXISTS review_reflections (
  local_date TEXT PRIMARY KEY,
  text TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS review_wins (
  local_date TEXT PRIMARY KEY,
  text TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS estimation_bias (
  period TEXT PRIMARY KEY,
  avg_error_percent REAL NOT NULL DEFAULT 0,
  over_ratio REAL NOT NULL DEFAULT 0,
  under_ratio REAL NOT NULL DEFAULT 0,
  by_category_json TEXT NOT NULL DEFAULT '{}',
  accuracy_trend_json TEXT NOT NULL DEFAULT '[]',
  sample_size INTEGER NOT NULL DEFAULT 0,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS reminder_preferences (
  id TEXT PRIMARY KEY,
  enabled INTEGER NOT NULL DEFAULT 1,
  quiet_start_minutes INTEGER NOT NULL DEFAULT 1320,
  quiet_end_minutes INTEGER NOT NULL DEFAULT 420,
  lead_minutes INTEGER NOT NULL DEFAULT 60,
  updated_at TEXT NOT NULL
);
INSERT OR IGNORE INTO reminder_preferences(id, updated_at) VALUES ('workspace', datetime('now'));

-- Delivery scope is opt-in on a live workspace and never part of a portable export.
CREATE TABLE IF NOT EXISTS reminder_delivery_settings (
  id TEXT PRIMARY KEY CHECK(id='workspace'),
  recipient TEXT NOT NULL,
  kinds_json TEXT NOT NULL,
  review_minute INTEGER NOT NULL CHECK(review_minute BETWEEN 0 AND 1439),
  transition_minutes INTEGER NOT NULL DEFAULT 0 CHECK(transition_minutes BETWEEN 0 AND 120)
);

CREATE TABLE IF NOT EXISTS reminder_delivery_jobs (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL,
  expires_at INTEGER NOT NULL,
  next_attempt_at INTEGER NOT NULL,
  attempts INTEGER NOT NULL DEFAULT 0,
  lease_until INTEGER NOT NULL DEFAULT 0,
  lease_token TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL DEFAULT 'pending',
  last_error TEXT NOT NULL DEFAULT '',
  hub_id TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS reminder_delivery_expiry ON reminder_delivery_jobs(expires_at);

CREATE TABLE IF NOT EXISTS review_learning_evidence (
  work_item_id TEXT PRIMARY KEY,
  actual_id TEXT NOT NULL DEFAULT '',
  actual_revision INTEGER NOT NULL DEFAULT 0,
  cohort TEXT NOT NULL,
  changed_scope INTEGER NOT NULL CHECK(changed_scope IN (0,1)),
  revision INTEGER NOT NULL CHECK(revision>=1)
);

CREATE TABLE IF NOT EXISTS review_learning_decisions (
  offer_id TEXT PRIMARY KEY,
  evidence_key TEXT NOT NULL UNIQUE,
  cohort TEXT NOT NULL,
  choice TEXT NOT NULL CHECK(choice IN ('accept','dismiss')),
  previous_reserve INTEGER NOT NULL,
  offered_reserve INTEGER NOT NULL,
  profile_revision INTEGER NOT NULL,
  sample_count INTEGER NOT NULL,
  covered_days INTEGER NOT NULL,
  decided_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS review_learning_decision_receipts (
  idempotency_key TEXT PRIMARY KEY,
  request_json TEXT NOT NULL,
  response_json TEXT NOT NULL
);
