-- Runs, profiles, ratings, blind comparisons and evaluator receipts share one
-- owner and one operation/model identity. Only runs have timing and a result.
-- A repeated job or comparison replaces its own observation.
CREATE TABLE IF NOT EXISTS model_evidence (
  id INTEGER PRIMARY KEY,
  kind TEXT NOT NULL DEFAULT 'run' CHECK (kind IN ('run','sample','profile','rating','pick','quality')),
  owner_key TEXT NOT NULL DEFAULT 'personal-local-owner',
  operation TEXT NOT NULL,
  model_id TEXT NOT NULL DEFAULT '',
  job_id TEXT,
  recorded_at TEXT NOT NULL,
  backend TEXT NOT NULL DEFAULT '',
  tier TEXT NOT NULL DEFAULT '',
  lane TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL DEFAULT '',
  duration_ms INTEGER NOT NULL DEFAULT 0,
  queue_wait_ms INTEGER NOT NULL DEFAULT 0,
  fallback_used INTEGER NOT NULL DEFAULT 0,
  result_ref TEXT NOT NULL DEFAULT '',
  error TEXT NOT NULL DEFAULT '',
  failure_kind TEXT NOT NULL DEFAULT '',
  profile TEXT NOT NULL DEFAULT '',
  peak_memory_b INTEGER NOT NULL DEFAULT 0,
  device TEXT NOT NULL DEFAULT '',
  evidence TEXT NOT NULL DEFAULT '',
  score INTEGER CHECK (score BETWEEN 1 AND 5),
  note TEXT NOT NULL DEFAULT '',
  actor TEXT NOT NULL DEFAULT '',
  UNIQUE(owner_key, kind, job_id)
);
CREATE INDEX IF NOT EXISTS model_history ON model_evidence(owner_key,operation,kind,model_id,recorded_at DESC);
CREATE INDEX IF NOT EXISTS use_by_model ON model_evidence(kind,model_id,state,recorded_at DESC);
