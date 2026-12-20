CREATE TABLE IF NOT EXISTS review_reflections (
  local_date TEXT PRIMARY KEY,
  text TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

-- Legacy daily "win" notes. Reflections are the one daily note now. Wins
-- stored before the merge fold in when the schema is applied; a win restored
-- from an older backup folds in as it is inserted. Neither text is lost.
CREATE TABLE IF NOT EXISTS review_wins (
  local_date TEXT PRIMARY KEY,
  text TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TRIGGER IF NOT EXISTS review_wins_fold_into_reflection AFTER INSERT ON review_wins
WHEN trim(NEW.text)<>''
BEGIN
  INSERT INTO review_reflections(local_date, text, updated_at) VALUES (NEW.local_date, NEW.text, NEW.updated_at)
    ON CONFLICT(local_date) DO UPDATE SET text=excluded.text || char(10) || char(10) || review_reflections.text
    WHERE instr(review_reflections.text, excluded.text)=0;
END;
INSERT INTO review_reflections(local_date, text, updated_at)
  SELECT local_date, text, updated_at FROM review_wins WHERE trim(text)<>''
  ON CONFLICT(local_date) DO UPDATE SET text=excluded.text || char(10) || char(10) || review_reflections.text
  WHERE instr(review_reflections.text, excluded.text)=0;
DELETE FROM review_wins;

-- A day the owner closed in review, with or without a reflection.
CREATE TABLE IF NOT EXISTS review_day_closures (
  local_date TEXT PRIMARY KEY,
  closed_at TEXT NOT NULL
);

-- Up to three work items or goals chosen as a week's priorities, keyed by
-- the week's first civil date. items_json is [{"kind":"work|goal","id":"..."}].
CREATE TABLE IF NOT EXISTS weekly_priorities (
  week_start TEXT PRIMARY KEY,
  items_json TEXT NOT NULL DEFAULT '[]',
  revision INTEGER NOT NULL CHECK (revision >= 1),
  updated_at TEXT NOT NULL
);

-- Calibration is derived on read; the former write-on-read cache is gone.
DROP TABLE IF EXISTS estimation_bias;

-- Reminder settings (internal/review/settings.go): pause switch, quiet hours
-- and choices_json, one choice per category of the category table plus muted
-- apps. lead_minutes predates categories; it is kept only so older backups
-- import, and nothing reads it.
CREATE TABLE IF NOT EXISTS reminder_preferences (
  id TEXT PRIMARY KEY,
  enabled INTEGER NOT NULL DEFAULT 1,
  quiet_start_minutes INTEGER NOT NULL DEFAULT 1320,
  quiet_end_minutes INTEGER NOT NULL DEFAULT 420,
  lead_minutes INTEGER NOT NULL DEFAULT 60,
  updated_at TEXT NOT NULL,
  choices_json TEXT NOT NULL DEFAULT '',
  revision INTEGER NOT NULL DEFAULT 1
);
INSERT OR IGNORE INTO reminder_preferences(id, updated_at) VALUES ('workspace', datetime('now'));

-- The phone recipient: the verified linked owner who last saved reminder
-- settings. Live-workspace scope only, never part of a portable export.
-- kinds_json and the review/transition columns are the former per-kind
-- delivery list, read once to carry an old opt-in into category choices.
CREATE TABLE IF NOT EXISTS reminder_delivery_settings (
  id TEXT PRIMARY KEY CHECK(id='workspace'),
  recipient TEXT NOT NULL,
  kinds_json TEXT NOT NULL,
  review_minute INTEGER NOT NULL CHECK(review_minute BETWEEN 0 AND 1439),
  transition_minutes INTEGER NOT NULL DEFAULT 0 CHECK(transition_minutes BETWEEN 0 AND 120),
  -- The weekly review nudge: ISO weekday (1 = Monday .. 7 = Sunday) and minute.
  weekly_review_weekday INTEGER NOT NULL DEFAULT 1 CHECK(weekly_review_weekday BETWEEN 1 AND 7),
  weekly_review_minute INTEGER NOT NULL DEFAULT 540 CHECK(weekly_review_minute BETWEEN 0 AND 1439),
  revision INTEGER NOT NULL DEFAULT 1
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
  hub_id TEXT NOT NULL DEFAULT '',
  -- Unix seconds the Hub accepted the notice; 0 until then.
  accepted_at INTEGER NOT NULL DEFAULT 0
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
