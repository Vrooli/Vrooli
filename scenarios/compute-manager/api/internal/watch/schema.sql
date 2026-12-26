-- One row: who this Compute Manager is to a watcher. A watcher serves one
-- sender, so the id is made once and never changes.
CREATE TABLE IF NOT EXISTS watch_sender (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  sender_id TEXT NOT NULL
);

-- Every computer that may hold a list. An old watcher stays here until its
-- program and keys are gone, because until then it can still end a rental.
CREATE TABLE IF NOT EXISTS watch_hosts (
  node_id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  -- chosen keeps watch, next takes over once it has confirmed, leaving is
  -- being removed.
  role TEXT NOT NULL,
  -- SHA-256 of the program that was asked for, and when.
  program TEXT NOT NULL DEFAULT '',
  asked_at TEXT NOT NULL DEFAULT '',
  -- The program answered at least once.
  installed BOOLEAN NOT NULL DEFAULT FALSE,
  sent_version INTEGER NOT NULL DEFAULT 0,
  confirmed_version INTEGER NOT NULL DEFAULT 0,
  heard_at TEXT NOT NULL DEFAULT '',
  -- How far its clock was ahead of this one when it last answered.
  ahead_seconds INTEGER NOT NULL DEFAULT 0,
  report_json TEXT NOT NULL DEFAULT '{}',
  problem TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_watch_hosts_one_each ON watch_hosts(role) WHERE role <> 'leaving';

-- Keys delivered to a computer, by Bridge's own id, so each is taken back.
CREATE TABLE IF NOT EXISTS watch_keys (
  node_id TEXT NOT NULL,
  provider_id TEXT NOT NULL,
  grant_id TEXT NOT NULL,
  PRIMARY KEY (node_id, provider_id)
);

-- What watchers did. A result is stored before the watcher is told it may
-- forget it, and handed to the rental record until that succeeds.
CREATE TABLE IF NOT EXISTS watch_results (
  id TEXT PRIMARY KEY,
  node_id TEXT NOT NULL,
  rental_id TEXT NOT NULL,
  result_json TEXT NOT NULL,
  stored_at TEXT NOT NULL,
  taken_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_watch_results_taken ON watch_results(taken_at, stored_at);
