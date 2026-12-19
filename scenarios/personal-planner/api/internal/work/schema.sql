CREATE TABLE IF NOT EXISTS work_items (
  id TEXT PRIMARY KEY,
  title TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  remaining_minutes INTEGER NOT NULL DEFAULT 0,
  original_estimate_minutes INTEGER NOT NULL DEFAULT 0,
  status TEXT NOT NULL DEFAULT 'open',
  completed_at TEXT NOT NULL DEFAULT '',
  snoozed_until TEXT NOT NULL DEFAULT '',
  source_label TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  -- deep|admin|errand|other; '' when the owner has not chosen one.
  kind TEXT NOT NULL DEFAULT '',
  -- YYYY-MM-DD in the workspace timezone, '' when none.
  due_date TEXT NOT NULL DEFAULT '',
  -- At most one goal per task; '' when unlinked.
  goal_id TEXT NOT NULL DEFAULT '',
  -- The owner's explicit triage choice: '' | goal | someday.
  triage_decision TEXT NOT NULL DEFAULT '',
  -- Stable reference to the record the work came from, e.g. portfolio:<event>.
  origin_ref TEXT NOT NULL DEFAULT '',
  revision INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX IF NOT EXISTS idx_work_items_created_at ON work_items(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_work_items_completed_at ON work_items(completed_at, id)
  WHERE status='complete' AND completed_at<>'';

CREATE TABLE IF NOT EXISTS work_item_create_receipts (
  idempotency_key TEXT PRIMARY KEY NOT NULL,
  result_json TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS work_item_estimation_changes (
  id TEXT PRIMARY KEY,
  work_item_id TEXT NOT NULL,
  previous_minutes INTEGER NOT NULL,
  new_minutes INTEGER NOT NULL,
  reason_code TEXT NOT NULL DEFAULT '',
  changed_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_work_item_estimation_changes_item ON work_item_estimation_changes(work_item_id, changed_at DESC);

CREATE TABLE IF NOT EXISTS work_item_completion_history (
  id TEXT PRIMARY KEY,
  work_item_id TEXT NOT NULL,
  original_estimate_minutes INTEGER NOT NULL,
  final_actual_minutes INTEGER NOT NULL,
  variance_minutes INTEGER NOT NULL,
  created_date TEXT NOT NULL,
  completed_date TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_work_item_completion_history_item ON work_item_completion_history(work_item_id, completed_date DESC);

CREATE TABLE IF NOT EXISTS work_item_snoozes (
  id TEXT PRIMARY KEY,
  work_item_id TEXT NOT NULL,
  until_date TEXT NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_work_item_snoozes_item ON work_item_snoozes(work_item_id, created_at DESC);

CREATE TABLE IF NOT EXISTS work_item_archives (
  work_item_id TEXT PRIMARY KEY REFERENCES work_items(id),
  previous_status TEXT NOT NULL,
  archived_at TEXT NOT NULL,
  revision TEXT NOT NULL
);

-- Content-free receipts prevent an old create or delete retry from restoring
-- personal data after its explicit removal.
CREATE TABLE IF NOT EXISTS deleted_work_create_keys (
  key_digest TEXT PRIMARY KEY
);
CREATE TABLE IF NOT EXISTS work_item_deletion_receipts (
  id_digest TEXT PRIMARY KEY,
  preview_digest TEXT NOT NULL
);

-- Ordered checklist for one task.
CREATE TABLE IF NOT EXISTS work_item_steps (
  id TEXT PRIMARY KEY,
  work_item_id TEXT NOT NULL REFERENCES work_items(id),
  position INTEGER NOT NULL,
  title TEXT NOT NULL,
  done INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_work_item_steps_item ON work_item_steps(work_item_id, position);

-- Owner commands with no dedicated history table (completion, reopen, drop,
-- restore, someday, goal and field edits). detail_json is command-specific.
CREATE TABLE IF NOT EXISTS work_item_events (
  id TEXT PRIMARY KEY,
  work_item_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  detail_json TEXT NOT NULL DEFAULT '{}',
  occurred_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_work_item_events_item ON work_item_events(work_item_id, occurred_at DESC);

-- One row per undoable command. The inverse applies only while the work item
-- still has revision_after, so an undo never overwrites a later change.
CREATE TABLE IF NOT EXISTS work_undo_records (
  token TEXT PRIMARY KEY,
  work_item_id TEXT NOT NULL,
  command TEXT NOT NULL,
  payload_json TEXT NOT NULL,
  revision_after INTEGER NOT NULL,
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_work_undo_records_item ON work_undo_records(work_item_id);
CREATE INDEX IF NOT EXISTS idx_work_undo_records_created ON work_undo_records(created_at);

-- CaptureWork receipts. A replay with the same key and request returns the
-- first result; erasing the work records the key digest in
-- deleted_work_create_keys so a late retry cannot restore it.
CREATE TABLE IF NOT EXISTS work_capture_receipts (
  idempotency_key TEXT PRIMARY KEY NOT NULL,
  request_digest TEXT NOT NULL,
  result_json TEXT NOT NULL,
  work_item_id TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_work_capture_receipts_item ON work_capture_receipts(work_item_id);
