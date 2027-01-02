-- Legacy: the owner's decisions on Inbox items earlier versions listed
-- (source requests, Content Desk owner work, Portfolio actions, booked
-- source time under review). Nothing writes it now; the time requests that
-- replaced those items adopt a decision and delete it (internal/requests).
-- decision: someday | dropped | converted | kept.
CREATE TABLE IF NOT EXISTS inbox_decisions (
  item_kind TEXT NOT NULL,
  item_id TEXT NOT NULL,
  decision TEXT NOT NULL,
  work_item_id TEXT NOT NULL DEFAULT '',
  decided_at TEXT NOT NULL,
  basis TEXT NOT NULL DEFAULT '',
  PRIMARY KEY(item_kind, item_id)
);

-- One row per triage command: its idempotency receipt and how to undo it.
CREATE TABLE IF NOT EXISTS inbox_triage_records (
  token TEXT PRIMARY KEY,
  idempotency_key TEXT NOT NULL UNIQUE,
  request_digest TEXT NOT NULL,
  item_kind TEXT NOT NULL,
  item_id TEXT NOT NULL,
  action TEXT NOT NULL,
  work_item_id TEXT NOT NULL DEFAULT '',
  work_undo_token TEXT NOT NULL DEFAULT '',
  -- Legacy columns of retired source bookings and Inbox decisions; unused.
  allocation_id TEXT NOT NULL DEFAULT '',
  allocation_revision INTEGER NOT NULL DEFAULT 0,
  decision_set INTEGER NOT NULL DEFAULT 0,
  previous_decision TEXT NOT NULL DEFAULT '',
  decision_after TEXT NOT NULL DEFAULT '',
  response_json TEXT NOT NULL,
  -- The rest of the inverse (JSON): a time request answer, a calendar move
  -- or a Portfolio acceptance.
  inverse_json TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  undone_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_inbox_triage_records_created ON inbox_triage_records(created_at);
