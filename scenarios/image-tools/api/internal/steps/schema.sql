-- Only a picture's head moves. Declarations remain unchanged when the job
-- queue advances or undo selects a different revision.
CREATE TABLE IF NOT EXISTS step_picture (
  id TEXT PRIMARY KEY,
  owner_key TEXT NOT NULL,
  photo_id TEXT NOT NULL,
  kind TEXT NOT NULL CHECK(kind IN ('picture','tool','draft')),
  head TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_step_picture_owner ON step_picture(owner_key,updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_step_picture_photo ON step_picture(owner_key,photo_id,updated_at DESC);

CREATE TABLE IF NOT EXISTS step_revision (
  id TEXT PRIMARY KEY,
  picture_id TEXT NOT NULL REFERENCES step_picture(id),
  parent_id TEXT NOT NULL,
  definition TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_step_revision_picture ON step_revision(picture_id,created_at DESC);

-- Persist the run before starting a child. On restart a child is found by
-- its stable operation id, even if the process died before getting its reply.
CREATE TABLE IF NOT EXISTS step_run (
  revision_id TEXT PRIMARY KEY REFERENCES step_revision(id),
  status TEXT NOT NULL CHECK(status IN ('draft','running','completed','failed','stale')),
  result_ref TEXT NOT NULL DEFAULT '',
  error_text TEXT NOT NULL DEFAULT '',
  cursor INTEGER NOT NULL DEFAULT 0,
  attempt INTEGER NOT NULL DEFAULT 0,
  remake INTEGER NOT NULL DEFAULT 0,
  job_id TEXT NOT NULL DEFAULT '',
  actor TEXT NOT NULL DEFAULT '',
  app TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_step_run_status ON step_run(status);

CREATE TABLE IF NOT EXISTS step_result (
  owner_key TEXT NOT NULL,
  recipe TEXT NOT NULL,
  ref TEXT NOT NULL,
  job_id TEXT NOT NULL,
  model TEXT NOT NULL,
  seed INTEGER NOT NULL,
  cover INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  PRIMARY KEY(owner_key,recipe)
);

CREATE TABLE IF NOT EXISTS step_pick (
  revision_id TEXT NOT NULL REFERENCES step_revision(id),
  step_id TEXT NOT NULL,
  owner_key TEXT NOT NULL,
  recipe TEXT NOT NULL,
  PRIMARY KEY(revision_id,step_id),
  FOREIGN KEY(owner_key,recipe) REFERENCES step_result(owner_key,recipe)
);

-- The library can select the current version in one indexed join. A pending,
-- failed, or out-of-date head never exports a stale or partial selection.
CREATE VIEW IF NOT EXISTS step_current_result AS
SELECT p.owner_key,p.photo_id,p.id AS picture_id,p.head AS revision,u.result_ref
FROM step_picture p JOIN step_run u ON p.head=u.revision_id
WHERE p.kind='picture' AND p.photo_id<>'' AND u.status='completed' AND u.result_ref<>''
  AND p.id=(SELECT latest.id FROM step_picture latest
    WHERE latest.owner_key=p.owner_key AND latest.photo_id=p.photo_id AND latest.kind='picture'
    ORDER BY latest.updated_at DESC, latest.id DESC LIMIT 1);

-- A submitted tool has the same revision and run as an editor command.
-- The caller's request key continues to name the original revision after undo.
CREATE TABLE IF NOT EXISTS step_request (
  revision_id TEXT PRIMARY KEY REFERENCES step_revision(id),
  owner_key TEXT NOT NULL,
  operation_id TEXT NOT NULL,
  fingerprint TEXT NOT NULL,
  preset_id TEXT NOT NULL,
  snapshot TEXT NOT NULL,
  UNIQUE(owner_key,operation_id)
);

-- The operation id exists before admission. Attempt history survives retries
-- and retains output metadata if native job rows are eventually retired.
CREATE TABLE IF NOT EXISTS step_attempt (
  revision_id TEXT NOT NULL REFERENCES step_revision(id),
  position INTEGER NOT NULL,
  attempt INTEGER NOT NULL,
  operation_id TEXT NOT NULL,
  job_id TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL DEFAULT 'submitting',
  input_ref TEXT NOT NULL DEFAULT '',
  output_ref TEXT NOT NULL DEFAULT '',
  meta TEXT NOT NULL DEFAULT '{}',
  error_text TEXT NOT NULL DEFAULT '',
  PRIMARY KEY(revision_id,position,attempt)
);
CREATE INDEX IF NOT EXISTS idx_step_attempt_job ON step_attempt(job_id,revision_id);

-- A name belongs to a saved tool. Older clients use a slug while Studio uses
-- the picture id. An archived alias prevents a legacy import from reviving it.
CREATE TABLE IF NOT EXISTS step_alias (
  picture_id TEXT PRIMARY KEY REFERENCES step_picture(id),
  owner_key TEXT NOT NULL,
  name TEXT NOT NULL,
  archived INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_step_alias_name ON step_alias(owner_key,name) WHERE archived=0;
CREATE TABLE IF NOT EXISTS step_annotation (
  revision_id TEXT PRIMARY KEY REFERENCES step_revision(id),
  value TEXT NOT NULL
);

-- Host discovery is deferred until render. The resolved model and all
-- downstream recipe identities are committed before a child can run.
CREATE TABLE IF NOT EXISTS step_binding (
  revision_id TEXT PRIMARY KEY REFERENCES step_revision(id),
  choices TEXT NOT NULL
);
