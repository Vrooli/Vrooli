-- Kept copies: one folder, kept until a day, then let go. Times are
-- RFC3339Nano strings.
CREATE TABLE IF NOT EXISTS kept_copies (
  id               TEXT PRIMARY KEY,
  idempotency_key  TEXT NOT NULL UNIQUE,
  name             TEXT NOT NULL,
  folder           TEXT NOT NULL,
  days             INTEGER NOT NULL,
  state            TEXT NOT NULL,
  reason           TEXT NOT NULL DEFAULT '',
  reason_detail    TEXT NOT NULL DEFAULT '',
  -- what the folder held, as folders.Description
  description      TEXT NOT NULL DEFAULT '{}',
  left_out         INTEGER NOT NULL DEFAULT 0,
  destination_id   TEXT NOT NULL DEFAULT '',
  destination_name TEXT NOT NULL DEFAULT '',
  -- empty once the copy is deleted from its destination
  snapshot_id      TEXT NOT NULL DEFAULT '',
  created_at       TEXT NOT NULL,
  verified_at      TEXT NOT NULL DEFAULT '',
  keep_until       TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_kept_copies_created ON kept_copies(created_at DESC);

CREATE TABLE IF NOT EXISTS kept_restores (
  id              TEXT PRIMARY KEY,
  idempotency_key TEXT NOT NULL UNIQUE,
  copy_id         TEXT NOT NULL,
  target          TEXT NOT NULL,
  state           TEXT NOT NULL,
  reason          TEXT NOT NULL DEFAULT '',
  reason_detail   TEXT NOT NULL DEFAULT '',
  created_at      TEXT NOT NULL,
  finished_at     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_kept_restores_copy ON kept_restores(copy_id, state);
