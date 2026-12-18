CREATE TABLE IF NOT EXISTS publication_intents (
  id TEXT PRIMARY KEY,
  draft_id TEXT NOT NULL,
  destination TEXT NOT NULL,
  version INTEGER NOT NULL,
  source_revision_id TEXT NOT NULL DEFAULT '',
  body_sha256 TEXT NOT NULL,
  desired_local_date TEXT NOT NULL,
  time_zone TEXT NOT NULL,
  daypart TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL CHECK (status = 'desired'),
  created_at TEXT NOT NULL,
  UNIQUE(draft_id, destination)
);
CREATE TABLE IF NOT EXISTS publication_intent_revisions (
  id TEXT PRIMARY KEY,
  intent_id TEXT NOT NULL REFERENCES publication_intents(id),
  version INTEGER NOT NULL,
  source_revision_id TEXT NOT NULL DEFAULT '',
  body_sha256 TEXT NOT NULL,
  desired_local_date TEXT NOT NULL,
  time_zone TEXT NOT NULL,
  daypart TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  UNIQUE(intent_id, version)
);
CREATE TABLE IF NOT EXISTS publication_intent_operations (
  idempotency_key TEXT PRIMARY KEY,
  request_fingerprint TEXT NOT NULL,
  intent_revision_id TEXT NOT NULL REFERENCES publication_intent_revisions(id),
  created_at TEXT NOT NULL
);

-- Editorial preparation/review intent is a separate owner fact from the
-- publication timing preference above and from Channel Manager provider state.
CREATE TABLE IF NOT EXISTS marketing_work_intent_state (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  source_revision INTEGER NOT NULL
);
INSERT INTO marketing_work_intent_state (id, source_revision) VALUES (1, 0)
  ON CONFLICT(id) DO NOTHING;
CREATE TABLE IF NOT EXISTS marketing_work_intents (
  id TEXT PRIMARY KEY,
  draft_id TEXT NOT NULL,
  revision INTEGER NOT NULL,
  source_revision_id TEXT NOT NULL,
  semantic_type TEXT NOT NULL,
  wanted_by_date TEXT NOT NULL DEFAULT '',
  time_zone TEXT NOT NULL DEFAULT '',
  remaining_effort_minutes INTEGER,
  portfolio_ref_json TEXT NOT NULL DEFAULT 'null',
  status TEXT NOT NULL CHECK (status IN ('open', 'withdrawn')),
  tombstone INTEGER NOT NULL CHECK (tombstone IN (0, 1)),
  observed_at TEXT NOT NULL,
  CHECK ((status = 'withdrawn' AND tombstone = 1) OR (status = 'open' AND tombstone = 0))
);
CREATE TABLE IF NOT EXISTS marketing_work_intent_revisions (
  id TEXT PRIMARY KEY,
  intent_id TEXT NOT NULL REFERENCES marketing_work_intents(id),
  revision INTEGER NOT NULL,
  source_revision_id TEXT NOT NULL,
  semantic_type TEXT NOT NULL,
  wanted_by_date TEXT NOT NULL DEFAULT '',
  time_zone TEXT NOT NULL DEFAULT '',
  remaining_effort_minutes INTEGER,
  portfolio_ref_json TEXT NOT NULL DEFAULT 'null',
  status TEXT NOT NULL CHECK (status IN ('open', 'withdrawn')),
  tombstone INTEGER NOT NULL CHECK (tombstone IN (0, 1)),
  observed_at TEXT NOT NULL,
  UNIQUE(intent_id, revision)
);
CREATE TABLE IF NOT EXISTS marketing_work_intent_operations (
  idempotency_key TEXT PRIMARY KEY,
  request_fingerprint TEXT NOT NULL,
  intent_revision_id TEXT NOT NULL REFERENCES marketing_work_intent_revisions(id),
  created_at TEXT NOT NULL
);
