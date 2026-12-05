CREATE TABLE IF NOT EXISTS work_dependency_sets (
  work_item_id TEXT PRIMARY KEY,
  revision INTEGER NOT NULL CHECK(revision>=2)
);

-- The predecessor identity survives its erasure as an unresolved dependency.
-- No title or other predecessor content is copied into this table.
CREATE TABLE IF NOT EXISTS work_dependencies (
  work_item_id TEXT NOT NULL REFERENCES work_dependency_sets(work_item_id) ON DELETE CASCADE,
  position INTEGER NOT NULL,
  predecessor_id TEXT NOT NULL DEFAULT '',
  wait_label TEXT NOT NULL DEFAULT '',
  release_earliest TEXT NOT NULL DEFAULT '',
  release_latest TEXT NOT NULL DEFAULT '',
  lag_minutes INTEGER NOT NULL DEFAULT 0 CHECK(lag_minutes>=0),
  PRIMARY KEY(work_item_id,position)
);
CREATE INDEX IF NOT EXISTS idx_work_dependency_predecessor ON work_dependencies(predecessor_id);

CREATE TABLE IF NOT EXISTS work_dependency_commands (
  work_item_id TEXT NOT NULL REFERENCES work_dependency_sets(work_item_id) ON DELETE CASCADE,
  idempotency_key TEXT NOT NULL,
  request_json TEXT NOT NULL,
  response_json TEXT NOT NULL,
  PRIMARY KEY(work_item_id,idempotency_key)
);
