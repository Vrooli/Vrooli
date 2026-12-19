-- The owner's durable decision on an Inbox item Planner does not own: a
-- source request, Content Desk owner work, a Portfolio action or booked
-- source time under review. Work items keep their own decision.
-- decision: someday | dropped | converted (became the Planner work item) |
-- kept (the owner keeps booked time as it is).
-- basis names the version of the item a decision answers ('' for any); a
-- decision on an older version no longer hides the item.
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
  allocation_id TEXT NOT NULL DEFAULT '',
  allocation_revision INTEGER NOT NULL DEFAULT 0,
  -- The command wrote inbox_decisions; undo restores previous_decision
  -- (empty: the item had no decision and returns to the Inbox).
  decision_set INTEGER NOT NULL DEFAULT 0,
  previous_decision TEXT NOT NULL DEFAULT '',
  -- What the command left; undo is refused once a later decision replaced it.
  decision_after TEXT NOT NULL DEFAULT '',
  response_json TEXT NOT NULL,
  -- The rest of the inverse: the decision basis, a source booking to restore,
  -- a calendar move, a Portfolio acceptance or a Planner estimate (JSON).
  inverse_json TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  undone_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_inbox_triage_records_created ON inbox_triage_records(created_at);
