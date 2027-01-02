CREATE TABLE IF NOT EXISTS publication_events (
  publication_id TEXT NOT NULL,
  revision INTEGER NOT NULL CHECK (revision > 0),
  scope TEXT NOT NULL,
  request_key TEXT NOT NULL,
  request_sha256 TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('publish','withdraw')),
  entry_id TEXT NOT NULL,
  actor_json TEXT NOT NULL,
  access_revision INTEGER NOT NULL DEFAULT 0 CHECK (access_revision >= 0),
  admitted_trust_revision INTEGER NOT NULL DEFAULT 0 CHECK (admitted_trust_revision >= 0),
  reason TEXT NOT NULL,
  changed_at TEXT NOT NULL,
  PRIMARY KEY (publication_id, revision),
  UNIQUE (scope, request_key),
  CHECK ((kind = 'publish' AND entry_id <> '' AND reason = '') OR
         (kind = 'withdraw' AND entry_id = '' AND reason <> '' AND revision > 1))
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS publication_artifacts (
  publication_id TEXT NOT NULL,
  revision INTEGER NOT NULL,
  body TEXT NOT NULL,
  body_sha256 TEXT NOT NULL,
  reuse_terms TEXT NOT NULL,
  rights_basis TEXT NOT NULL,
  source_json TEXT NOT NULL,
  PRIMARY KEY (publication_id, revision),
  FOREIGN KEY (publication_id, revision) REFERENCES publication_events(publication_id, revision)
) WITHOUT ROWID;

CREATE TRIGGER IF NOT EXISTS publication_events_no_replace
BEFORE INSERT ON publication_events
WHEN EXISTS (SELECT 1 FROM publication_events WHERE publication_id=NEW.publication_id AND revision=NEW.revision)
  OR EXISTS (SELECT 1 FROM publication_events WHERE scope=NEW.scope AND request_key=NEW.request_key)
BEGIN SELECT RAISE(ABORT, 'publication events are immutable'); END;

CREATE TRIGGER IF NOT EXISTS publication_events_no_update BEFORE UPDATE ON publication_events
BEGIN SELECT RAISE(ABORT, 'publication events are immutable'); END;
CREATE TRIGGER IF NOT EXISTS publication_events_no_delete BEFORE DELETE ON publication_events
BEGIN SELECT RAISE(ABORT, 'publication events are immutable'); END;
CREATE TRIGGER IF NOT EXISTS publication_artifacts_no_replace
BEFORE INSERT ON publication_artifacts
WHEN EXISTS (SELECT 1 FROM publication_artifacts WHERE publication_id=NEW.publication_id AND revision=NEW.revision)
BEGIN SELECT RAISE(ABORT, 'publication artifacts are immutable'); END;

CREATE TRIGGER IF NOT EXISTS publication_artifacts_no_update BEFORE UPDATE ON publication_artifacts
BEGIN SELECT RAISE(ABORT, 'publication artifacts are immutable'); END;
